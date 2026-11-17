package sshx

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"bastion/internal/inventory"
)

// testServer is a minimal in-process sshd: password "secret" or any key for user
// "root"; "exec" requests run through /bin/sh so tests exercise real commands.
type testServer struct {
	addr   string
	hostFP string
	ln     net.Listener
	wg     sync.WaitGroup
	pubKey ssh.PublicKey
}

func newTestServer(t *testing.T, allowedKey ssh.PublicKey) *testServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "root" && string(pass) == "secret" {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if allowedKey != nil && string(k.Marshal()) == string(allowedKey.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts := &testServer{addr: ln.Addr().String(), hostFP: ssh.FingerprintSHA256(signer.PublicKey()), ln: ln, pubKey: signer.PublicKey()}
	ts.wg.Add(1)
	go func() {
		defer ts.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go ts.handle(c, cfg)
		}
	}()
	t.Cleanup(func() { ln.Close(); ts.wg.Wait() })
	return ts
}

func (ts *testServer) handle(nc net.Conn, cfg *ssh.ServerConfig) {
	conn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	for ch := range chans {
		if ch.ChannelType() != "session" {
			ch.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		c, rq, err := ch.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer c.Close()
			for r := range rq {
				switch r.Type {
				case "exec":
					cmd := string(r.Payload[4:])
					r.Reply(true, nil)
					code := runSh(cmd, c)
					c.SendRequest("exit-status", false, ssh.Marshal(struct{ S uint32 }{uint32(code)}))
					return
				case "env", "pty-req", "shell":
					r.Reply(true, nil)
				default:
					r.Reply(false, nil)
				}
			}
		}()
	}
}

func runSh(cmd string, c ssh.Channel) int {
	x := exec.Command("/bin/sh", "-c", cmd)
	x.Env = append(os.Environ(), "SSH_CONNECTION=203.0.113.7 51234 10.0.0.1 22")
	x.Stdout, x.Stderr, x.Stdin = c, c.Stderr(), c
	if err := x.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return 1
	}
	return 0
}

type scriptedPrompter struct {
	secret  string
	confirm bool
	asked   []string
}

func (p *scriptedPrompter) Secret(_ context.Context, prompt string) (string, error) {
	p.asked = append(p.asked, "secret:"+prompt)
	return p.secret, nil
}
func (p *scriptedPrompter) Confirm(_ context.Context, title, body string) (bool, error) {
	p.asked = append(p.asked, "confirm:"+title)
	return p.confirm, nil
}
func (p *scriptedPrompter) Challenge(context.Context, string, string, []string, []bool) ([]string, error) {
	return nil, io.EOF
}
func (p *scriptedPrompter) Info(string) {}

func writeKey(t *testing.T) (string, ssh.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pem, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(path, pemBytes(pem), 0o600); err != nil {
		t.Fatal(err)
	}
	spub, _ := ssh.NewPublicKey(pub)
	return path, spub
}

func TestConnect_TOFU_Pin_Run(t *testing.T) {
	keyPath, pub := writeKey(t)
	ts := newTestServer(t, pub)
	host, port, _ := net.SplitHostPort(ts.addr)
	sv := inventory.Server{ID: "t1", Name: "t", Host: host, Port: ParsePort(ts.addr), User: "root", KeyFile: keyPath}
	_ = port
	kh, err := NewHostKeyStore(filepath.Join(t.TempDir(), "known_hosts"))
	if err != nil {
		t.Fatal(err)
	}
	pr := &scriptedPrompter{confirm: true}
	var pinned string
	cfg := Config{Route: inventory.Direct, Timeout: 5 * time.Second, KnownHosts: kh, Prompter: pr,
		OnHostKeyPinned: func(fp string) { pinned = fp }}
	ctx := context.Background()
	c, err := Connect(ctx, sv, cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()
	if c.Fingerprint != ts.hostFP || pinned != ts.hostFP {
		t.Fatalf("fingerprint mismatch: %s / %s vs %s", c.Fingerprint, pinned, ts.hostFP)
	}
	if c.AuthMethod != "key" {
		t.Fatalf("auth method %s", c.AuthMethod)
	}
	if len(pr.asked) != 1 || !strings.HasPrefix(pr.asked[0], "confirm:") {
		t.Fatalf("expected one TOFU confirm, got %v", pr.asked)
	}
	r, err := c.Run(ctx, "echo hello; echo err >&2; exit 3")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(r.Stdout) != "hello" || strings.TrimSpace(r.Stderr) != "err" || r.Code != 3 {
		t.Fatalf("bad result %+v", r)
	}
	ip, err := c.ClientIP(ctx)
	if err != nil || ip != "203.0.113.7" {
		t.Fatalf("client ip %q %v", ip, err)
	}

	// Second connect: key already known → no prompt.
	pr2 := &scriptedPrompter{confirm: false}
	cfg.Prompter = pr2
	c2, err := Connect(ctx, sv, cfg)
	if err != nil {
		t.Fatalf("second connect: %v", err)
	}
	c2.Close()
	if len(pr2.asked) != 0 {
		t.Fatalf("unexpected prompts %v", pr2.asked)
	}

	// Different server key on same host:port → blocked.
	ts.ln.Close()
	ts.wg.Wait()
	ts2 := newTestServer(t, pub)
	sv2 := sv
	sv2.Host, sv2.Port = "127.0.0.1", ParsePort(ts2.addr)
	// Pin the OLD server's key under the NEW server's address → must be detected as a change.
	if err := kh.Replace(ts2.addr, ts.pubKey); err != nil {
		t.Fatal(err)
	}
	_, err = Connect(ctx, sv2, cfg)
	var hk *HostKeyChangedError
	if err == nil || !errorsAs(err, &hk) {
		t.Fatalf("expected HostKeyChangedError, got %v", err)
	}
	if hk.Pinned != ts.hostFP || hk.Offered != ts2.hostFP {
		t.Fatalf("bad fingerprints in error: %+v", hk)
	}

	// The server was reinstalled on purpose: forget the old key (every port of
	// the host goes), then the next connect is a first contact again.
	if err := kh.Add("127.0.0.1:9", ts.pubKey); err != nil {
		t.Fatal(err)
	}
	n, err := kh.Forget("127.0.0.1")
	if err != nil || n != 3 { // both test servers plus the extra port
		t.Fatalf("forget: n=%d err=%v", n, err)
	}
	if k, _ := kh.Lookup(ts2.addr); k != nil {
		t.Fatal("key still stored after Forget")
	}
	pr3 := &scriptedPrompter{confirm: true}
	cfg.Prompter = pr3
	c3, err := Connect(ctx, sv2, cfg)
	if err != nil {
		t.Fatalf("connect after forget: %v", err)
	}
	c3.Close()
	if c3.Fingerprint != ts2.hostFP || len(pr3.asked) != 1 {
		t.Fatalf("expected TOFU prompt for the new key, got %v (fp %s)", pr3.asked, c3.Fingerprint)
	}
}

func TestConnect_PasswordFallback_And_KeyOnly(t *testing.T) {
	ts := newTestServer(t, nil)
	sv := inventory.Server{ID: "t2", Host: "127.0.0.1", Port: ParsePort(ts.addr), User: "root", AskPassword: true}
	kh, _ := NewHostKeyStore(filepath.Join(t.TempDir(), "known_hosts"))
	pr := &scriptedPrompter{secret: "secret", confirm: true}
	cfg := Config{Route: inventory.Direct, Timeout: 5 * time.Second, KnownHosts: kh, Prompter: pr}
	c, err := Connect(context.Background(), sv, cfg)
	if err != nil {
		t.Fatalf("password connect: %v", err)
	}
	c.Close()
	if c.AuthMethod != "password" {
		t.Fatalf("method %s", c.AuthMethod)
	}
	// GR-1 verification session: key-only must NOT fall back to password.
	cfg.KeyOnly = true
	os.Unsetenv("SSH_AUTH_SOCK")
	_, err = Connect(context.Background(), sv, cfg)
	if err == nil {
		t.Fatal("key-only connect unexpectedly succeeded with password")
	}
}

func TestDiagnose_Direct(t *testing.T) {
	keyPath, pub := writeKey(t)
	ts := newTestServer(t, pub)
	sv := inventory.Server{ID: "t3", Host: "127.0.0.1", Port: ParsePort(ts.addr), User: "root", KeyFile: keyPath}
	kh, _ := NewHostKeyStore(filepath.Join(t.TempDir(), "known_hosts"))
	cfg := Config{Route: inventory.Direct, Timeout: 5 * time.Second, KnownHosts: kh, Prompter: &scriptedPrompter{confirm: true}}
	steps := Diagnose(context.Background(), sv, cfg)
	if len(steps) != 3 {
		t.Fatalf("steps: %+v", steps)
	}
	for _, s := range steps {
		if !s.OK {
			t.Fatalf("step %s failed: %v", s.Name, s.Err)
		}
	}
}

func TestDiagnose_TorDown(t *testing.T) {
	// Point "tor" at a closed port: first step must fail with a human hint.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	sv := inventory.Server{ID: "t4", Host: "example.onion", Port: 22, User: "root", AskPassword: true}
	cfg := Config{Route: inventory.ViaTor, TorSocks: addr, Timeout: 2 * time.Second, Prompter: &scriptedPrompter{}}
	steps := Diagnose(context.Background(), sv, cfg)
	if len(steps) != 1 || steps[0].Err == nil || !strings.Contains(steps[0].Detail, "Tor не запущен") {
		t.Fatalf("steps: %+v", steps)
	}
}
