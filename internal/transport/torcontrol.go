package transport

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// Tor control port: Bastion only reads from it (which relays carry a stream,
// and their countries from Tor's own GeoIP base). The one order it ever gives
// goes to its own Tor (owntor.go): to end.

// Default control ports: the tor daemon (9051) and Tor Browser (9151).
const (
	DefaultTorControl = "127.0.0.1:9051"
	TorBrowserControl = "127.0.0.1:9151"
)

// ErrNoControl means Tor's control port is off or refuses us.
var ErrNoControl = errors.New("управление Tor недоступно")

// TorRelay is one relay of a Tor circuit.
type TorRelay struct {
	Role    string `json:"role"` // guard | middle | exit | rend (rendezvous point of an .onion circuit)
	Nick    string `json:"nick,omitempty"`
	FP      string `json:"fp,omitempty"`
	IP      string `json:"ip,omitempty"`
	Country string `json:"country,omitempty"` // ISO code, upper case; "" when unknown
}

// TorControl is an authenticated control connection.
type TorControl struct {
	c  net.Conn
	r  *bufio.Reader
	to time.Duration
}

// ControlAddrFor picks the control port that belongs to a SOCKS endpoint: the
// configured one, except that Tor Browser's SOCKS 9150 pairs with 9151.
func ControlAddrFor(socks, control string) string {
	if control == "" {
		control = DefaultTorControl
	}
	if p := current.Load(); p != nil && socks == DefaultTorSocks {
		return p[1]
	}
	if control == DefaultTorControl && ResolveTorSocks(socks) == TorBrowserSocks {
		return TorBrowserControl
	}
	return control
}

// DialTorControl connects and authenticates (no auth, cookie or safe cookie;
// a control password is not supported).
func DialTorControl(ctx context.Context, addr string) (*TorControl, error) {
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoControl, err)
	}
	tc := &TorControl{c: c, r: bufio.NewReader(c), to: 10 * time.Second}
	if err := tc.auth(); err != nil {
		c.Close()
		return nil, err
	}
	return tc, nil
}

func (t *TorControl) Close() error { return t.c.Close() }

// cmd sends one command and returns the reply lines without the status codes.
// Multi-line data ("250+key=" … ".") is returned line by line.
func (t *TorControl) cmd(line string) ([]string, error) {
	_ = t.c.SetDeadline(time.Now().Add(t.to))
	if _, err := fmt.Fprintf(t.c, "%s\r\n", line); err != nil {
		return nil, err
	}
	var out []string
	for {
		l, err := t.r.ReadString('\n')
		if err != nil {
			return out, err
		}
		l = strings.TrimRight(l, "\r\n")
		if len(l) < 4 {
			continue
		}
		code, sep, rest := l[:3], l[3], l[4:]
		if code[0] != '2' {
			return out, fmt.Errorf("tor: %s", l)
		}
		switch sep {
		case ' ':
			if rest != "OK" {
				out = append(out, rest)
			}
			return out, nil
		case '-':
			out = append(out, rest)
		case '+':
			out = append(out, rest)
			for {
				d, err := t.r.ReadString('\n')
				if err != nil {
					return out, err
				}
				d = strings.TrimRight(d, "\r\n")
				if d == "." {
					break
				}
				out = append(out, strings.TrimPrefix(d, "."))
			}
		}
	}
}

func (t *TorControl) auth() error {
	lines, err := t.cmd("PROTOCOLINFO 1")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoControl, err)
	}
	var methods, cookieFile string
	for _, l := range lines {
		if strings.HasPrefix(l, "AUTH ") {
			for _, f := range splitQuoted(l[5:]) {
				if v, ok := strings.CutPrefix(f, "METHODS="); ok {
					methods = v
				}
				if v, ok := strings.CutPrefix(f, "COOKIEFILE="); ok {
					cookieFile = v
				}
			}
		}
	}
	has := func(m string) bool {
		for _, x := range strings.Split(methods, ",") {
			if x == m {
				return true
			}
		}
		return false
	}
	switch {
	case has("NULL"):
		_, err = t.cmd("AUTHENTICATE")
	case has("SAFECOOKIE") && cookieFile != "":
		err = t.safeCookie(cookieFile)
	case has("COOKIE") && cookieFile != "":
		var b []byte
		if b, err = os.ReadFile(cookieFile); err == nil {
			_, err = t.cmd("AUTHENTICATE " + hex.EncodeToString(b))
		}
	default:
		return fmt.Errorf("%w: Tor просит пароль управления (%s)", ErrNoControl, methods)
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoControl, err)
	}
	return nil
}

// safeCookie implements SAFECOOKIE: prove we can read the cookie without
// sending it (control-spec 3.24).
func (t *TorControl) safeCookie(file string) error {
	cookie, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	lines, err := t.cmd("AUTHCHALLENGE SAFECOOKIE " + hex.EncodeToString(nonce))
	if err != nil || len(lines) == 0 {
		return fmt.Errorf("authchallenge: %v", err)
	}
	var serverHash, serverNonce []byte
	for _, f := range strings.Fields(lines[0]) {
		if v, ok := strings.CutPrefix(f, "SERVERHASH="); ok {
			serverHash, _ = hex.DecodeString(v)
		}
		if v, ok := strings.CutPrefix(f, "SERVERNONCE="); ok {
			serverNonce, _ = hex.DecodeString(v)
		}
	}
	msg := append(append(append([]byte{}, cookie...), nonce...), serverNonce...)
	mac := func(key string) []byte {
		h := hmac.New(sha256.New, []byte(key))
		h.Write(msg)
		return h.Sum(nil)
	}
	if !hmac.Equal(mac("Tor safe cookie authentication server-to-controller hash"), serverHash) {
		return errors.New("tor: ответ на проверку cookie не совпал")
	}
	_, err = t.cmd("AUTHENTICATE " + hex.EncodeToString(mac("Tor safe cookie authentication controller-to-server hash")))
	return err
}

// getinfo returns the value of one GETINFO key ("" when Tor has none).
func (t *TorControl) getinfo(key string) (string, error) {
	lines, err := t.cmd("GETINFO " + key)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i, l := range lines {
		if i == 0 {
			l = strings.TrimPrefix(l, key+"=")
		}
		if b.Len() > 0 && l != "" {
			b.WriteByte('\n')
		}
		b.WriteString(l)
	}
	return strings.TrimSpace(b.String()), nil
}

// Country returns the ISO code Tor's GeoIP base has for ip ("" when unknown).
func (t *TorControl) Country(ip string) string {
	if net.ParseIP(ip) == nil {
		return ""
	}
	v, err := t.getinfo("ip-to-country/" + ip)
	if err != nil || len(v) != 2 || v == "??" {
		return ""
	}
	return strings.ToUpper(v)
}

// CircuitFor finds the circuit that carries the open stream to target
// ("host:port", as it was handed to the SOCKS port) and describes its relays.
// Tor lists a stream by the address it resolved the name to, so for a host
// name the stream is matched by port, then by serverIP (the server's own
// address, when known) or by seenIP (what the server sees = the exit relay).
func (t *TorControl) CircuitFor(target, serverIP, seenIP string) ([]TorRelay, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	streams, err := t.getinfo("stream-status")
	if err != nil {
		return nil, err
	}
	type cand struct{ circ, ip string }
	var exact, byPort []cand
	for _, l := range strings.Split(streams, "\n") {
		f := strings.Fields(l)
		// StreamID StreamStatus CircuitID Target
		if len(f) < 4 || f[2] == "0" || f[1] != "SUCCEEDED" {
			continue
		}
		h, p, err := net.SplitHostPort(f[3])
		if err != nil || p != port {
			continue
		}
		c := cand{circ: f[2], ip: h}
		if strings.EqualFold(h, host) || (serverIP != "" && h == serverIP) {
			exact = append(exact, c)
		}
		byPort = append(byPort, c)
	}
	pick := ""
	switch {
	case len(exact) > 0:
		pick = exact[0].circ
	case net.ParseIP(host) == nil && len(byPort) == 1:
		pick = byPort[0].circ
	}
	circuits, err := t.getinfo("circuit-status")
	if err != nil {
		return nil, err
	}
	paths := map[string][2]string{} // circuit → path, purpose
	for _, l := range strings.Split(circuits, "\n") {
		f := strings.Fields(l)
		if len(f) >= 3 {
			purpose := ""
			for _, x := range f[3:] {
				if v, ok := strings.CutPrefix(x, "PURPOSE="); ok {
					purpose = v
				}
			}
			paths[f[0]] = [2]string{f[2], purpose}
		}
	}
	if pick == "" && net.ParseIP(host) == nil && seenIP != "" {
		// Several streams on this port: the one whose exit relay the server sees.
		for _, c := range byPort {
			if p, ok := paths[c.circ]; ok {
				rs := t.relays(p[0], p[1])
				if len(rs) > 0 && rs[len(rs)-1].IP == seenIP {
					return rs, nil
				}
			}
		}
	}
	if pick == "" {
		return nil, fmt.Errorf("Tor не нашёл соединение с %s", target)
	}
	p, ok := paths[pick]
	if !ok {
		return nil, fmt.Errorf("Tor не описал цепочку %s", pick)
	}
	return t.relays(p[0], p[1]), nil
}

// relays turns "$FP~nick,$FP~nick,…" into relays with addresses and countries.
func (t *TorControl) relays(path, purpose string) []TorRelay {
	items := strings.Split(path, ",")
	out := make([]TorRelay, 0, len(items))
	for i, it := range items {
		fp, nick := it, ""
		if j := strings.IndexAny(it, "~="); j >= 0 {
			fp, nick = it[:j], it[j+1:]
		}
		fp = strings.TrimPrefix(fp, "$")
		r := TorRelay{FP: fp, Nick: nick, Role: "middle"}
		switch {
		case i == 0:
			r.Role = "guard"
		case i == len(items)-1 && strings.HasPrefix(purpose, "HS_CLIENT"):
			r.Role = "rend"
		case i == len(items)-1:
			r.Role = "exit"
		}
		if ns, err := t.getinfo("ns/id/" + fp); err == nil {
			// "r nick identity digest date time IP ORPort DirPort"
			for _, l := range strings.Split(ns, "\n") {
				if f := strings.Fields(l); len(f) >= 8 && f[0] == "r" {
					if r.Nick == "" {
						r.Nick = f[1]
					}
					r.IP = f[6]
				}
			}
		}
		r.Country = t.Country(r.IP)
		out = append(out, r)
	}
	return out
}

// splitQuoted splits on spaces outside double quotes and unquotes values.
func splitQuoted(s string) []string {
	var out []string
	var b strings.Builder
	inQ, esc := false, false
	octal := func(c byte) bool { return c >= '0' && c <= '7' }
	// Byte by byte: Tor writes a non-ASCII path as octal bytes, "\320\230".
	for i := 0; i < len(s); i++ {
		r := s[i]
		switch {
		case esc && i+2 < len(s) && r <= '3' && octal(r) && octal(s[i+1]) && octal(s[i+2]):
			b.WriteByte((r-'0')<<6 | (s[i+1]-'0')<<3 | (s[i+2] - '0'))
			i += 2
			esc = false
		case esc:
			b.WriteByte(r)
			esc = false
		case r == '\\' && inQ:
			esc = true
		case r == '"':
			inQ = !inQ
		case r == ' ' && !inQ:
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
		default:
			b.WriteByte(r)
		}
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}
