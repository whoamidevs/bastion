// Package sshx connects to servers over the transport chain with strict host
// key policy and multiple auth methods, and executes commands.
package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"bastion/internal/inventory"
	"bastion/internal/transport"
)

var (
	ErrCancelled      = errors.New("cancelled by user")
	ErrNonInteractive = errors.New("interactive input required but running non-interactively")
	ErrNoAuth         = errors.New("no usable authentication method")
)

// Config bundles what Connect needs besides the server itself.
type Config struct {
	Route    inventory.Route
	TorSocks string
	// TorOnly refuses routes that do not start with Tor (settings.TorOnly).
	TorOnly    bool
	Timeout    time.Duration
	KnownHosts *HostKeyStore
	Prompter   Prompter
	// KeyOnly restricts auth to public keys (used for the GR-1 verification session).
	KeyOnly bool
	// OnHostKeyPinned is called when a TOFU key is accepted so the caller can persist it.
	OnHostKeyPinned func(fingerprint string)
	// OnStage reports progress: tcp | handshake | hostkey | auth | ready (detail is free text).
	OnStage func(stage, detail string)
}

func (c Config) stage(stage, detail string) {
	if c.OnStage != nil {
		c.OnStage(stage, detail)
	}
}

// Client is an authenticated SSH connection plus metadata about how it was made.
type Client struct {
	*ssh.Client
	Server      inventory.Server
	Route       inventory.Route
	Fingerprint string
	AuthMethod  string
	ConnectedAt time.Time
	jumps       []*ssh.Client
	// OnDead is called once when the connection is found dead (keepalive failed
	// or timed out, e.g. after the laptop slept).
	OnDead func(err error)
	closed chan struct{}
	once   sync.Once
}

// Result is the outcome of one remote command.
type Result struct {
	Stdout string
	Stderr string
	Code   int
	Took   time.Duration
}

// Connect establishes a session following the route hop by hop.
func Connect(ctx context.Context, sv inventory.Server, cfg Config) (*Client, error) {
	if cfg.Prompter == nil {
		cfg.Prompter = NopPrompter{}
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	// Prompts (TOFU fingerprint, password, TOTP) must not count against the
	// handshake deadline: over Tor the handshake alone takes seconds.
	cfg.Prompter = &pausingPrompter{Prompter: cfg.Prompter, timeout: cfg.Timeout}
	opt := transport.Options{TorSocks: cfg.TorSocks, ConnectTimeout: cfg.Timeout, IsolationKey: sv.ID}
	// Checked before anything is dialled: a deleted route or (in Tor-only
	// mode) a route around Tor must not reach the network at all.
	if err := transport.CheckRoute(cfg.Route, cfg.TorOnly); err != nil {
		return nil, err
	}
	if sv.IsOnion() && !cfg.Route.UsesTor() {
		return nil, &UserError{Msg: ".onion-адрес открывается только через Tor.", Hint: "Выберите маршрут через Tor."}
	}

	hops := cfg.Route.Hops
	var dialer transport.ContextDialer
	var jumps []*ssh.Client
	for len(hops) > 0 {
		d, stop, err := transport.Build(hops, opt)
		if err != nil {
			return nil, err
		}
		dialer = d
		if stop >= len(hops) {
			break
		}
		// hops[stop] is a jump host: open SSH to it through the current dialer.
		jh := hops[stop]
		cfg.Prompter.Info("jump-host " + jh.Addr)
		jc, _, err := dialSSH(ctx, dialer, jh.Addr, jh.User, authForJump(jh, cfg), cfg)
		if err != nil {
			closeAll(jumps)
			return nil, Humanize(fmt.Errorf("jump %s: %w", jh.Addr, err), cfg.Route.UsesTor())
		}
		jumps = append(jumps, jc)
		dialer = sshDialer{jc}
		hops = hops[stop+1:]
		if len(hops) == 0 {
			break
		}
	}
	if dialer == nil {
		dialer = transport.Direct{Timeout: cfg.Timeout}
	}

	cfg.Prompter.Info(fmt.Sprintf("SSH → %s через %s", sv.Address(), cfg.Route.String()))
	auths, method, used := authForServer(sv, cfg)
	if len(auths) == 0 {
		closeAll(jumps)
		return nil, ErrNoAuth
	}
	pinnedNow := false
	if orig := cfg.OnHostKeyPinned; true {
		cfg.OnHostKeyPinned = func(fp string) {
			pinnedNow = true
			if orig != nil {
				orig(fp)
			}
		}
	}
	c, fp, err := dialSSH(ctx, dialer, sv.Address(), sv.User, auths, cfg)
	if err != nil && pinnedNow && droppedByServer(err) && ctx.Err() == nil {
		// The user took longer to check the fingerprint than the server's
		// LoginGraceTime allows; the key is pinned now, so a retry needs no prompt.
		cfg.Prompter.Info("сервер закрыл соединение, пока вы проверяли ключ — подключаюсь ещё раз")
		cfg.stage("tcp", sv.Address())
		c, fp, err = dialSSH(ctx, dialer, sv.Address(), sv.User, auths, cfg)
	}
	if err != nil {
		closeAll(jumps)
		return nil, Humanize(err, cfg.Route.UsesTor())
	}
	cfg.stage("ready", "")
	if *used != "" {
		method = *used // the method the server actually accepted, not the first configured one
	}
	cl := &Client{Client: c, Server: sv, Route: cfg.Route, Fingerprint: fp, AuthMethod: method, ConnectedAt: time.Now(), jumps: jumps, closed: make(chan struct{})}
	go cl.keepalive(15*time.Second, 12*time.Second)
	return cl, nil
}

// sshDialer turns an *ssh.Client into a ContextDialer (for jump hosts).
type sshDialer struct{ c *ssh.Client }

func (s sshDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	type res struct {
		c   net.Conn
		err error
	}
	ch := make(chan res, 1)
	go func() {
		c, err := s.c.Dial(network, addr)
		ch <- res{c, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.c, r.err
	}
}

// dialSSH performs TCP via dialer and the SSH handshake with host key policy.
// It returns the client and the server's host key fingerprint.
func dialSSH(ctx context.Context, d transport.ContextDialer, addr, user string, auths []ssh.AuthMethod, cfg Config) (*ssh.Client, string, error) {
	dctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	cfg.stage("tcp", addr)
	raw, err := d.DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, "", fmt.Errorf("tcp %s: %w", addr, err)
	}
	cfg.stage("handshake", addr)
	// Enforce handshake deadline; cleared after.
	_ = raw.SetDeadline(time.Now().Add(cfg.Timeout))
	if pp, ok := cfg.Prompter.(*pausingPrompter); ok {
		pp.attach(raw)
		defer pp.attach(nil)
	}

	host, _, _ := net.SplitHostPort(addr)
	if host == "" {
		host = addr
	}
	var seenFP string
	cc := &ssh.ClientConfig{
		User:              user,
		Auth:              auths,
		Timeout:           cfg.Timeout,
		HostKeyAlgorithms: hostKeyAlgorithms(addr, cfg),
		HostKeyCallback:   hostKeyPolicy(ctx, host, addr, cfg, &seenFP),
		BannerCallback:    func(b string) error { cfg.Prompter.Info(strings.TrimSpace(b)); return nil },
	}
	conn, chans, reqs, err := ssh.NewClientConn(raw, addr, cc)
	if err != nil {
		raw.Close()
		return nil, seenFP, classify(err)
	}
	_ = raw.SetDeadline(time.Time{})
	c := ssh.NewClient(conn, chans, reqs)
	return c, seenFP, nil
}

// keepalive pings the server every `every`; a ping that errors or gets no reply
// within `wait` means the link is dead (typical after sleep: the socket stays
// open locally while the far side is gone), so the client is closed and OnDead
// fires. Without the timeout SendRequest would block forever.
func (c *Client) keepalive(every, wait time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-t.C:
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := c.Client.SendRequest("keepalive@openssh.com", true, nil)
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				c.markDead(err)
				return
			}
		case <-time.After(wait):
			c.markDead(errors.New("сервер не ответил на keepalive"))
			return
		case <-c.closed:
			return
		}
	}
}

// markDead closes the connection and notifies the owner exactly once.
func (c *Client) markDead(err error) {
	first := false
	c.once.Do(func() {
		if c.closed != nil { // nil for a Client built around a bare *ssh.Client
			close(c.closed)
		}
		if c.Client != nil {
			_ = c.Client.Close()
		}
		closeAll(c.jumps)
		first = true
	})
	// Notify OUTSIDE once.Do: the owner's handler calls Close(), and a nested
	// once.Do on the same Once would deadlock.
	if first && c.OnDead != nil {
		c.OnDead(err)
	}
}

// hostKeyPolicy: pinned fingerprint → must match; known_hosts → must match;
// unknown → TOFU with explicit confirmation showing the fingerprint.
func hostKeyPolicy(ctx context.Context, host, addr string, cfg Config, seen *string) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := Fingerprint(key)
		*seen = fp
		cfg.stage("hostkey", fp)
		pinned := ""
		if cfg.KnownHosts != nil {
			if k, err := cfg.KnownHosts.Lookup(addr); err == nil && k != nil {
				pinned = Fingerprint(k)
			}
		}
		if pinned != "" {
			if pinned == fp {
				return nil
			}
			return &HostKeyChangedError{Host: host, Pinned: pinned, Offered: fp}
		}
		// Same server, new port: the key is already trusted for this host.
		if cfg.KnownHosts != nil {
			for _, k := range cfg.KnownHosts.LookupHost(host) {
				if Fingerprint(k) == fp {
					if err := cfg.KnownHosts.Add(addr, key); err != nil {
						return err
					}
					cfg.Prompter.Info("ключ сервера уже известен (другой порт), запомнил его и для " + addr)
					if cfg.OnHostKeyPinned != nil {
						cfg.OnHostKeyPinned(fp)
					}
					return nil
				}
			}
		}
		// first contact
		if cfg.Prompter == nil {
			return fmt.Errorf("unknown host key %s for %s (non-interactive)", fp, host)
		}
		ok, err := cfg.Prompter.Confirm(ctx,
			"Первое подключение к "+host,
			fmt.Sprintf("Этот сервер ещё не знаком. Его ключ (%s):\n\n  %s\n\nЕсли у хостера или на самом сервере (ssh-keygen -lf /etc/ssh/ssh_host_*_key.pub) показан такой же отпечаток — нажмите «Доверять». Если другой — не подключайтесь: соединение может перехватывать кто-то посередине.", key.Type(), fp))
		if err != nil {
			return err
		}
		if !ok {
			return ErrCancelled
		}
		if cfg.KnownHosts != nil {
			if err := cfg.KnownHosts.Add(addr, key); err != nil {
				return err
			}
		}
		if cfg.OnHostKeyPinned != nil {
			cfg.OnHostKeyPinned(fp)
		}
		return nil
	}
}

func classify(err error) error {
	var hk *HostKeyChangedError
	if errors.As(err, &hk) {
		return hk
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "unable to authenticate"):
		return fmt.Errorf("аутентификация не удалась (%w)", err)
	case strings.Contains(msg, "handshake failed"):
		return fmt.Errorf("SSH handshake не удался: %w", err)
	}
	return err
}

// authForServer assembles auth methods in order of preference.
// authForServer assembles auth methods in order of preference. The returned
// pointer is set to the method whose callback was invoked last, i.e. the one the
// server accepted when the handshake succeeds.
func authForServer(sv inventory.Server, cfg Config) ([]ssh.AuthMethod, string, *string) {
	var auths []ssh.AuthMethod
	method := ""
	used := new(string)
	if sv.KeyFile != "" {
		if a := keyFileAuth(sv.KeyFile, cfg, func() { *used = "key"; cfg.stage("auth", "key") }); a != nil {
			auths = append(auths, a)
			method = "key"
		}
	}
	if sv.UseAgent || (sv.KeyFile == "" && !sv.AskPassword) {
		if a := agentAuth(func() { *used = "agent"; cfg.stage("auth", "agent") }); a != nil {
			auths = append(auths, a)
			if method == "" {
				method = "agent"
			}
		}
	}
	if cfg.KeyOnly {
		return auths, method, used
	}
	if sv.AskPassword || len(auths) == 0 {
		auths = append(auths,
			ssh.RetryableAuthMethod(ssh.PasswordCallback(func() (string, error) {
				*used = "password"
				cfg.stage("auth", "password")
				return cfg.Prompter.Secret(context.Background(), fmt.Sprintf("Пароль %s@%s", sv.User, sv.Host))
			}), 3),
		)
		if method == "" {
			method = "password"
		}
	}
	// keyboard-interactive is always offered last: a server with a second factor
	// (TOTP via PAM) asks for the code after the key, and the prompt only appears
	// when the server actually challenges.
	auths = append(auths, ssh.KeyboardInteractive(func(name, instr string, qs []string, echos []bool) ([]string, error) {
		*used = "keyboard-interactive"
		cfg.stage("auth", "keyboard-interactive")
		return cfg.Prompter.Challenge(context.Background(), name, instr, qs, echos)
	}))
	return auths, method, used
}

func authForJump(h inventory.Hop, cfg Config) []ssh.AuthMethod {
	var auths []ssh.AuthMethod
	if h.KeyFile != "" {
		if a := keyFileAuth(h.KeyFile, cfg, nil); a != nil {
			auths = append(auths, a)
		}
	}
	if a := agentAuth(nil); a != nil {
		auths = append(auths, a)
	}
	auths = append(auths, ssh.RetryableAuthMethod(ssh.PasswordCallback(func() (string, error) {
		return cfg.Prompter.Secret(context.Background(), "Пароль jump-host "+h.User+"@"+h.Addr)
	}), 3))
	return auths
}

func keyFileAuth(path string, cfg Config, mark func()) ssh.AuthMethod {
	path = expandHome(path)
	b, err := os.ReadFile(path)
	if err != nil {
		cfg.Prompter.Info("ключ недоступен: " + err.Error())
		return nil
	}
	return ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
		if mark != nil {
			mark()
		}
		s, err := ssh.ParsePrivateKey(b)
		if err == nil {
			return []ssh.Signer{s}, nil
		}
		var pe *ssh.PassphraseMissingError
		if !errors.As(err, &pe) {
			return nil, err
		}
		for i := 0; i < 3; i++ {
			pass, perr := cfg.Prompter.Secret(context.Background(), "Passphrase для "+path)
			if perr != nil {
				return nil, perr
			}
			s, err = ssh.ParsePrivateKeyWithPassphrase(b, []byte(pass))
			if err == nil {
				return []ssh.Signer{s}, nil
			}
		}
		return nil, err
	})
}

func expandHome(p string) string { return ExpandHome(p) }

// ExpandHome turns "~/x" (or "~\\x" on Windows) into a path under the home folder.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return h
			}
			return filepath.Join(h, filepath.FromSlash(p[2:]))
		}
	}
	return p
}

func closeAll(cs []*ssh.Client) {
	for i := len(cs) - 1; i >= 0; i-- {
		cs[i].Close()
	}
}

// Close shuts the target session and every jump behind it.
func (c *Client) Close() error {
	var err error
	c.once.Do(func() {
		if c.closed != nil { // nil for a Client built around a bare *ssh.Client
			close(c.closed)
		}
		if c.Client != nil {
			err = c.Client.Close()
		}
		closeAll(c.jumps)
	})
	return err
}

// Run executes a command and captures output. Stdin is empty. Honors ctx.
func (c *Client) Run(ctx context.Context, cmd string) (Result, error) {
	return c.RunInput(ctx, cmd, nil)
}

// RunInput executes cmd feeding stdin.
func (c *Client) RunInput(ctx context.Context, cmd string, stdin []byte) (Result, error) {
	t0 := time.Now()
	sess, err := c.NewSession()
	if err != nil {
		return Result{}, err
	}
	defer sess.Close()
	// The output buffers are locked: on timeout we read what arrived so far
	// while the session's copy goroutines may still be writing.
	var out, errb lockedBuffer
	sess.Stdout = &out
	sess.Stderr = &errb
	if stdin != nil {
		sess.Stdin = bytes.NewReader(stdin)
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		select { // let the copiers flush what is already here
		case <-done:
		case <-time.After(2 * time.Second):
		}
		return Result{Stdout: out.String(), Stderr: errb.String(), Code: -1, Took: time.Since(t0)}, ctx.Err()
	case err = <-done:
	}
	res := Result{Stdout: out.String(), Stderr: errb.String(), Took: time.Since(t0)}
	if err != nil {
		var ee *ssh.ExitError
		if errors.As(err, &ee) {
			res.Code = ee.ExitStatus()
			return res, nil
		}
		res.Code = -1
		return res, err
	}
	return res, nil
}

// Sudo wraps cmd so it runs as root when the user is not root. Password sudo is
// not supported in MVP: NOPASSWD or root login is required (documented).
func (c *Client) Sudo(cmd string) string {
	if c.Server.User == "root" {
		return cmd
	}
	return "sudo -n sh -c " + ShellQuote(cmd)
}

// ShellQuote single-quotes s for POSIX sh.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ClientIP returns the address the *server* sees for us (from $SSH_CONNECTION).
// Through Tor this is the exit node, which GR-3 must never whitelist.
func (c *Client) ClientIP(ctx context.Context) (string, error) {
	r, err := c.Run(ctx, `printf '%s' "$SSH_CONNECTION"`)
	if err != nil {
		return "", err
	}
	f := strings.Fields(r.Stdout)
	if len(f) < 1 {
		return "", errors.New("SSH_CONNECTION not set")
	}
	return f[0], nil
}

// Shell starts an interactive PTY session wired to the given streams.
func (c *Client) Shell(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, w, h int, resize <-chan [2]int) error {
	sess, err := c.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	term := os.Getenv("TERM")
	if term == "" {
		term = "xterm-256color"
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200}
	if err := sess.RequestPty(term, h, w, modes); err != nil {
		return err
	}
	sess.Stdin, sess.Stdout, sess.Stderr = stdin, stdout, stderr
	if err := sess.Shell(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- sess.Wait() }()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case sz := <-resize:
			_ = sess.WindowChange(sz[1], sz[0])
		case err := <-done:
			return err
		}
	}
}

// ParsePort extracts a port from "host:port".
func ParsePort(addr string) int {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 22
	}
	n, _ := strconv.Atoi(p)
	return n
}

// droppedByServer reports a connection the peer closed mid-handshake.
func droppedByServer(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") || strings.Contains(msg, "eof") || strings.Contains(msg, "broken pipe")
}

// pausingPrompter wraps a Prompter and suspends the handshake deadline of the
// connection being negotiated while the user answers a prompt. Without it a
// slow route (Tor) plus a human reading a host-key fingerprint or typing a
// TOTP code would exceed cfg.Timeout and the handshake would fail with
// "i/o timeout" right after the user confirmed.
type pausingPrompter struct {
	Prompter
	timeout time.Duration
	mu      sync.Mutex
	conn    net.Conn
}

func (p *pausingPrompter) attach(c net.Conn) {
	p.mu.Lock()
	p.conn = c
	p.mu.Unlock()
}

func (p *pausingPrompter) pause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil {
		_ = p.conn.SetDeadline(time.Time{})
	}
}

func (p *pausingPrompter) resume() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil {
		_ = p.conn.SetDeadline(time.Now().Add(p.timeout))
	}
}

func (p *pausingPrompter) Secret(ctx context.Context, prompt string) (string, error) {
	p.pause()
	defer p.resume()
	return p.Prompter.Secret(ctx, prompt)
}

func (p *pausingPrompter) Confirm(ctx context.Context, title, body string) (bool, error) {
	p.pause()
	defer p.resume()
	return p.Prompter.Confirm(ctx, title, body)
}

func (p *pausingPrompter) Challenge(ctx context.Context, name, instruction string, questions []string, echos []bool) ([]string, error) {
	p.pause()
	defer p.resume()
	return p.Prompter.Challenge(ctx, name, instruction, questions, echos)
}

// hostKeyAlgorithms picks the host key types to negotiate. When a key is already
// pinned for addr, only that key's type is offered (as OpenSSH does): otherwise a
// server that later prefers another type would look like a changed host key.
// For unknown hosts modern types come first so TOFU shows an ed25519 fingerprint.
func hostKeyAlgorithms(addr string, cfg Config) []string {
	if cfg.KnownHosts != nil {
		if k, err := cfg.KnownHosts.Lookup(addr); err == nil && k != nil {
			if k.Type() == ssh.KeyAlgoRSA {
				// RSA keys sign with SHA-2 on modern servers; plain ssh-rsa (SHA-1) last.
				return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
			}
			return []string{k.Type()}
		}
	}
	return []string{
		ssh.KeyAlgoED25519,
		ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
		ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
	}
}

// lockedBuffer is a bytes.Buffer safe for one writer and concurrent readers.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
