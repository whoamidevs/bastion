// Package transport builds the proxy chain in front of an SSH connection.
//
// Design rules (TЗ §4.2):
//   - hostnames are passed to the proxy untouched → remote DNS, no local leaks;
//   - the Tor hop uses per-profile SOCKS credentials → stream isolation;
//   - every hop is testable on its own for step-by-step diagnostics.
package transport

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"bastion/internal/inventory"
)

// ContextDialer is what every link in the chain implements.
type ContextDialer interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

// Options tune chain construction.
type Options struct {
	TorSocks       string        // default Tor SOCKS endpoint when hop.Addr is empty
	ConnectTimeout time.Duration // per-hop dial timeout
	// TorOnly refuses (in Probe and HTTPClient) hops that do not start with Tor.
	TorOnly bool
	// IsolationKey seeds Tor SOCKS credentials so different servers get different circuits.
	IsolationKey string
}

// Direct dials without any proxy (local DNS).
type Direct struct{ Timeout time.Duration }

// DialContext implements ContextDialer.
func (d Direct) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	nd := &net.Dialer{Timeout: d.Timeout, KeepAlive: 30 * time.Second}
	return nd.DialContext(ctx, network, addr)
}

// socks5Dialer wraps x/net/proxy so hostnames reach the proxy unresolved.
type socks5Dialer struct {
	addr string
	auth *proxy.Auth
	next ContextDialer
	tor  bool // the proxy is a Tor SOCKS port: errors get Tor-specific hints
}

func (s *socks5Dialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	// proxy.SOCKS5 accepts a forward dialer; our `next` provides it so chains compose.
	fwd := forwardDialer{ctx: ctx, next: s.next}
	d, err := proxy.SOCKS5("tcp", s.addr, s.auth, fwd)
	if err != nil {
		return nil, err
	}
	cd, ok := d.(proxy.ContextDialer)
	if !ok {
		return nil, errors.New("socks5: dialer lacks context support")
	}
	c, err := cd.DialContext(ctx, network, addr)
	if err != nil {
		if s.tor {
			return nil, fmt.Errorf("tor %s → %s: %w", s.addr, addr, err)
		}
		return nil, fmt.Errorf("socks5 %s → %s: %w", s.addr, addr, err)
	}
	return c, nil
}

// forwardDialer adapts a ContextDialer to proxy.Dialer / proxy.ContextDialer.
type forwardDialer struct {
	ctx  context.Context
	next ContextDialer
}

func (f forwardDialer) Dial(network, addr string) (net.Conn, error) {
	return f.next.DialContext(f.ctx, network, addr)
}
func (f forwardDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f.next.DialContext(ctx, network, addr)
}

// httpConnectDialer speaks HTTP CONNECT; the target hostname is sent to the proxy as-is.
type httpConnectDialer struct {
	addr string
	user string
	pass string
	next ContextDialer
}

func (h *httpConnectDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	c, err := h.next.DialContext(ctx, "tcp", h.addr)
	if err != nil {
		return nil, fmt.Errorf("http proxy %s: %w", h.addr, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: addr},
		Host:   addr,
		Header: http.Header{},
	}
	if h.user != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(h.user + ":" + h.pass))
		req.Header.Set("Proxy-Authorization", "Basic "+cred)
	}
	if err := req.Write(c); err != nil {
		c.Close()
		return nil, fmt.Errorf("http proxy %s: write CONNECT: %w", h.addr, err)
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("http proxy %s: read response: %w", h.addr, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.Close()
		return nil, fmt.Errorf("http proxy %s: CONNECT %s refused: %s", h.addr, addr, resp.Status)
	}
	_ = c.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: c, r: br}, nil
	}
	return c, nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// Build composes dialers for every non-jump hop in order. Jump hops are handled
// by the SSH layer (they need an SSH client), so Build stops at the first jump
// and returns its index; the caller continues from there.
func Build(hops []inventory.Hop, opt Options) (ContextDialer, int, error) {
	var d ContextDialer = Direct{Timeout: opt.ConnectTimeout}
	for i, h := range hops {
		switch h.Kind {
		case inventory.HopDirect:
			// nothing to wrap
		case inventory.HopSocks5:
			auth, err := proxyAuth(h)
			if err != nil {
				return nil, i, err
			}
			d = &socks5Dialer{addr: h.Addr, auth: auth, next: d}
		case inventory.HopHTTP:
			pass, err := hopPassword(h)
			if err != nil {
				return nil, i, err
			}
			d = &httpConnectDialer{addr: h.Addr, user: h.User, pass: pass, next: d}
		case inventory.HopTor:
			addr := h.Addr
			if addr == "" {
				addr = ResolveTorSocks(opt.TorSocks)
			}
			var auth *proxy.Auth
			if h.Isolate {
				auth = isolationAuth(opt.IsolationKey)
			}
			d = &socks5Dialer{addr: addr, auth: auth, next: d, tor: true}
		case inventory.HopJump:
			return d, i, nil
		default:
			return nil, i, fmt.Errorf("unknown hop kind %q", h.Kind)
		}
	}
	return d, len(hops), nil
}

func proxyAuth(h inventory.Hop) (*proxy.Auth, error) {
	if h.User == "" && h.PasswordEnv == "" {
		return nil, nil
	}
	pass, err := hopPassword(h)
	if err != nil {
		return nil, err
	}
	return &proxy.Auth{User: h.User, Password: pass}, nil
}

func hopPassword(h inventory.Hop) (string, error) {
	if h.PasswordEnv == "" {
		return "", nil
	}
	v, ok := os.LookupEnv(h.PasswordEnv)
	if !ok {
		return "", fmt.Errorf("proxy password env %s is not set", h.PasswordEnv)
	}
	return v, nil
}

// isolationAuth derives stable-per-profile but unguessable SOCKS credentials.
// Tor's IsolateSOCKSAuth (on by default) puts different credentials on different circuits.
func isolationAuth(key string) *proxy.Auth {
	if key == "" {
		var b [8]byte
		_, _ = rand.Read(b[:])
		key = hex.EncodeToString(b[:])
	}
	var salt [8]byte
	_, _ = rand.Read(salt[:])
	// Username identifies the profile; password changes per process so NEWNYM-like
	// freshness happens on restart without correlating sessions.
	return &proxy.Auth{User: "bastion-" + key, Password: hex.EncodeToString(salt[:])}
}

// Step is one stage of route diagnostics.
type Step struct {
	Name    string
	OK      bool
	Skipped bool
	Err     error
	Took    time.Duration
	Detail  string
}

// Probe checks each proxy hop reachability (TCP to the proxy itself), then a
// CONNECT through the whole chain to target. Jump hops are reported but tested
// by the SSH layer.
func Probe(ctx context.Context, hops []inventory.Hop, target string, opt Options) []Step {
	var steps []Step
	if err := CheckHops(hops, opt.TorOnly); err != nil {
		return []Step{{Name: "Маршрут", Err: err, Detail: "соединение не начато"}}
	}
	timeout := opt.ConnectTimeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	// 1. each proxy endpoint reachable
	for _, h := range hops {
		if h.Kind == inventory.HopDirect {
			continue
		}
		addr := h.Addr
		if h.Kind == inventory.HopTor && addr == "" {
			addr = ResolveTorSocks(opt.TorSocks)
		}
		name := fmt.Sprintf("%s %s отвечает", kindLabel(h.Kind), addr)
		if h.Kind == inventory.HopJump {
			name = "Промежуточный сервер " + addr
			steps = append(steps, Step{Name: name, Skipped: true, Detail: "проверяется на этапе SSH"})
			break
		}
		st := Step{Name: name}
		t0 := time.Now()
		dctx, cancel := context.WithTimeout(ctx, timeout)
		c, err := (Direct{Timeout: timeout}).DialContext(dctx, "tcp", addr)
		cancel()
		st.Took = time.Since(t0)
		if err != nil {
			st.Err = err
			st.Detail = hint(h.Kind, err)
			steps = append(steps, st)
			return steps
		}
		c.Close()
		st.OK = true
		steps = append(steps, st)
	}
	// 2. through the chain to target
	d, stop, err := Build(hops, opt)
	if err != nil {
		steps = append(steps, Step{Name: "Сборка маршрута", Err: err})
		return steps
	}
	if stop < len(hops) {
		return steps // jump hop next; SSH layer continues
	}
	st := Step{Name: "Соединение с " + target + " " + chainLabel(hops)}
	t0 := time.Now()
	dctx, cancel := context.WithTimeout(ctx, timeout*2)
	c, err := d.DialContext(dctx, "tcp", target)
	cancel()
	st.Took = time.Since(t0)
	if err != nil {
		st.Err = err
		st.Detail = hint("", err)
	} else {
		c.Close()
		st.OK = true
	}
	steps = append(steps, st)
	return steps
}

func kindLabel(k inventory.HopKind) string {
	switch k {
	case inventory.HopTor:
		return "Tor на"
	case inventory.HopSocks5:
		return "SOCKS5-прокси"
	case inventory.HopHTTP:
		return "HTTP-прокси"
	case inventory.HopJump:
		return "промежуточный сервер"
	}
	return string(k)
}

// chainLabel describes how the target is reached: "через Tor", "через прокси", "напрямую".
func chainLabel(hops []inventory.Hop) string {
	var parts []string
	for _, h := range hops {
		switch h.Kind {
		case inventory.HopTor:
			parts = append(parts, "Tor")
		case inventory.HopSocks5, inventory.HopHTTP:
			parts = append(parts, "прокси "+h.Addr)
		case inventory.HopJump:
			parts = append(parts, "сервер "+h.Addr)
		}
	}
	if len(parts) == 0 {
		return "напрямую"
	}
	return "через " + strings.Join(parts, " → ")
}

// HTTPClient returns an http.Client whose connections go through the given
// hops (proxies and Tor only; a jump hop is not supported here). It is used to
// ask check.torproject.org which exit address the chain presents.
func HTTPClient(hops []inventory.Hop, opt Options) (*http.Client, error) {
	if err := CheckHops(hops, opt.TorOnly); err != nil {
		return nil, err
	}
	d, stop, err := Build(hops, opt)
	if err != nil {
		return nil, err
	}
	if stop < len(hops) {
		return nil, errors.New("маршрут с промежуточным сервером: проверка выходного адреса недоступна")
	}
	tr := &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true, ForceAttemptHTTP2: false}
	return &http.Client{Transport: tr, Timeout: 45 * time.Second}, nil
}

func hint(k inventory.HopKind, err error) string {
	msg := err.Error()
	switch {
	case k == inventory.HopTor && strings.Contains(msg, "connection refused"):
		return "Tor не запущен. Запустите `tor` или укажите другой SOCKS-адрес."
	case k == inventory.HopTor && strings.Contains(msg, "general SOCKS server failure"):
		return "Tor не смог открыть соединение: для .onion — адрес неверный, сервис выключен или дескриптор ещё не опубликован; иначе цепочка не построилась — подождите и повторите или смените маршрут."
	case k == inventory.HopTor && (strings.Contains(msg, "host unreachable") || strings.Contains(msg, "TTL expired")):
		return "Tor не смог достучаться до хоста: сервер или сеть блокирует exit-ноды, попробуйте NEWNYM или другой маршрут."
	case strings.Contains(msg, "connection refused"):
		return "Порт закрыт или сервис не слушает."
	case strings.Contains(msg, "i/o timeout") || strings.Contains(msg, "deadline exceeded"):
		return "Таймаут: хост недоступен или фаервол молча режет пакеты."
	case strings.Contains(msg, "no such host"):
		return "Имя не резолвится локально. Через Tor/прокси имена резолвит прокси — проверьте маршрут."
	case strings.Contains(msg, "host unreachable"):
		return "Сервер/сеть банит exit-ноду Tor или путь недоступен. Попробуйте NEWNYM или другой маршрут."
	}
	return ""
}
