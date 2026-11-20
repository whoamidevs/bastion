package desktop

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"bastion/internal/inventory"
	"bastion/internal/sshx"
)

// ownConn is one SSH connection Bastion itself opened, as the server saw it
// ($SSH_CONNECTION): the address and source port appear verbatim in sshd's
// "Accepted … from IP port N" line, which is how the Logins view tells
// Bastion's own logins from everybody else's.
type ownConn struct {
	At   time.Time `json:"at"`
	IP   string    `json:"ip"`
	Port int       `json:"port"`
}

type ownConns struct {
	mu     sync.Mutex
	loaded bool
	by     map[string][]ownConn
}

const ownConnsKeep = 500

func (a *App) ownFile() string { return a.stateFile("own-connections.json") }

func (a *App) loadOwnLocked() {
	if a.own.loaded {
		return
	}
	a.own.loaded = true
	a.own.by = map[string][]ownConn{}
	if b, err := os.ReadFile(a.ownFile()); err == nil {
		_ = json.Unmarshal(b, &a.own.by)
	}
}

// noteOwnConn remembers the server-side view of a connection Bastion opened.
func (a *App) noteOwnConn(serverID, sshConnection string) {
	f := strings.Fields(sshConnection)
	if len(f) < 2 || serverID == "" || serverID == "probe" {
		return
	}
	port, err := strconv.Atoi(f[1])
	if err != nil {
		return
	}
	a.own.mu.Lock()
	defer a.own.mu.Unlock()
	a.loadOwnLocked()
	list := append(a.own.by[serverID], ownConn{At: time.Now(), IP: f[0], Port: port})
	if len(list) > ownConnsKeep {
		list = list[len(list)-ownConnsKeep:]
	}
	a.own.by[serverID] = list
	if b, err := json.Marshal(a.own.by); err == nil {
		_ = writeFileAtomic(a.ownFile(), b)
	}
}

// recordOwnConn asks a freshly opened client how the server sees it and
// remembers that. Used for the extra sessions (key check, confirmation).
func (a *App) recordOwnConn(serverID string, c *sshx.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := c.Run(ctx, `printf '%s' "$SSH_CONNECTION"`)
	if err == nil {
		a.noteOwnConn(serverID, r.Stdout)
	}
}

func (a *App) ownConnsFor(serverID string) []ownConn {
	a.own.mu.Lock()
	defer a.own.mu.Unlock()
	a.loadOwnLocked()
	return append([]ownConn(nil), a.own.by[serverID]...)
}

// localKeys returns SHA256 fingerprints of the public keys this computer can
// log in with: ~/.ssh/*.pub, the server's configured key file and whatever the
// ssh-agent holds. Value is a short human label.
func localKeys(sv inventory.Server) map[string]string {
	out := map[string]string{}
	add := func(pk ssh.PublicKey, label string) {
		if pk != nil {
			if _, ok := out[ssh.FingerprintSHA256(pk)]; !ok {
				out[ssh.FingerprintSHA256(pk)] = label
			}
		}
	}
	readPub := func(p string) {
		b, err := os.ReadFile(p)
		if err != nil {
			return
		}
		if pk, _, _, _, err := ssh.ParseAuthorizedKey(b); err == nil {
			add(pk, filepath.Base(strings.TrimSuffix(p, ".pub")))
		}
	}
	if sv.KeyFile != "" {
		kf := expandHome(sv.KeyFile)
		readPub(kf + ".pub")
		if b, err := os.ReadFile(kf); err == nil {
			if signer, err := ssh.ParsePrivateKey(b); err == nil {
				add(signer.PublicKey(), filepath.Base(kf))
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		matches, _ := filepath.Glob(filepath.Join(home, ".ssh", "*.pub"))
		for _, m := range matches {
			readPub(m)
		}
	}
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if conn, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			if keys, err := agent.NewClient(conn).List(); err == nil {
				for _, k := range keys {
					if pk, err := ssh.ParsePublicKey(k.Blob); err == nil {
						label := k.Comment
						if label == "" {
							label = "ssh-agent"
						}
						add(pk, label)
					}
				}
			}
			conn.Close()
		}
	}
	return out
}

// loginKeys is the subset of localKeys that Bastion actually uses for this
// server (its key file and the agent) — removing one of these from the server
// locks Bastion out.
func loginKeys(sv inventory.Server) map[string]bool {
	out := map[string]bool{}
	if sv.KeyFile != "" {
		kf := expandHome(sv.KeyFile)
		if b, err := os.ReadFile(kf + ".pub"); err == nil {
			if pk, _, _, _, err := ssh.ParseAuthorizedKey(b); err == nil {
				out[ssh.FingerprintSHA256(pk)] = true
			}
		}
		if b, err := os.ReadFile(kf); err == nil {
			if signer, err := ssh.ParsePrivateKey(b); err == nil {
				out[ssh.FingerprintSHA256(signer.PublicKey())] = true
			}
		}
	}
	if sv.UseAgent || sv.KeyFile == "" {
		if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
			if conn, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
				_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
				if keys, err := agent.NewClient(conn).List(); err == nil {
					for _, k := range keys {
						if pk, err := ssh.ParsePublicKey(k.Blob); err == nil {
							out[ssh.FingerprintSHA256(pk)] = true
						}
					}
				}
				conn.Close()
			}
		}
	}
	return out
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}
