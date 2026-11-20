package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/sshx"
	"bastion/internal/transport"
)

// StageEvent is the payload of "server:stage": one step of a connection attempt.
type StageEvent struct {
	ID     string `json:"id"`
	Stage  string `json:"stage"` // tor | tcp | handshake | hostkey | auth | ready | probe
	Detail string `json:"detail,omitempty"`
	At     int64  `json:"at"`
}

// HopView is one element of the path between the user and the server, for the UI.
type HopView struct {
	Kind  string `json:"kind"`  // you | tor | socks5 | http | jump | exit | server
	Label string `json:"label"` // human title
	Addr  string `json:"addr,omitempty"`
	Note  string `json:"note,omitempty"`
}

// RouteInfo answers "how am I connected and what does the server see".
type RouteInfo struct {
	ServerID  string    `json:"server_id"`
	Kind      string    `json:"kind"`
	Hops      []HopView `json:"hops"`
	LocalIP   string    `json:"local_ip,omitempty"`  // the user's real public address (direct lookup)
	LocalErr  string    `json:"local_err,omitempty"` // why LocalIP is empty
	ExitIP    string    `json:"exit_ip,omitempty"`   // address seen by check.torproject.org through the same Tor
	IsTor     *bool     `json:"is_tor,omitempty"`    // check.torproject.org verdict
	ExitErr   string    `json:"exit_err,omitempty"`
	SeenIP    string    `json:"seen_ip,omitempty"` // what the server itself sees ($SSH_CONNECTION)
	SeenErr   string    `json:"seen_err,omitempty"`
	Leak      bool      `json:"leak"` // non-direct route, yet the server sees the real address
	CheckedAt time.Time `json:"checked_at"`

	// Countries (ISO codes, "" when unknown) of every address on the path.
	LocalCC  string `json:"local_cc,omitempty"`
	ExitCC   string `json:"exit_cc,omitempty"`
	SeenCC   string `json:"seen_cc,omitempty"`
	ServerIP string `json:"server_ip,omitempty"` // the server's public address, when known without a DNS lookup
	ServerCC string `json:"server_cc,omitempty"`
	// Circuit lists the Tor relays that carry this SSH session (from Tor's
	// control port); CircuitNote says why it is empty.
	Circuit     []transport.TorRelay `json:"circuit,omitempty"`
	CircuitNote string               `json:"circuit_note,omitempty"`
	GeoSource   string               `json:"geo_source,omitempty"` // "tor" (Tor's own base) | "country.is"
}

// ipCache remembers the user's public address for a while: it is a direct
// request, so it should not be repeated for every reconnect.
type ipCache struct {
	mu   sync.Mutex
	ip   string
	err  string
	at   time.Time
	busy bool
}

const ipLookupURL = "https://api.ipify.org?format=text"
const torCheckURL = "https://check.torproject.org/api/ip"

// publicIP fetches the user's real public address directly (not through any proxy).
func (a *App) publicIP(ctx context.Context) (string, string) {
	a.ipc.mu.Lock()
	if a.ipc.ip != "" && time.Since(a.ipc.at) < 10*time.Minute {
		ip := a.ipc.ip
		a.ipc.mu.Unlock()
		return ip, ""
	}
	a.ipc.mu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, ipLookupURL, nil)
	req.Header.Set("User-Agent", "bastion")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "не удалось определить: " + err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	ip := strings.TrimSpace(string(b))
	if net.ParseIP(ip) == nil {
		return "", "сервис определения адреса ответил непонятно"
	}
	a.ipc.mu.Lock()
	a.ipc.ip, a.ipc.at = ip, time.Now()
	a.ipc.mu.Unlock()
	return ip, ""
}

// torExit asks check.torproject.org through the same Tor SOCKS (and the same
// isolation credentials as the SSH session) which exit address it sees.
func torExit(ctx context.Context, hops []inventory.Hop, opt transport.Options) (string, *bool, string) {
	client, err := transport.HTTPClient(hops, opt)
	if err != nil {
		return "", nil, err.Error()
	}
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, torCheckURL, nil)
	req.Header.Set("User-Agent", "bastion")
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, "проверка через Tor не удалась: " + err.Error()
	}
	defer resp.Body.Close()
	var v struct {
		IsTor bool   `json:"IsTor"`
		IP    string `json:"IP"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v); err != nil {
		return "", nil, "check.torproject.org ответил непонятно"
	}
	return v.IP, &v.IsTor, ""
}

// seenByServer returns the client address as the server sees it, plus the
// whole $SSH_CONNECTION ("ip port server-ip server-port") when available.
func seenByServer(ctx context.Context, c *sshx.Client) (string, string, string) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := c.Run(cctx, `printf '%s' "$SSH_CONNECTION"`)
	if err != nil {
		return "", "", err.Error()
	}
	conn := strings.TrimSpace(r.Stdout)
	ip := ""
	if f := strings.Fields(conn); len(f) > 0 {
		ip = f[0]
	}
	if ip == "" {
		// Fallback for shells without SSH_CONNECTION (rare): who am i.
		r, err = c.Run(cctx, `who am i 2>/dev/null | sed -n 's/.*(\(.*\)).*/\1/p'`)
		if err == nil {
			ip = strings.TrimSpace(r.Stdout)
		}
	}
	if ip == "" {
		return "", "", "сервер не сообщил адрес клиента"
	}
	return ip, conn, ""
}

// hopViews renders the route as a human path.
func hopViews(rt inventory.Route, sv inventory.Server, torSocks string) []HopView {
	out := []HopView{{Kind: "you", Label: "Ваш компьютер"}}
	for _, h := range rt.Hops {
		switch h.Kind {
		case inventory.HopTor:
			addr := h.Addr
			if addr == "" {
				addr = torSocks
			}
			out = append(out, HopView{Kind: "tor", Label: "Сеть Tor", Addr: addr, Note: "3 узла Tor: вход, середина, выход. Сервер видит только адрес выходного узла"})
		case inventory.HopSocks5:
			out = append(out, HopView{Kind: "socks5", Label: "SOCKS5-прокси", Addr: h.Addr})
		case inventory.HopHTTP:
			out = append(out, HopView{Kind: "http", Label: "HTTP-прокси", Addr: h.Addr})
		case inventory.HopJump:
			out = append(out, HopView{Kind: "jump", Label: "Промежуточный сервер", Addr: h.User + "@" + h.Addr})
		}
	}
	out = append(out, HopView{Kind: "server", Label: sv.Name, Addr: sv.Address()})
	return out
}

// collectRoute gathers RouteInfo for a live session and publishes it.
func (a *App) collectRoute(ctx context.Context, s *session, c *sshx.Client) {
	a.mu.Lock()
	sv, rt := s.server, s.route
	torSocks := a.settings.TorSocks
	torControl := a.settings.TorControl
	timeout := a.settings.ConnectTimeout
	a.mu.Unlock()

	info := RouteInfo{ServerID: sv.ID, Kind: rt.Kind(), Hops: hopViews(rt, sv, torSocks), CheckedAt: time.Now()}
	a.emit("server:stage", StageEvent{ID: sv.ID, Stage: "probe", Detail: "узнаю, какой адрес видит сервер", At: time.Now().UnixMilli()})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		var conn string
		info.SeenIP, conn, info.SeenErr = seenByServer(ctx, c)
		a.noteOwnConn(sv.ID, conn)
		info.ServerIP = serverPublicIP(sv.Host, conn)
	}()
	go func() {
		defer wg.Done()
		info.LocalIP, info.LocalErr = a.publicIP(ctx)
	}()
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	a.publishRoute(s, info)

	if rt.UsesTor() && !hasJump(rt) {
		opt := transport.Options{TorSocks: torSocks, ConnectTimeout: timeout, IsolationKey: sv.ID}
		info.ExitIP, info.IsTor, info.ExitErr = torExit(ctx, rt.Hops, opt)
		if ctx.Err() != nil {
			return
		}
	}
	info.Leak = rt.Kind() != "direct" && info.LocalIP != "" && info.SeenIP == info.LocalIP
	info.CheckedAt = time.Now()
	a.publishRoute(s, info)

	// Countries: from Tor itself when its control port answers (no request
	// leaves the computer), otherwise from country.is.
	a.routeCountries(ctx, &info, sv, rt, transport.Options{TorSocks: torSocks, ConnectTimeout: timeout, IsolationKey: sv.ID + "-geo"}, torControl)
	if ctx.Err() != nil {
		return
	}
	a.publishRoute(s, info)
}

// serverPublicIP is the server's address for the country flag: the host when
// it is an IP, else the server-side address of $SSH_CONNECTION when public.
// No DNS lookup is made here (through Tor that would leak the name).
func serverPublicIP(host, sshConn string) string {
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	if f := strings.Fields(sshConn); len(f) >= 3 && net.ParseIP(f[2]) != nil && !isLocalAddr(f[2]) {
		return f[2]
	}
	return ""
}

func (a *App) routeCountries(ctx context.Context, info *RouteInfo, sv inventory.Server, rt inventory.Route, opt transport.Options, torControl string) {
	if rt.UsesTor() {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		tc, err := transport.DialTorControl(cctx, transport.ControlAddrFor(opt.TorSocks, torControl))
		if err == nil {
			defer tc.Close()
			info.GeoSource = "tor"
			if hasJump(rt) {
				info.CircuitNote = "цепочка ведёт к промежуточному серверу"
			} else if relays, err := tc.CircuitFor(sv.Address(), info.ServerIP, info.SeenIP); err == nil {
				info.Circuit = relays
			} else {
				info.CircuitNote = err.Error()
			}
			info.LocalCC = tc.Country(info.LocalIP)
			info.ExitCC = tc.Country(info.ExitIP)
			info.SeenCC = tc.Country(info.SeenIP)
			info.ServerCC = tc.Country(info.ServerIP)
			return
		}
		info.CircuitNote = "Чтобы видеть страны трёх узлов Tor, включите в Tor порт управления: строки «ControlPort 9051» и «CookieAuthentication 1» в torrc, затем перезапустите Tor. Tor Browser показывает их сам."
	}
	// country.is: the user's own address directly (like the address lookup
	// itself), everything else through the route, so the two never meet.
	info.GeoSource = "country.is"
	direct := &http.Client{Timeout: 15 * time.Second}
	via := direct
	if rt.Kind() != "direct" && !hasJump(rt) {
		if hc, err := transport.HTTPClient(rt.Hops, opt); err == nil {
			via = hc
		}
	}
	var wg sync.WaitGroup
	look := func(dst *string, client *http.Client, ip string) {
		if ip == "" || net.ParseIP(ip) == nil || isLocalAddr(ip) {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			*dst = a.cachedCountry(client, ip)
		}()
	}
	look(&info.LocalCC, direct, info.LocalIP)
	look(&info.ExitCC, via, info.ExitIP)
	look(&info.SeenCC, via, info.SeenIP)
	look(&info.ServerCC, via, info.ServerIP)
	wg.Wait()
}

// cachedCountry looks an address up in country.is, remembering the answer.
func (a *App) cachedCountry(client *http.Client, ip string) string {
	a.geo.mu.Lock()
	if a.geo.m == nil {
		a.geo.m = map[string]string{}
	}
	cc, ok := a.geo.m[ip]
	a.geo.mu.Unlock()
	if ok {
		return cc
	}
	cc = lookupCountry(client, ip)
	if cc != "" {
		a.geo.mu.Lock()
		a.geo.m[ip] = cc
		a.geo.mu.Unlock()
	}
	return cc
}

func hasJump(rt inventory.Route) bool {
	for _, h := range rt.Hops {
		if h.Kind == inventory.HopJump {
			return true
		}
	}
	return false
}

func (a *App) publishRoute(s *session, info RouteInfo) {
	a.mu.Lock()
	cp := info
	s.routeInfo = &cp
	a.mu.Unlock()
	a.emit("server:route", info)
}

// RefreshRoute re-checks the addresses for a connected server.
func (a *App) RefreshRoute(id string) error {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil || s.client == nil {
		a.mu.Unlock()
		return fmt.Errorf("сервер не подключён")
	}
	c := s.client
	ctx := s.ctx
	a.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	go a.collectRoute(ctx, s, c)
	return nil
}

// stageEmitter adapts sshx stage callbacks to UI events.
func (a *App) stageEmitter(id string) func(stage, detail string) {
	return func(stage, detail string) {
		a.emit("server:stage", StageEvent{ID: id, Stage: stage, Detail: detail, At: time.Now().UnixMilli()})
	}
}
