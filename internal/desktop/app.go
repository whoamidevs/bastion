// Package desktop exposes Bastion to the Wails frontend: bound methods for the
// UI to call and events for live data (stats, prompts, playbook progress,
// terminal output). All logic lives in the other internal packages; this layer
// only adapts it to request/response + events.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"github.com/pkg/sftp"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"bastion/internal/config"
	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/playbook"
	"bastion/internal/report"
	"bastion/internal/security"
	"bastion/internal/sshx"
	"bastion/internal/stats"
	"bastion/internal/transport"
	"bastion/internal/update"
	"bastion/internal/vault"
	"bastion/playbooks"
)

// App is the Wails-bound facade.
type App struct {
	ctx     context.Context
	version string

	paths    config.Paths
	settings config.Settings
	store    *inventory.Store
	hostKeys *sshx.HostKeyStore
	journal  *journal.Journal
	catalog  *playbook.Catalog
	tor      *transport.OwnTor // shipped with Bastion; nil in a build from source

	mu       sync.Mutex
	sessions map[string]*session
	prompts  map[string]chan promptAnswer
	runs     map[string]*runState
	applying map[string]string // serverID → title of the playbook being applied right now
	shells   map[string]*shell
	xfers    map[string]map[uint64]context.CancelFunc // running Files uploads/downloads by server
	xferSeq  uint64
	seq      int
	ipc      ipCache
	own      ownConns   // connections Bastion opened, as the servers saw them
	keyScans keyScans   // which keys each server accepted at the last look
	compMu   sync.Mutex // serialises "signs of a break-in" baseline files
	geo      geoCache   // country lookups for login addresses
	exits    exitList   // Tor exit addresses, for the "server sees Tor" check
	baseMu   sync.Mutex // serialises baseline (config watch) files

	release      *update.Release    // newer version found by CheckUpdate
	updateCancel context.CancelFunc // stops its download; nil when none runs
}

type session struct {
	server     inventory.Server
	route      inventory.Route
	state      string // idle | connecting | online | offline | error
	err        string
	client     *sshx.Client
	collector  *stats.Collector
	snap       *stats.Snapshot
	env        *inventory.Environment
	findings   []security.Finding
	score      *security.Score
	assessed   time.Time
	cancel     context.CancelFunc
	ctx        context.Context
	connected  time.Time
	routeInfo  *RouteInfo
	sftp       *sftp.Client
	home       string   // remote $HOME, cached for the Files tab
	keyChanged bool     // last connect failed because the host key differs from the pinned one
	drift      []string // watched files changed outside Bastion (last check), not yet accepted
	rebooting  bool     // RebootServer is waiting for the server to come back
}

type runState struct {
	serverID string
	engine   *playbook.Engine
	run      *playbook.Run
	playbook *playbook.Playbook
}

// New constructs the app; Startup wires the Wails context.
func New(version string) (*App, error) {
	p, err := config.Resolve()
	if err != nil {
		return nil, err
	}
	s, err := config.Load(p)
	if err != nil {
		return nil, err
	}
	st, err := inventory.Open(p.Inventory)
	if err != nil {
		return nil, err
	}
	hk, err := sshx.NewHostKeyStore(p.KnownHosts)
	if err != nil {
		return nil, err
	}
	cat, err := playbook.NewCatalog(playbooks.FS, p.Playbooks)
	if err != nil {
		return nil, err
	}
	return &App{version: version, paths: p, settings: s, store: st, hostKeys: hk, journal: journal.Open(p.Journal), catalog: cat, tor: transport.FindOwnTor(torDataDir(p.Dir)),
		sessions: map[string]*session{}, prompts: map[string]chan promptAnswer{}, runs: map[string]*runState{}, shells: map[string]*shell{}}, nil
}

// Startup is called by Wails once the runtime is ready.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	if goruntime.GOOS == "windows" {
		go os.RemoveAll(a.updateDir()) // the installer of the last update
	}
}

// Shutdown closes every connection.
func (a *App) Shutdown(ctx context.Context) {
	if a.tor != nil {
		defer a.tor.Stop() // after the sessions that go through it
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.sessions {
		if s.cancel != nil {
			s.cancel()
		}
		if s.client != nil {
			s.client.Close()
		}
	}
	for _, sh := range a.shells {
		sh.close()
	}
}

func (a *App) emit(name string, data any) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, name, data)
	}
}

func (a *App) nextID(prefix string) string {
	a.seq++
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano()%1_000_000, a.seq)
}

// ---------------------------------------------------------------------------
// Inventory

// ServerView is a server profile plus live state for the UI.
type ServerView struct {
	inventory.Server
	RouteKind   string          `json:"route_kind"`
	RouteString string          `json:"route_string"`
	UsesTor     bool            `json:"uses_tor"`
	State       string          `json:"state"`
	Error       string          `json:"error,omitempty"`
	Snapshot    *stats.Snapshot `json:"snapshot,omitempty"`
	Score       *security.Score `json:"score,omitempty"`
	AuthMethod  string          `json:"auth_method,omitempty"`
	Fingerprint string          `json:"fingerprint,omitempty"`
	ConnectedAt *time.Time      `json:"connected_at,omitempty"`
	RouteInfo   *RouteInfo      `json:"route_info,omitempty"`
	KeyChanged  bool            `json:"key_changed,omitempty"` // the error is a changed host key; ForgetHostKey applies
}

// AppInfo is static data for the shell of the UI.
type AppInfo struct {
	Version   string            `json:"version"`
	ConfigDir string            `json:"config_dir"`
	Settings  config.Settings   `json:"settings"`
	Routes    []inventory.Route `json:"routes"`
	OwnTor    bool              `json:"own_tor"`    // Tor is shipped with this build
	CanUpdate bool              `json:"can_update"` // Bastion updates itself on this system
}

// Info returns version, paths and settings.
func (a *App) Info() AppInfo {
	return AppInfo{Version: a.version, ConfigDir: a.paths.Dir, Settings: a.settings, Routes: a.store.Routes(), OwnTor: a.tor != nil, CanUpdate: update.Supported()}
}

// SaveSettings persists settings.
func (a *App) SaveSettings(s config.Settings) error {
	d := config.Default()
	if s.PollInterval <= 0 {
		s.PollInterval = d.PollInterval
	}
	if s.WatchdogTimeout <= 0 {
		s.WatchdogTimeout = d.WatchdogTimeout
	}
	if s.ConnectTimeout <= 0 {
		s.ConnectTimeout = d.ConnectTimeout
	}
	if s.TorSocks == "" {
		s.TorSocks = d.TorSocks
	}
	if s.TorBridges == transport.BridgesCustom {
		if _, err := transport.ParseBridges(s.TorBridgeLines); err != nil {
			return &sshx.UserError{Msg: "Мосты не сохранены: " + err.Error() + ".", Hint: "Вставьте строки целиком, по одной на строке, как их выдал бот или сайт."}
		}
	}
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	return config.Save(a.paths, s)
}

// CacheReport says what ClearCache dropped.
type CacheReport struct {
	Servers int `json:"servers"` // profiles that had cached facts
}

// ClearCache forgets what Bastion remembered about servers between connects:
// the environment profile (distro, firewall, what is installed), the last
// security assessment, the remote home for the Files tab and the user's public
// address. Profiles, routes, pinned host keys and the journal stay. Servers
// that are online are probed again right away.
func (a *App) ClearCache() (CacheReport, error) {
	var rep CacheReport
	var firstErr error
	var online []string
	a.mu.Lock()
	for _, sv := range a.store.Servers() {
		if sv.Env != nil || sv.LastScore != 0 {
			rep.Servers++
		}
		sv.Env, sv.LastScore = nil, 0
		if _, err := a.store.Upsert(sv); err != nil && firstErr == nil {
			firstErr = err
		}
		if s, ok := a.sessions[sv.ID]; ok {
			s.server.Env, s.server.LastScore = nil, 0
			s.env, s.findings, s.score, s.assessed, s.home = nil, nil, nil, time.Time{}, ""
			if s.client != nil {
				online = append(online, sv.ID)
			}
		}
	}
	a.mu.Unlock()
	a.ipc.mu.Lock()
	a.ipc.ip, a.ipc.err, a.ipc.at = "", "", time.Time{}
	a.ipc.mu.Unlock()
	a.emitServers()
	for _, id := range online {
		go a.refreshEnvForce(id)
	}
	return rep, firstErr
}

func (a *App) sess(id string) *session {
	s, ok := a.sessions[id]
	if !ok {
		sv, err := a.store.Server(id)
		if err != nil {
			return nil
		}
		rt, err := a.store.Route(sv.Route)
		if err != nil {
			rt = inventory.MissingRoute(sv.Route) // never "direct" by accident
		}
		s = &session{server: sv, route: rt, state: "idle", collector: stats.New(240), env: sv.Env}
		a.sessions[id] = s
	}
	return s
}

func (a *App) view(s *session) ServerView {
	v := ServerView{Server: s.server, RouteKind: s.route.Kind(), RouteString: s.route.String(), UsesTor: s.route.UsesTor(), State: s.state, Error: s.err, Snapshot: s.snap, Score: s.score, KeyChanged: s.keyChanged}
	if s.client != nil {
		v.AuthMethod, v.Fingerprint = s.client.AuthMethod, s.client.Fingerprint
		t := s.connected
		v.ConnectedAt = &t
		v.RouteInfo = s.routeInfo
	}
	if v.Env == nil {
		v.Env = s.env
	}
	return v
}

// Servers lists all servers with live state.
func (a *App) Servers() []ServerView {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []ServerView
	for _, sv := range a.store.Servers() {
		out = append(out, a.view(a.sess(sv.ID)))
	}
	return out
}

// Server returns one server view.
func (a *App) Server(id string) (ServerView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sess(id)
	if s == nil {
		return ServerView{}, inventory.ErrNotFound
	}
	return a.view(s), nil
}

// SaveServer creates or updates a profile.
func (a *App) SaveServer(sv inventory.Server) (inventory.Server, error) {
	sv.Name = strings.TrimSpace(sv.Name)
	sv.Host = strings.TrimSpace(sv.Host)
	sv.User = strings.TrimSpace(sv.User)
	if sv.Host == "" || sv.User == "" {
		return sv, errors.New("хост и пользователь обязательны")
	}
	if sv.Name == "" {
		sv.Name = sv.Host
	}
	if sv.Port <= 0 || sv.Port > 65535 {
		sv.Port = 22
	}
	if sv.Route == "direct" {
		sv.Route = ""
	}
	rt, err := a.store.Route(sv.Route)
	if err != nil {
		return sv, err
	}
	if sv.IsOnion() && !rt.UsesTor() {
		return sv, errors.New(".onion-адрес требует маршрут через Tor")
	}
	a.mu.Lock()
	torOnly := a.settings.TorOnly
	a.mu.Unlock()
	if err := transport.CheckRoute(rt, torOnly); err != nil {
		return sv, err
	}
	if sv.KeyFile == "" && !sv.AskPassword {
		sv.UseAgent = true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if old, ok := a.sessions[sv.ID]; ok {
		// keep runtime fields that the form does not carry
		if sv.Env == nil {
			sv.Env = old.server.Env
		}
		sv.HostKey = old.server.HostKey
		sv.SavedSecrets = old.server.SavedSecrets
		sv.LastScore = old.server.LastScore
		sv.LastSeen = old.server.LastSeen
		sv.CreatedAt = old.server.CreatedAt
	}
	saved, err := a.store.Upsert(sv)
	if err != nil {
		return sv, err
	}
	if s, ok := a.sessions[saved.ID]; ok {
		s.server = saved
		s.route = rt
	}
	_ = a.journal.Append(journal.Entry{Server: saved.Name, ServerID: saved.ID, Event: "save", Detail: saved.User + "@" + saved.Address() + " route=" + rt.Name})
	a.emitServers()
	return saved, nil
}

// DeleteServer removes a profile and drops its session.
func (a *App) DeleteServer(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s, ok := a.sessions[id]; ok {
		a.disconnectLocked(s)
		delete(a.sessions, id)
	}
	sv, err := a.store.Server(id)
	if err != nil {
		return err
	}
	if err := a.store.Delete(id); err != nil {
		return err
	}
	for _, p := range sv.SavedSecrets {
		_ = vault.Delete(secretKey(sv.ID, p))
	}
	_ = vault.Delete(secretKey(sv.ID, coolifyTokenPrompt))
	_ = vault.Delete(secretKey(sv.ID, coolifyScopePrompt))
	_ = vault.Delete(secretKey(sv.ID, cryptPrompt))
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: id, Event: "delete"})
	a.emitServers()
	return nil
}

// ToggleFavorite flips the star.
func (a *App) ToggleFavorite(id string) error {
	sv, err := a.store.Server(id)
	if err != nil {
		return err
	}
	sv.Fav = !sv.Fav
	_, err = a.store.Upsert(sv)
	a.mu.Lock()
	if s, ok := a.sessions[id]; ok {
		s.server = sv
	}
	a.mu.Unlock()
	a.emitServers()
	return err
}

// Routes lists routes including implicit direct/tor.
func (a *App) Routes() []inventory.Route { return a.store.Routes() }

// SaveRoute parses a compact spec and stores a named route.
func (a *App) SaveRoute(name, spec, passwordEnv, jumpKey string) (inventory.Route, error) {
	rt, err := inventory.ParseRouteSpec(strings.TrimSpace(name), spec)
	if err != nil {
		return rt, err
	}
	for i := range rt.Hops {
		if (rt.Hops[i].Kind == inventory.HopSocks5 || rt.Hops[i].Kind == inventory.HopHTTP) && passwordEnv != "" {
			rt.Hops[i].PasswordEnv = passwordEnv
		}
		if rt.Hops[i].Kind == inventory.HopJump && jumpKey != "" {
			rt.Hops[i].KeyFile = jumpKey
		}
	}
	if err := a.store.UpsertRoute(rt); err != nil {
		return rt, err
	}
	a.refreshSessionRoutes(rt.Name)
	return rt, nil
}

// DeleteRoute removes a named route. A route still used by a server is kept:
// without it the server would have nothing to connect through.
func (a *App) DeleteRoute(name string) error {
	var users []string
	for _, sv := range a.store.Servers() {
		if sv.Route == name {
			users = append(users, sv.Name)
		}
	}
	if len(users) > 0 {
		return fmt.Errorf("маршрут «%s» используют серверы: %s — сначала переключите их на другой маршрут", name, strings.Join(users, ", "))
	}
	if err := a.store.DeleteRoute(name); err != nil {
		return err
	}
	a.refreshSessionRoutes(name)
	return nil
}

// refreshSessionRoutes reloads the cached route of every session that uses
// it, so the next connect goes the way the route now says.
func (a *App) refreshSessionRoutes(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.sessions {
		if s.server.Route != name {
			continue
		}
		if rt, err := a.store.Route(name); err == nil {
			s.route = rt
		} else {
			s.route = inventory.MissingRoute(name)
		}
	}
}

// ImportSSHConfig imports ~/.ssh/config (or path) and returns how many were added.
func (a *App) ImportSSHConfig(path string) (int, error) {
	if path == "" {
		h, _ := os.UserHomeDir()
		path = filepath.Join(h, ".ssh", "config")
	}
	hosts, err := inventory.ParseSSHConfig(path)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, h := range hosts {
		sv := h.Server
		if _, err := a.store.Server(sv.Name); err == nil {
			continue
		}
		if h.ProxyJump != "" {
			rt := inventory.Route{Name: "jump-" + sv.Name}
			for _, j := range strings.Split(h.ProxyJump, ",") {
				if hop, err := inventory.ParseHop("jump://" + strings.TrimSpace(j)); err == nil {
					rt.Hops = append(rt.Hops, hop)
				}
			}
			if len(rt.Hops) > 0 {
				_ = a.store.UpsertRoute(rt)
				sv.Route = rt.Name
			}
		}
		if _, err := a.store.Upsert(sv); err != nil {
			return n, err
		}
		n++
	}
	a.emitServers()
	return n, nil
}

func (a *App) emitServers() { a.emit("servers:changed", nil) }

// ---------------------------------------------------------------------------
// Connection lifecycle

func (a *App) sshConfig(sv inventory.Server, rt inventory.Route, keyOnly bool) sshx.Config {
	return sshx.Config{Route: rt, TorSocks: a.settings.TorSocks, TorOnly: a.settings.TorOnly, Timeout: a.settings.ConnectTimeout, KnownHosts: a.hostKeys,
		Prompter: &prompter{app: a, serverID: sv.ID}, KeyOnly: keyOnly,
		OnStage: a.stageEmitter(sv.ID),
		OnHostKeyPinned: func(fp string) {
			sv.HostKey = fp
			// Persist only for servers that exist in the inventory: a wizard probe
			// (ID "probe") must not be saved as a half-filled server.
			if a.hasServer(sv.ID) {
				// Update only the fingerprint of the STORED profile: sv may be a
				// temporary copy (e.g. a confirmation session on a new port).
				if st, err := a.store.Server(sv.ID); err == nil {
					st.HostKey = fp
					_, _ = a.store.Upsert(st)
				}
			}
			a.mu.Lock()
			if s, ok := a.sessions[sv.ID]; ok {
				s.server.HostKey = fp
			}
			a.mu.Unlock()
			_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "hostkey", Detail: fp, Route: rt.String()})
			a.emitServers()
		}}
}

// Connect opens the session in the background; progress arrives via "server:state".
func (a *App) Connect(id string) error {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil {
		a.mu.Unlock()
		return inventory.ErrNotFound
	}
	if s.state == "connecting" {
		a.mu.Unlock()
		return nil
	}
	if s.client != nil {
		a.disconnectLocked(s)
	}
	s.state, s.err, s.keyChanged, s.rebooting = "connecting", "", false, false
	sv, rt := s.server, s.route
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.ctx, s.routeInfo = cancel, ctx, nil
	torSocks := a.settings.TorSocks
	a.mu.Unlock()
	a.emitState(s)
	go func() {
		if rt.UsesTor() {
			var err error
			if needsLocalTor(rt) {
				_, err = a.ensureTor(ctx, func(st transport.TorStatus) {
					a.emit("server:stage", StageEvent{ID: sv.ID, Stage: "tor", Detail: fmt.Sprintf("%d%% — %s", st.Percent, torWay(st.Via)), At: time.Now().UnixMilli()})
				})
			}
			torSocks = transport.ResolveTorSocks(torSocks)
			// Fail fast with a clear message when the local Tor is not running.
			if err == nil {
				err = checkTorSocks(torSocks)
			}
			if err != nil {
				a.mu.Lock()
				if s.ctx != ctx { // cancelled or replaced by a newer attempt
					a.mu.Unlock()
					return
				}
				s.state, s.err = "error", err.Error()
				a.mu.Unlock()
				a.emitState(s)
				return
			}
			a.emit("server:stage", StageEvent{ID: sv.ID, Stage: "tor", Detail: torSocks, At: time.Now().UnixMilli()})
		}
		c, err := sshx.Connect(ctx, sv, a.sshConfig(sv, rt, false))
		a.mu.Lock()
		if s.ctx != ctx || ctx.Err() != nil {
			// The user disconnected (or connected again) while this attempt
			// was still running: its result belongs to nobody.
			a.mu.Unlock()
			if c != nil {
				c.Close()
			}
			return
		}
		if err != nil {
			var hk *sshx.HostKeyChangedError
			s.state, s.err, s.keyChanged = "error", err.Error(), errors.As(err, &hk)
			a.mu.Unlock()
			a.emitState(s)
			return
		}
		s.client, s.state, s.err, s.connected = c, "online", "", time.Now()
		s.collector.Reset()
		a.mu.Unlock()
		c.OnDead = func(err error) { a.onDead(id, c, err) }
		_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "connect", Detail: "auth=" + c.AuthMethod, Route: rt.String()})
		a.emitState(s)
		go a.collectRoute(ctx, s, c)
		go a.pollLoop(ctx, s, c)
		go a.refreshEnv(ctx, s, c)
		go a.checkDriftQuietly(id)
		go a.checkVaultQuietly(id)
	}()
	return nil
}

// ForgetHostKey drops the stored key of a server (every port) and the pinned
// fingerprint on its profile, so the next connect asks to trust the new key as
// on first contact. For a server that was reinstalled on purpose.
func (a *App) ForgetHostKey(id string) error {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil {
		a.mu.Unlock()
		return inventory.ErrNotFound
	}
	if s.client != nil {
		a.disconnectLocked(s)
	}
	sv := s.server
	a.mu.Unlock()
	n, err := a.hostKeys.Forget(sv.Host)
	if err != nil {
		return &sshx.UserError{Msg: "Не удалось убрать старый ключ из " + a.paths.KnownHosts + ".", Raw: err.Error(), Err: err}
	}
	a.mu.Lock()
	old := sv.HostKey
	s.server.HostKey = ""
	if st, err := a.store.Server(id); err == nil {
		st.HostKey = ""
		_, _ = a.store.Upsert(st)
	}
	if s.keyChanged {
		s.state, s.err, s.keyChanged = "idle", "", false
	}
	a.mu.Unlock()
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "hostkey-forget", Detail: fmt.Sprintf("старый ключ забыт (%s, записей: %d)", old, n)})
	a.emitState(s)
	a.emitServers()
	return nil
}

func checkTorSocks(addr string) error {
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return &sshx.UserError{Msg: "Tor не запущен на " + addr + ".", Hint: transport.TorStartHint(), Raw: err.Error()}
	}
	c.Close()
	return nil
}

// onDead reacts to a connection that died underneath us (laptop sleep, network
// change, Tor circuit dropped): the card goes to "связь потеряна" at once and a
// reconnect is attempted a few times. If the server asks for a code or a
// password, the usual prompt appears.
func (a *App) onDead(id string, c *sshx.Client, cause error) {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil || s.client != c {
		a.mu.Unlock()
		return
	}
	a.disconnectLocked(s)
	s.state = "offline"
	s.err = "Связь с сервером потеряна (сон компьютера, смена сети или оборванная цепочка Tor). Подключаюсь заново…"
	a.mu.Unlock()
	a.emitState(s)
	_ = a.journal.Append(journal.Entry{Server: s.server.Name, ServerID: id, Event: "connect", Detail: "связь потеряна: " + cause.Error()})
	// A server that asks for a code or a password gets ONE attempt: every attempt
	// opens a prompt, and an unanswered prompt dies at the server's LoginGraceTime.
	delays := []time.Duration{3 * time.Second, 8 * time.Second, 20 * time.Second}
	interactive := c.AuthMethod == "keyboard-interactive" || c.AuthMethod == "password"
	if interactive {
		delays = delays[:1]
	}
	go func() {
		for i, delay := range delays {
			time.Sleep(delay)
			a.mu.Lock()
			st := s.state
			a.mu.Unlock()
			if st == "online" || st == "connecting" {
				return
			}
			if st != "offline" { // the user disconnected or deleted the server meanwhile
				return
			}
			_ = a.Connect(id)
			for j := 0; j < 600; j++ { // wait for this attempt to settle (Tor may have to start over: up to 5 min)
				time.Sleep(500 * time.Millisecond)
				a.mu.Lock()
				st = s.state
				a.mu.Unlock()
				if st != "connecting" {
					break
				}
			}
			if st == "online" {
				return
			}
			a.mu.Lock()
			s.state = "offline"
			if i == len(delays)-1 {
				if interactive {
					s.err = "Связь потеряна. Нажмите «Подключить» и введите код из приложения в течение 30 секунд: сервер закрывает соединение, если ждёт дольше."
				} else {
					s.err = "Связь потеряна, переподключиться не удалось: " + s.err
				}
			}
			a.mu.Unlock()
			a.emitState(s)
		}
	}()
}

// Disconnect closes the session.
func (a *App) Disconnect(id string) {
	a.mu.Lock()
	s := a.sess(id)
	if s != nil {
		a.disconnectLocked(s)
	}
	a.mu.Unlock()
	if s != nil {
		a.emitState(s)
	}
}

func (a *App) disconnectLocked(s *session) {
	if s.cancel != nil {
		s.cancel()
	}
	if s.sftp != nil {
		s.sftp.Close()
		s.sftp = nil
	}
	if s.client != nil {
		s.client.Close()
	}
	s.client, s.state, s.routeInfo = nil, "idle", nil
}

// StateEvent is the payload of "server:state".
type StateEvent struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

func (a *App) emitState(s *session) {
	a.mu.Lock()
	ev := StateEvent{ID: s.server.ID, State: s.state, Error: s.err}
	a.mu.Unlock()
	a.emit("server:state", ev)
}

func (a *App) refreshEnv(ctx context.Context, s *session, c *sshx.Client) {
	a.mu.Lock()
	fresh := s.env != nil && time.Since(s.env.CheckedAt) < time.Hour
	// Facts saved before Bastion knew about Coolify say nothing about it: look
	// again on servers where it could be, so its tab appears on this connect.
	if fresh && s.env.Docker && !s.env.Coolify {
		fresh = false
	}
	a.mu.Unlock()
	if fresh {
		return
	}
	ectx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	env, err := stats.DetectEnv(ectx, c)
	if err != nil {
		return
	}
	env.CheckedAt = time.Now()
	a.mu.Lock()
	s.env = &env
	s.server.Env = &env
	_, _ = a.store.Upsert(s.server)
	a.mu.Unlock()
	a.emitServers()
}

// SnapshotEvent is the payload of "server:snapshot".
type SnapshotEvent struct {
	ID       string          `json:"id"`
	Snapshot *stats.Snapshot `json:"snapshot"`
	History  stats.History   `json:"history"`
	Error    string          `json:"error,omitempty"`
}

func (a *App) pollLoop(ctx context.Context, s *session, c *sshx.Client) {
	for {
		pctx, cancel := context.WithTimeout(ctx, 40*time.Second)
		snap, err := s.collector.Collect(pctx, c)
		cancel()
		if ctx.Err() != nil {
			return
		}
		ev := SnapshotEvent{ID: s.server.ID}
		a.mu.Lock()
		if err != nil {
			ev.Error = err.Error()
			if s.client == nil {
				a.mu.Unlock()
				return
			}
		} else {
			s.snap = snap
			s.server.LastSeen = time.Now()
			ev.Snapshot, ev.History = snap, s.collector.History()
		}
		interval := a.settings.PollInterval
		a.mu.Unlock()
		a.emit("server:snapshot", ev)
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// History returns the sparkline buffers.
func (a *App) History(id string) stats.History {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sess(id); s != nil {
		return s.collector.History()
	}
	return stats.History{}
}

// Diagnose runs the step-by-step route test for a (possibly unsaved) profile.
func (a *App) Diagnose(sv inventory.Server) ([]transport.Step, error) {
	rt, err := a.store.Route(sv.Route)
	if err != nil {
		return nil, err
	}
	if sv.ID == "" {
		sv.ID = "probe"
	}
	if sv.Port == 0 {
		sv.Port = 22
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if needsLocalTor(rt) {
		_, _ = a.ensureTor(ctx, nil) // a failure shows up as the Tor step
	}
	steps := sshx.Diagnose(ctx, sv, a.sshConfig(sv, rt, false))
	// errors are not JSON-serialisable; flatten
	for i := range steps {
		if steps[i].Err != nil {
			steps[i].Detail = strings.TrimSpace(steps[i].Err.Error() + "\n" + steps[i].Detail)
		}
	}
	return steps, nil
}

// DiagnoseStep mirrors transport.Step with a string error for the frontend.
type DiagnoseStep struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped"`
	Error   string `json:"error,omitempty"`
	Detail  string `json:"detail,omitempty"`
	TookMs  int64  `json:"took_ms"`
}

// DiagnoseView is Diagnose with a frontend-friendly shape.
func (a *App) DiagnoseView(sv inventory.Server) ([]DiagnoseStep, error) {
	rt, err := a.store.Route(sv.Route)
	if err != nil {
		return nil, err
	}
	if sv.ID == "" {
		sv.ID = "probe"
	}
	if sv.Port == 0 {
		sv.Port = 22
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var out []DiagnoseStep
	viaTor := rt.UsesTor()
	if needsLocalTor(rt) {
		t0 := time.Now()
		var ue *sshx.UserError
		if _, err := a.ensureTor(ctx, nil); errors.As(err, &ue) {
			return []DiagnoseStep{{Name: "Подключение к сети Tor", Error: ue.Msg + " " + ue.Hint, Detail: ue.Raw, TookMs: time.Since(t0).Milliseconds()}}, nil
		}
	}
	for _, st := range sshx.Diagnose(ctx, sv, a.sshConfig(sv, rt, false)) {
		d := DiagnoseStep{Name: st.Name, OK: st.OK, Skipped: st.Skipped, Detail: st.Detail, TookMs: st.Took.Milliseconds()}
		if st.Err != nil {
			// Human explanation first; the raw text goes to Detail for the curious.
			var ue *sshx.UserError
			if errors.As(sshx.Humanize(st.Err, viaTor), &ue) {
				d.Error = strings.TrimSpace(ue.Msg + " " + ue.Hint)
				d.Detail = ue.Raw
			} else {
				d.Error = st.Err.Error()
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Logs, journal, security, reports

// Logs fetches a journal tail, optionally filtered by unit.
func (a *App) Logs(id, unit string, lines int) (string, error) {
	c, err := a.client(id)
	if err != nil {
		return "", err
	}
	if lines <= 0 {
		lines = 300
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := fmt.Sprintf("journalctl -n %d --no-pager -o short-iso -q", lines)
	if unit != "" {
		cmd += " -u " + sshx.ShellQuote(unit)
	}
	cmd = c.Sudo(cmd) + fmt.Sprintf(" 2>/dev/null || tail -n %d /var/log/syslog 2>/dev/null || tail -n %d /var/log/messages 2>/dev/null", lines, lines)
	r, err := c.Run(ctx, cmd)
	if err != nil {
		return "", err
	}
	return r.Stdout, nil
}

// Journal returns change-log entries for a server (all when id is empty).
func (a *App) Journal(id string, n int) ([]journal.Entry, error) {
	entries, err := a.journal.Read(id, n)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Time.After(entries[j].Time) })
	return entries, nil
}

func (a *App) client(id string) (*sshx.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sess(id)
	if s == nil {
		return nil, inventory.ErrNotFound
	}
	if s.client == nil {
		return nil, errors.New("нет соединения с сервером")
	}
	return s.client, nil
}

// Assessment is the result of a security check.
type Assessment struct {
	Findings []security.Finding `json:"findings"`
	Score    security.Score     `json:"score"`
	Priority []security.Finding `json:"priority"`
	At       time.Time          `json:"at"`
	Partial  bool               `json:"partial"`
}

// Assess runs the 28 checks.
func (a *App) Assess(id string) (Assessment, error) {
	c, err := a.client(id)
	if err != nil {
		return Assessment{}, err
	}
	a.mu.Lock()
	s := a.sess(id)
	if s == nil {
		a.mu.Unlock()
		return Assessment{}, inventory.ErrNotFound
	}
	env, rt := s.env, s.route
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	findings, score, err := security.Assess(ctx, c, env, rt)
	partial := false
	if err != nil {
		if !errors.Is(err, security.ErrIncomplete) {
			return Assessment{}, err
		}
		partial = true
	}
	a.mu.Lock()
	s.findings, s.score, s.assessed = findings, &score, time.Now()
	s.server.LastScore = score.Total
	if a.sessions[id] == s { // not deleted while the checks ran
		_, _ = a.store.Upsert(s.server)
	}
	at := s.assessed
	a.mu.Unlock()
	if !partial {
		a.recordScore(id, findings, score, at)
	}
	a.emitServers()
	return Assessment{Findings: findings, Score: score, Priority: security.Prioritized(findings), At: at, Partial: partial}, nil
}

// LastAssessment returns the cached result, if any.
func (a *App) LastAssessment(id string) *Assessment {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sess(id)
	if s == nil || s.score == nil {
		return nil
	}
	return &Assessment{Findings: s.findings, Score: *s.score, Priority: security.Prioritized(s.findings), At: s.assessed}
}

// ReportResult is where a report landed.
type ReportResult struct {
	Markdown string `json:"markdown"`
	JSON     string `json:"json"`
	Preview  string `json:"preview"`
}

// SaveReport writes Markdown + JSON into the reports dir.
func (a *App) SaveReport(id string) (ReportResult, error) {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil || s.score == nil {
		a.mu.Unlock()
		return ReportResult{}, errors.New("сначала выполните проверку безопасности")
	}
	versions := map[string]string{}
	for _, p := range a.catalog.List() {
		versions[p.ID] = p.Version
	}
	r := report.Report{GeneratedAt: time.Now(), Server: s.server, Env: s.env, Route: s.route.String(), Findings: s.findings, Score: *s.score, PlaybookVersions: versions, BastionVersion: a.version}
	a.mu.Unlock()
	md, js, err := report.Save(a.paths.Reports, r)
	if err != nil {
		return ReportResult{}, err
	}
	return ReportResult{Markdown: md, JSON: js, Preview: report.Markdown(r)}, nil
}

// OpenPath opens a local file with its default app (a PDF in the viewer).
// The webview refuses file:// URLs, so the OS opener is used.
func (a *App) OpenPath(path string) {
	if path == "" {
		return
	}
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
	}
}

// hasServer reports whether a server with exactly this ID is stored.
func (a *App) hasServer(id string) bool {
	if id == "" || id == "probe" {
		return false
	}
	for _, s := range a.store.Servers() {
		if s.ID == id {
			return true
		}
	}
	return false
}
