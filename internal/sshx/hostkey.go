package sshx

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// HostKeyStore pins host keys in a known_hosts file owned by Bastion.
type HostKeyStore struct {
	path string
	mu   sync.Mutex
}

// NewHostKeyStore creates the file if it does not exist.
func NewHostKeyStore(path string) (*HostKeyStore, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	return &HostKeyStore{path: path}, nil
}

// Fingerprint renders SHA256:... for a key.
func Fingerprint(k ssh.PublicKey) string { return ssh.FingerprintSHA256(k) }

// Lookup returns the stored key for addr ("host:port"), or nil.
func (s *HostKeyStore) Lookup(addr string) (ssh.PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cb, err := knownhosts.New(s.path)
	if err != nil {
		return nil, err
	}
	// knownhosts gives us the stored key only through the error path.
	err = cb(withPort(addr), fakeAddr(withPort(addr)), dummyKey{})
	var ke *knownhosts.KeyError
	if errors.As(err, &ke) && len(ke.Want) > 0 {
		return ke.Want[0].Key, nil
	}
	return nil, nil
}

// LookupHost returns every key stored for host on ANY port. A server that moved
// to another port keeps its host key, so a matching key means the same machine.
func (s *HostKeyStore) LookupHost(host string) []ssh.PublicKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path)
	if err != nil {
		return nil
	}
	host = strings.ToLower(strings.TrimSpace(host))
	var out []ssh.PublicKey
	rest := b
	for len(rest) > 0 {
		_, hosts, key, _, next, err := ssh.ParseKnownHosts(rest)
		if err != nil {
			break
		}
		rest = next
		for _, h := range hosts {
			h = strings.ToLower(h)
			if i := strings.LastIndex(h, "]:"); strings.HasPrefix(h, "[") && i > 0 {
				h = h[1:i]
			}
			if h == host {
				out = append(out, key)
				break
			}
		}
	}
	return out
}

// Add appends a host key line for addr ("host:port").
func (s *HostKeyStore) Add(addr string, key ssh.PublicKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	line := knownhosts.Line([]string{knownhosts.Normalize(withPort(addr))}, key)
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line + "\n")
	return err
}

// Replace removes any existing entries for addr and stores the new key.
func (s *HostKeyStore) Replace(addr string, key ssh.PublicKey) error {
	want := knownhosts.Normalize(withPort(addr))
	s.mu.Lock()
	b, err := os.ReadFile(s.path)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	var keep []string
	for _, ln := range strings.Split(string(b), "\n") {
		if ln == "" {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) >= 1 {
			hosts := strings.Split(fields[0], ",")
			skip := false
			for _, h := range hosts {
				if h == want {
					skip = true
				}
			}
			if skip {
				continue
			}
		}
		keep = append(keep, ln)
	}
	out := strings.Join(keep, "\n")
	if out != "" {
		out += "\n"
	}
	if err := os.WriteFile(s.path, []byte(out), 0o600); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	return s.Add(addr, key)
}

// Forget drops every stored key for host on any port, e.g. after the server
// was reinstalled and legitimately has a new key. It returns how many lines
// were removed.
func (s *HostKeyStore) Forget(host string) (int, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path)
	if err != nil {
		return 0, err
	}
	var keep []string
	removed := 0
	for _, ln := range strings.Split(string(b), "\n") {
		if ln == "" {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) >= 1 && hostsMatch(fields[0], host) {
			removed++
			continue
		}
		keep = append(keep, ln)
	}
	if removed == 0 {
		return 0, nil
	}
	out := strings.Join(keep, "\n")
	if out != "" {
		out += "\n"
	}
	return removed, os.WriteFile(s.path, []byte(out), 0o600)
}

// hostsMatch reports whether a known_hosts host field ("a,b,[c]:2222") names host.
func hostsMatch(field, host string) bool {
	for _, h := range strings.Split(strings.ToLower(field), ",") {
		if i := strings.LastIndex(h, "]:"); strings.HasPrefix(h, "[") && i > 0 {
			h = h[1:i]
		}
		if h == host {
			return true
		}
	}
	return false
}

// withPort appends :22 when addr has no port.
func withPort(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return net.JoinHostPort(addr, "22")
	}
	return addr
}

// fakeAddr satisfies net.Addr for knownhosts lookups.
type fakeAddr string

func (a fakeAddr) Network() string { return "tcp" }
func (a fakeAddr) String() string  { return string(a) }

// dummyKey makes knownhosts report what it has stored for a host.
type dummyKey struct{}

func (dummyKey) Type() string                        { return "bastion-probe" }
func (dummyKey) Marshal() []byte                     { return []byte("probe") }
func (dummyKey) Verify([]byte, *ssh.Signature) error { return errors.New("probe") }

// HostKeyChangedError signals a possible MITM.
type HostKeyChangedError struct {
	Host    string
	Pinned  string // fingerprint we expected
	Offered string // fingerprint the server presented
}

func (e *HostKeyChangedError) Error() string {
	return fmt.Sprintf("host key for %s CHANGED: pinned %s, server offers %s — possible MITM, connection blocked", e.Host, e.Pinned, e.Offered)
}
