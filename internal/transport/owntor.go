package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Bridge modes of the Tor that Bastion runs itself.
const (
	BridgesAuto   = "auto"   // directly first, then each kind of built-in bridges
	BridgesCustom = "custom" // only the user's own bridge lines
	// Any other value names a kind of built-in bridges ("snowflake", "obfs4", "meek").
)

// autoOrder is what BridgesAuto tries. "" is a direct connection. Kinds joined
// by "+" are handed to Tor together: it uses whichever answers, so a blocked
// kind costs no time. meek is last, being slow and dear to the Tor Project.
var autoOrder = []string{"", "obfs4+snowflake", "meek"}

// How long a Tor start may stand still at one percentage before it is given up.
// Bridges, Snowflake above all, need a while to find a volunteer.
const (
	stallDirect  = 35 * time.Second
	stallBridges = 80 * time.Second
)

// OwnTor runs the tor program shipped next to Bastion. The folder holds tor,
// lyrebird (bridges), geoip, geoip6 and pt_config.json (built-in bridges), all
// from the Tor Project's Expert Bundle.
type OwnTor struct {
	dir  string
	data string

	mu   sync.Mutex
	boot *torBoot // the running or starting Tor
}

// torBoot is one start of Tor, shared by everyone who waits for it.
type torBoot struct {
	key    string // settings it was started with
	cancel context.CancelFunc
	done   chan struct{} // closed when ready or failed
	gone   chan struct{} // closed when nothing of it runs any more
	err    error         // valid after done

	mu     sync.Mutex
	status TorStatus
	socks  string
	ctl    string
}

// TorStatus is how far a start has come.
type TorStatus struct {
	Percent int    `json:"percent"`
	Via     string `json:"via"` // "" directly, else the kind of bridges
}

func (b *torBoot) get() TorStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

// current is the endpoint pair of a ready own Tor; ResolveTorSocks prefers it,
// so that a session's checks go through the same Tor as the session.
var current atomic.Pointer[[2]string]

// OwnTorSocks is the SOCKS address of the running own Tor, or "".
func OwnTorSocks() string {
	if p := current.Load(); p != nil {
		return p[0]
	}
	return ""
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

// FindOwnTor returns the Tor shipped with Bastion, or nil when there is none
// (a build from source). BASTION_TOR_DIR overrides the folder.
func FindOwnTor(dataDir string) *OwnTor {
	dir := os.Getenv("BASTION_TOR_DIR")
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil
		}
		dir = filepath.Join(filepath.Dir(exe), "tor")
	}
	if st, err := os.Stat(filepath.Join(dir, exeName("tor"))); err != nil || st.IsDir() {
		return nil
	}
	return &OwnTor{dir: dir, data: dataDir}
}

// Ensure makes sure the own Tor runs with these bridge settings and has joined
// the network. progress is called from this goroutine while it starts.
func (t *OwnTor) Ensure(ctx context.Context, mode, lines string, progress func(TorStatus)) error {
	if mode == "" {
		mode = BridgesAuto
	}
	key := mode
	if mode == BridgesCustom {
		key += "\n" + lines
	}
	t.mu.Lock()
	b := t.boot
	if b != nil {
		select {
		case <-b.gone: // it failed or died since
			b = nil
		default:
			if b.key != key {
				b.cancel()
				<-b.gone
				b = nil
			}
		}
	}
	if b == nil {
		plan, err := t.plan(mode, lines)
		if err != nil {
			t.mu.Unlock()
			return err
		}
		bctx, cancel := context.WithCancel(context.Background())
		b = &torBoot{key: key, cancel: cancel, done: make(chan struct{}), gone: make(chan struct{})}
		t.boot = b
		go t.run(bctx, b, plan)
	}
	t.mu.Unlock()

	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	last := TorStatus{Percent: -1}
	for {
		select {
		case <-b.done:
			return b.err
		default:
		}
		if st := b.get(); st != last && progress != nil {
			last = st
			progress(st)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.done:
		case <-tick.C:
		}
	}
}

// Status is how far the present start has come; 100 percent means connected.
func (t *OwnTor) Status() TorStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.boot == nil {
		return TorStatus{}
	}
	return t.boot.get()
}

// Stop ends the own Tor and waits until it is gone.
func (t *OwnTor) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.boot != nil {
		t.boot.cancel()
		<-t.boot.gone
		t.boot = nil
	}
}

// attempt is one way to join the network.
type attempt struct {
	via     string
	bridges []string
	plugins []string
}

type ptConfig struct {
	Plugins map[string]string   `json:"pluggableTransports"`
	Bridges map[string][]string `json:"bridges"`
}

func (t *OwnTor) plan(mode, lines string) ([]attempt, error) {
	if mode == BridgesCustom {
		br, err := ParseBridges(lines)
		if err != nil {
			return nil, err
		}
		return []attempt{{via: BridgesCustom, bridges: br, plugins: t.plugins()}}, nil
	}
	var cfg ptConfig
	raw, err := os.ReadFile(filepath.Join(t.dir, "pt_config.json"))
	if err == nil {
		err = json.Unmarshal(raw, &cfg)
	}
	kinds := []string{mode}
	if mode == BridgesAuto {
		kinds = t.autoKinds()
	}
	var out []attempt
	for _, k := range kinds {
		if k == "" {
			out = append(out, attempt{})
			continue
		}
		var br []string
		for _, one := range strings.Split(k, "+") {
			br = append(br, cfg.Bridges[one]...)
		}
		if len(br) > 0 {
			out = append(out, attempt{via: k, bridges: br, plugins: t.plugins()})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("мосты %q не найдены в комплекте Tor: %v", mode, err)
	}
	return out, nil
}

// plugins: the path is relative on purpose. Tor splits this line at spaces and
// has no way to quote one, and "C:\Users\Имя Фамилия" has a space.
func (t *OwnTor) plugins() []string {
	p := "./lyrebird"
	if runtime.GOOS == "windows" {
		p = "lyrebird.exe"
	}
	return []string{"meek_lite,obfs4,snowflake,webtunnel exec " + p}
}

func (t *OwnTor) lastFile() string { return filepath.Join(t.data, "bastion-last-way") }

// autoKinds is autoOrder, starting with the way that worked last time.
func (t *OwnTor) autoKinds() []string {
	b, err := os.ReadFile(t.lastFile())
	if err != nil {
		return autoOrder
	}
	last := strings.TrimSpace(string(b))
	out := []string{last}
	known := false
	for _, k := range autoOrder {
		if k == last {
			known = true
		} else {
			out = append(out, k)
		}
	}
	if !known {
		return autoOrder
	}
	return out
}

var bridgeLine = regexp.MustCompile(`^((obfs4|snowflake|webtunnel|meek_lite) )?(\[[0-9A-Fa-f:]+\]|\d{1,3}(\.\d{1,3}){3}):\d{1,5}( [[:print:]]+)?$`)

// ParseBridges reads bridge lines as the Tor Project hands them out.
func ParseBridges(text string) ([]string, error) {
	var out []string
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if len(ln) > 7 && strings.EqualFold(ln[:7], "bridge ") {
			ln = strings.TrimSpace(ln[7:])
		}
		if ln == "" {
			continue
		}
		if !bridgeLine.MatchString(ln) {
			if len(ln) > 60 {
				ln = ln[:60] + "…"
			}
			return nil, fmt.Errorf("это не похоже на мост: «%s»", ln)
		}
		out = append(out, ln)
	}
	if len(out) == 0 {
		return nil, errors.New("не указано ни одного моста")
	}
	return out, nil
}

// run tries the ways in turn, then keeps the Tor that worked until cancelled.
func (t *OwnTor) run(ctx context.Context, b *torBoot, plan []attempt) {
	defer close(b.gone)
	defer b.cancel()
	var err error
	for _, at := range plan {
		b.mu.Lock()
		b.status = TorStatus{Via: at.via}
		b.mu.Unlock()
		var p *torProc
		if p, err = t.start(ctx, b, at); err == nil {
			pair := &[2]string{b.socks, b.ctl}
			current.Store(pair)
			_ = os.WriteFile(t.lastFile(), []byte(at.via), 0o600)
			close(b.done)
			select {
			case <-ctx.Done():
				p.stop()
			case <-p.exited:
			}
			current.CompareAndSwap(pair, nil)
			return
		}
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
	}
	b.err = err
	close(b.done)
}

type torProc struct {
	cmd    *exec.Cmd
	exited chan struct{}
	ctl    string
}

func (p *torProc) stop() {
	// Asked first, so that Tor saves its state and ends its bridge helper.
	if p.ctl != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if c, err := DialTorControl(ctx, p.ctl); err == nil {
			_, _ = c.cmd("SIGNAL HALT")
			c.Close()
		}
		cancel()
		select {
		case <-p.exited:
			return
		case <-time.After(2 * time.Second):
		}
	}
	_ = p.cmd.Process.Kill()
	<-p.exited
}

var (
	reListen = regexp.MustCompile(`Opened (Socks|Control) listener connection \(ready\) on (127\.0\.0\.1:\d+)`)
	reBoot   = regexp.MustCompile(`Bootstrapped (\d+)%`)
	reWarn   = regexp.MustCompile(`\[(warn|err)\] (.*)`)
)

// torrc for one attempt. It goes to tor's stdin: no file, no quoting by a shell.
func torrc(at attempt) string {
	var s strings.Builder
	s.WriteString("SocksPort 127.0.0.1:auto\nControlPort 127.0.0.1:auto\nCookieAuthentication 1\nClientOnly 1\nLog notice stdout\n")
	s.WriteString("GeoIPFile geoip\nGeoIPv6File geoip6\n")
	fmt.Fprintf(&s, "__OwningControllerProcess %d\n", os.Getpid()) // ends with Bastion, even if it crashes
	if len(at.bridges) > 0 {
		s.WriteString("UseBridges 1\n")
		for _, p := range at.plugins {
			s.WriteString("ClientTransportPlugin " + p + "\n")
		}
		for _, br := range at.bridges {
			s.WriteString("Bridge " + br + "\n")
		}
	}
	return s.String()
}

func (t *OwnTor) start(ctx context.Context, b *torBoot, at attempt) (*torProc, error) {
	if err := os.MkdirAll(t.data, 0o700); err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(t.dir, exeName("tor")), "-f", "-", "--DataDirectory", plainPath(t.data))
	cmd.Dir = t.dir // torrc names its files relative to it
	cmd.Stdin = strings.NewReader(torrc(at))
	hideWindow(cmd)
	out, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Tor не запускается: %w", err)
	}
	p := &torProc{cmd: cmd, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		w.Close()
		close(p.exited)
	}()

	var socks, ctl, warn string
	ready := make(chan struct{})
	moved := make(chan struct{}, 1)
	var mu sync.Mutex
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(nil, 1<<20)
		up := false
		for sc.Scan() { // read to the end: a full pipe would stop Tor
			ln := sc.Text()
			mu.Lock()
			if m := reListen.FindStringSubmatch(ln); m != nil {
				if m[1] == "Socks" {
					socks = m[2]
				} else {
					ctl = m[2]
				}
			}
			if m := reWarn.FindStringSubmatch(ln); m != nil && !strings.Contains(m[2], "is relative and will resolve to") {
				warn = m[2]
			}
			mu.Unlock()
			if m := reBoot.FindStringSubmatch(ln); m != nil && !up {
				n, _ := strconv.Atoi(m[1])
				b.mu.Lock()
				b.status.Percent = n
				b.mu.Unlock()
				select {
				case moved <- struct{}{}:
				default:
				}
				if n == 100 {
					up = true
					close(ready)
				}
			}
		}
		_, _ = io.Copy(io.Discard, out)
	}()

	stall := stallDirect
	if len(at.bridges) > 0 {
		stall = stallBridges
	}
	timer := time.NewTimer(stall)
	defer timer.Stop()
	fail := func(what string) error {
		mu.Lock()
		defer mu.Unlock()
		if warn != "" {
			what += ": " + warn
		}
		return errors.New(what)
	}
	for {
		select {
		case <-ready:
			mu.Lock()
			p.ctl = ctl
			b.socks, b.ctl = socks, ctl
			mu.Unlock()
			return p, nil
		case <-moved:
			timer.Reset(stall)
		case <-timer.C:
			mu.Lock()
			p.ctl = ctl
			mu.Unlock()
			p.stop()
			return nil, fail(fmt.Sprintf("соединение с сетью Tor остановилось на %d%%", b.get().Percent))
		case <-p.exited:
			return nil, fail("Tor закрылся, не успев подключиться")
		case <-ctx.Done():
			p.stop()
			return nil, ctx.Err()
		}
	}
}
