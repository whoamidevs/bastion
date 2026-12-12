// Package inventory stores server profiles and connection routes.
//
// Secrets never live here: passwords are asked at connect time or fetched from
// the OS keychain by reference. Only metadata and key *paths* are persisted.
package inventory

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// HopKind enumerates transport links in a route chain.
type HopKind string

const (
	HopDirect HopKind = "direct"
	HopSocks5 HopKind = "socks5"
	HopHTTP   HopKind = "http" // HTTP CONNECT proxy
	HopTor    HopKind = "tor"
	HopJump   HopKind = "jump" // SSH jump host
)

// Hop is a single link in a route.
type Hop struct {
	Kind HopKind `yaml:"kind"`
	// Addr is host:port of the proxy / Tor SOCKS / jump host. Empty for direct
	// and for tor (then settings.TorSocks is used).
	Addr string `yaml:"addr,omitempty"`
	// User is proxy username or jump-host login.
	User string `yaml:"user,omitempty"`
	// PasswordEnv names an environment variable holding a proxy password (never stored in plain text).
	PasswordEnv string `yaml:"password_env,omitempty"`
	// KeyFile is the private key used for a jump host.
	KeyFile string `yaml:"key_file,omitempty"`
	// Isolate enables per-server Tor stream isolation via random SOCKS credentials.
	Isolate bool `yaml:"isolate,omitempty"`
}

// Route is an ordered chain of hops ending at the target server.
type Route struct {
	Name string `yaml:"name"`
	Hops []Hop  `yaml:"hops"`
	// Missing marks a route a server refers to but that no longer exists.
	// Such a route must never be used: with no hops it would mean "direct".
	Missing bool `yaml:"-" json:"missing,omitempty"`
}

// MissingRoute stands in for a deleted or renamed route.
func MissingRoute(name string) Route { return Route{Name: name, Missing: true} }

// TorFirst reports whether the first real hop is Tor, i.e. nothing outside
// Tor ever sees the user's address.
func (r Route) TorFirst() bool {
	for _, h := range r.Hops {
		switch h.Kind {
		case HopDirect:
			continue
		case HopTor:
			return true
		default:
			return false
		}
	}
	return false
}

// TorLast reports whether the hop right before the server is Tor, i.e. the
// server sees a Tor exit address.
func (r Route) TorLast() bool {
	for i := len(r.Hops) - 1; i >= 0; i-- {
		switch r.Hops[i].Kind {
		case HopDirect:
			continue
		case HopTor:
			return true
		default:
			return false
		}
	}
	return false
}

// TorPrefix returns the hops up to (not including) the first jump host when
// the route starts with Tor: what an HTTP request can go through. nil otherwise.
func (r Route) TorPrefix() []Hop {
	if !r.TorFirst() {
		return nil
	}
	var out []Hop
	for _, h := range r.Hops {
		if h.Kind == HopJump {
			break
		}
		out = append(out, h)
	}
	return out
}

// Direct is the implicit route with no proxies.
var Direct = Route{Name: "direct", Hops: []Hop{{Kind: HopDirect}}}

// ViaTor describes the implicit route through the local Tor SOCKS port.
var ViaTor = Route{Name: "tor", Hops: []Hop{{Kind: HopTor, Isolate: true}}}

// Kind summarises a route for UI badges: "direct", "tor", "proxy", "jump", "chain".
func (r Route) Kind() string {
	if len(r.Hops) == 0 {
		return "direct"
	}
	if len(r.Hops) == 1 {
		switch r.Hops[0].Kind {
		case HopDirect:
			return "direct"
		case HopTor:
			return "tor"
		case HopJump:
			return "jump"
		default:
			return "proxy"
		}
	}
	return "chain"
}

// UsesTor reports whether any hop goes through Tor (affects fail2ban guard rails).
func (r Route) UsesTor() bool {
	for _, h := range r.Hops {
		if h.Kind == HopTor {
			return true
		}
	}
	return false
}

// Anonymised reports whether the server sees something other than our real IP.
func (r Route) Anonymised() bool {
	for _, h := range r.Hops {
		if h.Kind != HopDirect {
			return true
		}
	}
	return false
}

// String renders the chain like "socks5 → tor → jump → target".
func (r Route) String() string {
	if len(r.Hops) == 0 {
		return "direct"
	}
	parts := make([]string, 0, len(r.Hops))
	for _, h := range r.Hops {
		s := string(h.Kind)
		if h.Addr != "" && h.Kind != HopDirect {
			s += "(" + h.Addr + ")"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " → ")
}

// Environment caches facts discovered on first connect (FR-5.1).
type Environment struct {
	Distro     string    `yaml:"distro"`      // debian, ubuntu, rocky, alpine...
	Version    string    `yaml:"version"`     // 24.04
	PrettyName string    `yaml:"pretty_name"` // Ubuntu 24.04.1 LTS
	Kernel     string    `yaml:"kernel"`
	Arch       string    `yaml:"arch"`
	PkgManager string    `yaml:"pkg"`      // apt, dnf, apk
	Init       string    `yaml:"init"`     // systemd, openrc
	Firewall   string    `yaml:"firewall"` // ufw, firewalld, nftables, iptables, none
	Fail2ban   bool      `yaml:"fail2ban"`
	Docker     bool      `yaml:"docker"`
	Coolify    bool      `yaml:"coolify,omitempty"` // the Coolify panel is installed here
	Sudo       bool      `yaml:"sudo"`
	IsRoot     bool      `yaml:"is_root"`
	SSHPort    int       `yaml:"ssh_port"`
	HasAt      bool      `yaml:"has_at"`
	CheckedAt  time.Time `yaml:"checked_at"`
}

// Server is a connection profile.
type Server struct {
	ID    string   `yaml:"id"`
	Name  string   `yaml:"name"`
	Host  string   `yaml:"host"`
	Port  int      `yaml:"port"`
	User  string   `yaml:"user"`
	Route string   `yaml:"route,omitempty"` // route name; empty = direct
	Group string   `yaml:"group,omitempty"`
	Tags  []string `yaml:"tags,omitempty"`
	Notes string   `yaml:"notes,omitempty"`
	Fav   bool     `yaml:"favorite,omitempty"`

	// Auth
	KeyFile     string `yaml:"key_file,omitempty"`
	UseAgent    bool   `yaml:"use_agent,omitempty"`
	AskPassword bool   `yaml:"ask_password,omitempty"` // allow password/keyboard-interactive prompts

	// HostKey is the pinned SHA256 fingerprint ("SHA256:...") after TOFU.
	HostKey string `yaml:"host_key,omitempty"`

	// SavedSecrets lists the prompts ("Пароль root@host") whose answers are kept
	// in the OS keychain; the secrets themselves never touch this file.
	SavedSecrets []string `yaml:"saved_secrets,omitempty"`

	Env       *Environment `yaml:"env,omitempty"`
	CreatedAt time.Time    `yaml:"created_at"`
	LastSeen  time.Time    `yaml:"last_seen,omitempty"`
	LastScore int          `yaml:"last_score,omitempty"`
}

// Address returns host:port.
func (s Server) Address() string {
	p := s.Port
	if p == 0 {
		p = 22
	}
	return fmt.Sprintf("%s:%d", s.Host, p)
}

// IsOnion reports whether the target is a Tor hidden service.
func (s Server) IsOnion() bool { return strings.HasSuffix(strings.ToLower(s.Host), ".onion") }

// Inventory is the on-disk document.
type Inventory struct {
	Version int      `yaml:"version"`
	Servers []Server `yaml:"servers"`
	Routes  []Route  `yaml:"routes"`
}

// Store is a file-backed inventory with in-memory cache.
type Store struct {
	path string
	mu   sync.Mutex
	inv  Inventory
}

// ErrNotFound is returned for unknown IDs/names.
var ErrNotFound = errors.New("not found")

// Open loads (or creates) the inventory file.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(b, &s.inv); err != nil {
			return nil, fmt.Errorf("inventory: %w", err)
		}
	case os.IsNotExist(err):
		s.inv = Inventory{Version: 1}
	default:
		return nil, err
	}
	if s.inv.Version == 0 {
		s.inv.Version = 1
	}
	return s, nil
}

func (s *Store) save() error {
	b, err := yaml.Marshal(&s.inv)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// NewID returns a short random identifier.
func NewID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Servers returns a sorted copy (favourites first, then by name).
func (s *Store) Servers() []Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Server, len(s.inv.Servers))
	copy(out, s.inv.Servers)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Fav != out[j].Fav {
			return out[i].Fav
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// Server finds by ID or exact name.
func (s *Store) Server(idOrName string) (Server, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.inv.Servers {
		if sv.ID == idOrName || sv.Name == idOrName {
			return sv, nil
		}
	}
	return Server{}, fmt.Errorf("server %q: %w", idOrName, ErrNotFound)
}

// Upsert inserts or replaces a server by ID (assigning an ID when empty).
func (s *Store) Upsert(sv Server) (Server, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sv.ID == "" {
		sv.ID = NewID()
	}
	if sv.Port == 0 {
		sv.Port = 22
	}
	if sv.CreatedAt.IsZero() {
		sv.CreatedAt = time.Now()
	}
	for i := range s.inv.Servers {
		if s.inv.Servers[i].ID == sv.ID {
			s.inv.Servers[i] = sv
			return sv, s.save()
		}
	}
	s.inv.Servers = append(s.inv.Servers, sv)
	return sv, s.save()
}

// Delete removes a server.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.inv.Servers {
		if s.inv.Servers[i].ID == id {
			s.inv.Servers = append(s.inv.Servers[:i], s.inv.Servers[i+1:]...)
			return s.save()
		}
	}
	return ErrNotFound
}

// Routes returns all named routes plus the implicit direct and tor routes.
func (s *Store) Routes() []Route {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Route{Direct, ViaTor}
	out = append(out, s.inv.Routes...)
	return out
}

// Route resolves a route by name; "" and "direct" give Direct, "tor" gives ViaTor.
func (s *Store) Route(name string) (Route, error) {
	switch name {
	case "", "direct":
		return Direct, nil
	case "tor":
		return ViaTor, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.inv.Routes {
		if r.Name == name {
			return r, nil
		}
	}
	return Route{}, fmt.Errorf("route %q: %w", name, ErrNotFound)
}

// UpsertRoute inserts or replaces a named route.
func (s *Store) UpsertRoute(r Route) error {
	if r.Name == "" || r.Name == "direct" || r.Name == "tor" {
		return errors.New("route name must be set and not reserved")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.inv.Routes {
		if s.inv.Routes[i].Name == r.Name {
			s.inv.Routes[i] = r
			return s.save()
		}
	}
	s.inv.Routes = append(s.inv.Routes, r)
	return s.save()
}

// DeleteRoute removes a named route.
func (s *Store) DeleteRoute(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.inv.Routes {
		if s.inv.Routes[i].Name == name {
			s.inv.Routes = append(s.inv.Routes[:i], s.inv.Routes[i+1:]...)
			return s.save()
		}
	}
	return ErrNotFound
}

// ParseRouteSpec builds a Route from a compact CLI spec like
// "socks5://user@127.0.0.1:1080,tor,jump://admin@bastion.example:22".
func ParseRouteSpec(name, spec string) (Route, error) {
	r := Route{Name: name}
	for _, raw := range strings.Split(spec, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		h, err := ParseHop(raw)
		if err != nil {
			return Route{}, err
		}
		r.Hops = append(r.Hops, h)
	}
	if len(r.Hops) == 0 {
		return Route{}, errors.New("empty route spec")
	}
	return r, nil
}

// ParseHop parses one hop: direct | tor | tor://host:port | socks5://[user@]host:port | http://[user@]host:port | jump://user@host[:port]
func ParseHop(raw string) (Hop, error) {
	switch raw {
	case "direct":
		return Hop{Kind: HopDirect}, nil
	case "tor":
		return Hop{Kind: HopTor, Isolate: true}, nil
	}
	i := strings.Index(raw, "://")
	if i < 0 {
		return Hop{}, fmt.Errorf("hop %q: expected kind://addr", raw)
	}
	kind, rest := HopKind(raw[:i]), raw[i+3:]
	h := Hop{Kind: kind}
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		h.User, rest = rest[:at], rest[at+1:]
	}
	h.Addr = rest
	switch kind {
	case HopSocks5, HopHTTP:
	case HopTor:
		h.Isolate = true
	case HopJump:
		if h.User == "" {
			return Hop{}, fmt.Errorf("hop %q: jump host needs user@host", raw)
		}
		if !strings.Contains(h.Addr, ":") {
			h.Addr += ":22"
		}
	default:
		return Hop{}, fmt.Errorf("hop %q: unknown kind %q", raw, kind)
	}
	if h.Addr == "" {
		return Hop{}, fmt.Errorf("hop %q: address required", raw)
	}
	return h, nil
}
