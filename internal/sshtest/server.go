// Package sshtest is a tiny in-process SSH server used by tests and by the
// fakesshd developer tool. It executes "exec" requests through /bin/sh unless
// a Hook decides to answer them itself (fixture replay).
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"github.com/pkg/sftp"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

// Hook may intercept a command. Return handled=false to fall back to /bin/sh.
type Hook func(cmd string, stdin []byte) (stdout string, code int, handled bool)

// Options configure the server.
type Options struct {
	Addr        string // listen address, default 127.0.0.1:0
	User        string // accepted login, default root
	Password    string // accepted password ("" disables password auth)
	AllowedKeys []ssh.PublicKey
	Hook        Hook
	Env         []string // extra environment for /bin/sh commands
	Rewrite     func(cmd string) string
}

// Server is a running test sshd.
type Server struct {
	Addr        string
	Fingerprint string
	HostKey     ssh.PublicKey
	ln          net.Listener
	wg          sync.WaitGroup
	opt         Options
}

// Start listens and serves in the background.
func Start(opt Options) (*Server, error) {
	if opt.Addr == "" {
		opt.Addr = "127.0.0.1:0"
	}
	if opt.User == "" {
		opt.User = "root"
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() != opt.User {
				return nil, fmt.Errorf("denied")
			}
			for _, a := range opt.AllowedKeys {
				if string(a.Marshal()) == string(k.Marshal()) {
					return nil, nil
				}
			}
			return nil, fmt.Errorf("denied")
		},
	}
	if opt.Password != "" {
		cfg.PasswordCallback = func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == opt.User && string(pass) == opt.Password {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		}
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", opt.Addr)
	if err != nil {
		return nil, err
	}
	s := &Server{Addr: ln.Addr().String(), Fingerprint: ssh.FingerprintSHA256(signer.PublicKey()), HostKey: signer.PublicKey(), ln: ln, opt: opt}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(c, cfg)
		}
	}()
	return s, nil
}

// Close stops the listener.
func (s *Server) Close() {
	s.ln.Close()
	s.wg.Wait()
}

func (s *Server) handle(nc net.Conn, cfg *ssh.ServerConfig) {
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
		go s.session(c, rq)
	}
}

func (s *Server) session(c ssh.Channel, rq <-chan *ssh.Request) {
	defer c.Close()
	var ptyf *os.File
	var wantPty bool
	var cols, rows uint32 = 80, 24
	for r := range rq {
		switch r.Type {
		case "exec":
			cmd := string(r.Payload[4:])
			r.Reply(true, nil)
			code := s.exec(cmd, c)
			c.SendRequest("exit-status", false, ssh.Marshal(struct{ S uint32 }{uint32(code)}))
			return
		case "shell":
			r.Reply(true, nil)
			code := 1
			if wantPty {
				code, ptyf = s.shellPty(c, cols, rows)
			} else {
				code = s.exec("exec /bin/sh -i", c)
			}
			_ = ptyf
			c.SendRequest("exit-status", false, ssh.Marshal(struct{ S uint32 }{uint32(code)}))
			return
		case "pty-req":
			wantPty = true
			var p struct {
				Term       string
				Cols, Rows uint32
				W, H       uint32
				Modes      string
			}
			if ssh.Unmarshal(r.Payload, &p) == nil && p.Cols > 0 {
				cols, rows = p.Cols, p.Rows
			}
			r.Reply(true, nil)
		case "window-change":
			var p struct{ Cols, Rows, W, H uint32 }
			if ssh.Unmarshal(r.Payload, &p) == nil && ptyf != nil {
				_ = pty.Setsize(ptyf, &pty.Winsize{Cols: uint16(p.Cols), Rows: uint16(p.Rows)})
			}
			r.Reply(true, nil)
		case "env":
			r.Reply(true, nil)
		case "subsystem":
			// SFTP over the local file system, for the Files tab and its tests.
			var p struct{ Name string }
			if ssh.Unmarshal(r.Payload, &p) != nil || p.Name != "sftp" {
				r.Reply(false, nil)
				continue
			}
			r.Reply(true, nil)
			if srv, err := sftp.NewServer(c); err == nil {
				_ = srv.Serve()
				srv.Close()
			}
			c.SendRequest("exit-status", false, ssh.Marshal(struct{ S uint32 }{0}))
			return
		default:
			r.Reply(false, nil)
		}
	}
}

// shellPty runs an interactive shell on a real pseudo-terminal.
func (s *Server) shellPty(c ssh.Channel, cols, rows uint32) (int, *os.File) {
	x := exec.Command("/bin/sh", "-i")
	x.Env = append(os.Environ(), append(s.opt.Env, "TERM=xterm-256color", "PS1=fake@bastion:\\w$ ")...)
	f, err := pty.StartWithSize(x, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		fmt.Fprintln(c.Stderr(), "pty:", err)
		return 1, nil
	}
	go func() { _, _ = io.Copy(f, c) }()
	_, _ = io.Copy(c, f)
	code := run(x)
	f.Close()
	return code, f
}

func (s *Server) exec(cmd string, c ssh.Channel) int {
	if s.opt.Rewrite != nil {
		cmd = s.opt.Rewrite(cmd)
	}
	if s.opt.Hook != nil {
		// Read stdin eagerly for every `sh -s` command, whatever stands before it:
		// a hook that does not see the script lets it run on this machine.
		var stdin []byte
		if strings.Contains(cmd, "sh -s") || strings.Contains(cmd, "/bastion-vault") {
			stdin, _ = io.ReadAll(c)
		}
		if out, code, ok := s.opt.Hook(cmd, stdin); ok {
			if strings.HasPrefix(out, "!! ") {
				io.WriteString(c.Stderr(), out)
			} else {
				io.WriteString(c, out)
			}
			return code
		}
		if stdin != nil {
			x := exec.Command("/bin/sh", "-c", cmd)
			x.Env = append(os.Environ(), s.opt.Env...)
			x.Stdout, x.Stderr = c, c.Stderr()
			x.Stdin = bytesReader(stdin)
			return run(x)
		}
	}
	x := exec.Command("/bin/sh", "-c", cmd)
	x.Env = append(os.Environ(), s.opt.Env...)
	x.Stdout, x.Stderr, x.Stdin = c, c.Stderr(), c
	return run(x)
}

func run(x *exec.Cmd) int {
	if err := x.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return 1
	}
	return 0
}
