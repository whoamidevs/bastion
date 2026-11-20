// Package tui is Bastion's terminal interface built on Bubble Tea.
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bastion/internal/config"
	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/playbook"
	"bastion/internal/security"
	"bastion/internal/sshx"
	"bastion/internal/stats"
	"bastion/internal/ui"
)

type screen int

const (
	screenList screen = iota
	screenCard
	screenWizard
)

// Deps are the long-lived services the TUI uses.
type Deps struct {
	Paths    config.Paths
	Settings config.Settings
	Store    *inventory.Store
	HostKeys *sshx.HostKeyStore
	Journal  *journal.Journal
	Catalog  *playbook.Catalog
	Version  string
}

// session is the live state for one server.
type session struct {
	server    inventory.Server
	route     inventory.Route
	state     string // idle | connecting | online | offline | error
	err       error
	client    *sshx.Client
	collector *stats.Collector
	snap      *stats.Snapshot
	env       *inventory.Environment
	findings  []security.Finding
	score     security.Score
	assessed  time.Time
	assessing bool
	polling   bool
	logs      string
	logsUnit  string
	cancel    context.CancelFunc
	lastErr   string
}

// App is the root Bubble Tea model.
type App struct {
	deps   Deps
	send   func(tea.Msg)
	width  int
	height int
	screen screen

	servers  []inventory.Server
	cursor   int
	filter   textinput.Model
	filterOn bool

	sessions map[string]*session
	dialogs  []*dialog
	status   string
	statusAt time.Time
	spin     spinner.Model

	card   cardModel
	wizard *wizardModel
	pb     *playbookView
}

// New builds the root model. Call SetSender once the program exists.
func New(d Deps) *App {
	f := textinput.New()
	f.Prompt = "/ "
	f.Placeholder = "фильтр по имени, хосту, тегу"
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(ui.Accent))
	a := &App{deps: d, sessions: map[string]*session{}, filter: f, spin: sp}
	a.servers = d.Store.Servers()
	a.card = newCardModel()
	return a
}

// SetSender wires program.Send so background goroutines can post messages.
func (a *App) SetSender(send func(tea.Msg)) { a.send = send }

func (a *App) prompter() sshx.Prompter { return &tuiPrompter{send: a.send} }

// --- messages -------------------------------------------------------------

type (
	tickMsg      struct{ t time.Time }
	statusMsg    struct{ text string }
	connectedMsg struct {
		id     string
		client *sshx.Client
		err    error
	}
	envMsg struct {
		id  string
		env inventory.Environment
		err error
	}
	snapshotMsg struct {
		id   string
		snap *stats.Snapshot
		err  error
	}
	assessMsg struct {
		id       string
		findings []security.Finding
		score    security.Score
		err      error
	}
	logsMsg struct {
		id   string
		text string
		err  error
	}
	disconnectedMsg struct {
		id  string
		err error
	}
	serversChangedMsg struct{}
	reportSavedMsg    struct {
		md, js string
		err    error
	}
	shellDoneMsg struct {
		id  string
		err error
	}
)

// --- init / update ----------------------------------------------------------

func (a *App) Init() tea.Cmd {
	return tea.Batch(a.spin.Tick, tickEvery(time.Second))
}

func tickEvery(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg{t} })
}

func (a *App) setStatus(s string) {
	a.status, a.statusAt = s, time.Now()
}

func (a *App) selected() *inventory.Server {
	vis := a.visibleServers()
	if a.cursor < 0 || a.cursor >= len(vis) {
		return nil
	}
	sv := vis[a.cursor]
	return &sv
}

func (a *App) visibleServers() []inventory.Server {
	q := strings.ToLower(strings.TrimSpace(a.filter.Value()))
	if q == "" {
		return a.servers
	}
	var out []inventory.Server
	for _, s := range a.servers {
		hay := strings.ToLower(s.Name + " " + s.Host + " " + s.User + " " + s.Group + " " + strings.Join(s.Tags, " "))
		if strings.Contains(hay, q) {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) sess(id string) *session {
	s, ok := a.sessions[id]
	if !ok {
		sv, err := a.deps.Store.Server(id)
		if err != nil {
			return nil
		}
		rt, err := a.deps.Store.Route(sv.Route)
		if err != nil {
			rt = inventory.MissingRoute(sv.Route) // never "direct" by accident
		}
		s = &session{server: sv, route: rt, state: "idle", collector: stats.New(120)}
		if sv.Env != nil {
			s.env = sv.Env
		}
		a.sessions[id] = s
	}
	return s
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
		a.card.resize(a.contentWidth(), a.contentHeight())
		if a.pb != nil {
			a.pb.resize(a.contentWidth(), a.contentHeight())
		}
		return a, nil
	case tickMsg:
		var cmds []tea.Cmd
		cmds = append(cmds, tickEvery(time.Second))
		if a.pb != nil {
			cmds = append(cmds, a.pb.tick(m.t))
		}
		return a, tea.Batch(cmds...)
	case spinner.TickMsg:
		var cmd tea.Cmd
		a.spin, cmd = a.spin.Update(m)
		return a, cmd
	case promptMsg:
		a.dialogs = append(a.dialogs, newDialogFromPrompt(m))
		return a, nil
	case infoMsg:
		a.setStatus(m.text)
		return a, nil
	case statusMsg:
		a.setStatus(m.text)
		return a, nil
	case serversChangedMsg:
		a.servers = a.deps.Store.Servers()
		if a.cursor >= len(a.servers) && a.cursor > 0 {
			a.cursor = len(a.servers) - 1
		}
		return a, nil
	case connectedMsg:
		return a, a.onConnected(m)
	case envMsg:
		s := a.sess(m.id)
		if s != nil && m.err == nil {
			env := m.env
			env.CheckedAt = time.Now()
			s.env = &env
			s.server.Env = &env
			_, _ = a.deps.Store.Upsert(s.server)
			a.servers = a.deps.Store.Servers()
		}
		return a, nil
	case pollMsg:
		if s := a.sess(m.id); s != nil && s.polling && s.client != nil {
			return a, a.collect(s)
		}
		return a, nil
	case snapshotMsg:
		s := a.sess(m.id)
		if s == nil {
			return a, nil
		}
		if m.err != nil {
			s.lastErr = m.err.Error()
			if s.client == nil || !s.polling {
				return a, nil
			}
			return a, a.pollLater(s)
		}
		s.snap = m.snap
		s.lastErr = ""
		s.server.LastSeen = time.Now()
		if s.polling {
			return a, a.pollLater(s)
		}
		return a, nil
	case assessMsg:
		s := a.sess(m.id)
		if s != nil {
			s.assessing = false
			if m.err != nil {
				a.setStatus("Проверка безопасности: " + m.err.Error())
			} else {
				s.findings, s.score, s.assessed = m.findings, m.score, time.Now()
				s.server.LastScore = m.score.Total
				_, _ = a.deps.Store.Upsert(s.server)
				a.servers = a.deps.Store.Servers()
			}
		}
		return a, nil
	case logsMsg:
		if s := a.sess(m.id); s != nil {
			if m.err != nil {
				s.logs = "Ошибка: " + m.err.Error()
			} else {
				s.logs = m.text
			}
			a.card.setLogs(s.logs)
		}
		return a, nil
	case disconnectedMsg:
		if s := a.sess(m.id); s != nil {
			s.state = "offline"
			s.client = nil
			s.polling = false
			if m.err != nil {
				s.err = m.err
			}
		}
		return a, nil
	case reportSavedMsg:
		if m.err != nil {
			a.setStatus("Отчёт не сохранён: " + m.err.Error())
		} else {
			a.setStatus("Отчёт сохранён: " + m.md)
		}
		return a, nil
	case shellDoneMsg:
		if m.err != nil && !strings.Contains(m.err.Error(), "exit status") {
			a.setStatus("Терминал: " + m.err.Error())
		} else {
			a.setStatus("Терминал закрыт")
		}
		return a, nil
	case planMsg, applyEventMsg, applyDoneMsg, confirmDoneMsg:
		if a.pb != nil {
			return a, a.pb.update(msg)
		}
		return a, nil
	case wizardResultMsg:
		return a, a.onWizardResult(m)
	case diagMsg:
		if a.wizard != nil {
			return a, a.wizard.update(msg)
		}
		return a, nil
	}

	// Dialogs capture input first.
	if n := len(a.dialogs); n > 0 {
		d := a.dialogs[n-1]
		cmd, done := d.update(msg)
		if done {
			a.dialogs = a.dialogs[:n-1]
		}
		return a, cmd
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		if key.String() == "ctrl+c" {
			return a, a.quit()
		}
	}

	switch a.screen {
	case screenWizard:
		if a.wizard != nil {
			return a, a.wizard.update(msg)
		}
	case screenCard:
		return a, a.updateCard(msg)
	default:
		return a, a.updateList(msg)
	}
	return a, nil
}

func (a *App) quit() tea.Cmd {
	for _, s := range a.sessions {
		if s.cancel != nil {
			s.cancel()
		}
		if s.client != nil {
			s.client.Close()
		}
	}
	return tea.Quit
}

// --- connection lifecycle -------------------------------------------------

func (a *App) connect(id string) tea.Cmd {
	s := a.sess(id)
	if s == nil || s.state == "connecting" {
		return nil
	}
	if s.client != nil {
		s.client.Close()
		s.client = nil
	}
	s.state, s.err = "connecting", nil
	sv, rt := s.server, s.route
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	cfg := sshx.Config{Route: rt, TorSocks: a.deps.Settings.TorSocks, TorOnly: a.deps.Settings.TorOnly, Timeout: a.deps.Settings.ConnectTimeout,
		KnownHosts: a.deps.HostKeys, Prompter: a.prompter(),
		OnHostKeyPinned: func(fp string) {
			sv.HostKey = fp
			_, _ = a.deps.Store.Upsert(sv)
			_ = a.deps.Journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "hostkey", Detail: fp, Route: rt.String()})
		}}
	return func() tea.Msg {
		c, err := sshx.Connect(ctx, sv, cfg)
		return connectedMsg{id: id, client: c, err: err}
	}
}

func (a *App) onConnected(m connectedMsg) tea.Cmd {
	s := a.sess(m.id)
	if s == nil {
		return nil
	}
	if m.err != nil {
		s.state, s.err = "error", m.err
		a.setStatus("Не удалось подключиться: " + m.err.Error())
		return nil
	}
	s.client, s.state, s.err = m.client, "online", nil
	s.collector.Reset()
	s.polling = true
	_ = a.deps.Journal.Append(journal.Entry{Server: s.server.Name, ServerID: s.server.ID, Event: "connect", Detail: "auth=" + m.client.AuthMethod, Route: s.route.String()})
	a.setStatus(fmt.Sprintf("Подключено к %s через %s (%s)", s.server.Name, s.route.String(), m.client.AuthMethod))
	cmds := []tea.Cmd{a.collect(s), a.fetchLogs(s, "")}
	if s.env == nil || time.Since(s.env.CheckedAt) > 24*time.Hour {
		cmds = append(cmds, a.detectEnv(s))
	}
	return tea.Batch(cmds...)
}

func (a *App) detectEnv(s *session) tea.Cmd {
	c, id := s.client, s.server.ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		env, err := stats.DetectEnv(ctx, c)
		return envMsg{id: id, env: env, err: err}
	}
}

func (a *App) collect(s *session) tea.Cmd {
	c, id, col := s.client, s.server.ID, s.collector
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		snap, err := col.Collect(ctx, c)
		return snapshotMsg{id: id, snap: snap, err: err}
	}
}

func (a *App) pollLater(s *session) tea.Cmd {
	id := s.server.ID
	return tea.Tick(a.deps.Settings.PollInterval, func(time.Time) tea.Msg {
		return pollMsg{id}
	})
}

type pollMsg struct{ id string }

func (a *App) assess(s *session) tea.Cmd {
	if s.client == nil || s.assessing {
		return nil
	}
	s.assessing = true
	c, id, env, rt := s.client, s.server.ID, s.env, s.route
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		f, sc, err := security.Assess(ctx, c, env, rt)
		return assessMsg{id: id, findings: f, score: sc, err: err}
	}
}

func (a *App) fetchLogs(s *session, unit string) tea.Cmd {
	if s.client == nil {
		return nil
	}
	c, id := s.client, s.server.ID
	s.logsUnit = unit
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := "journalctl -n 300 --no-pager -o short-iso -q"
		if unit != "" {
			cmd += " -u " + sshx.ShellQuote(unit)
		}
		cmd = c.Sudo(cmd) + " 2>/dev/null || tail -n 300 /var/log/syslog 2>/dev/null || tail -n 300 /var/log/messages 2>/dev/null"
		r, err := c.Run(ctx, cmd)
		if err != nil {
			return logsMsg{id: id, err: err}
		}
		return logsMsg{id: id, text: r.Stdout}
	}
}

func (a *App) disconnect(s *session) {
	if s.cancel != nil {
		s.cancel()
	}
	if s.client != nil {
		s.client.Close()
	}
	s.client, s.state, s.polling = nil, "idle", false
}

// --- layout -----------------------------------------------------------------

func (a *App) narrow() bool { return a.width < 100 }

func (a *App) contentWidth() int {
	if a.width == 0 {
		return 80
	}
	return a.width
}

func (a *App) contentHeight() int {
	if a.height == 0 {
		return 24
	}
	return a.height - 3 // header + footer
}

func (a *App) View() string {
	if a.width == 0 {
		return "загрузка…"
	}
	var body string
	switch a.screen {
	case screenWizard:
		if a.wizard != nil {
			body = a.wizard.view(a.contentWidth(), a.contentHeight())
		}
	case screenCard:
		body = a.viewCard()
	default:
		body = a.viewList()
	}
	out := lipgloss.JoinVertical(lipgloss.Left, a.viewHeader(), body, a.viewFooter())
	if n := len(a.dialogs); n > 0 {
		dlg := a.dialogs[n-1].view(a.width)
		out = overlay(out, dlg, a.width, a.height)
	}
	return out
}

func (a *App) viewHeader() string {
	left := ui.Logo() + "  " + ui.Faint.Render("v"+a.deps.Version)
	var mid string
	if a.screen == screenCard {
		if s := a.cardSession(); s != nil {
			mid = ui.Title.Render(s.server.Name) + " " + ui.Faint.Render(s.server.User+"@"+s.server.Address()) + "  " + ui.RouteBadge(s.route.Kind()) + "  " + a.stateBadge(s)
		}
	} else {
		mid = ui.Subtitle.Render(fmt.Sprintf("%d серверов", len(a.servers)))
	}
	right := ui.Faint.Render(time.Now().Format("15:04:05"))
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(mid) - lipgloss.Width(right) - 4
	if gap < 1 {
		gap = 1
	}
	mid = ui.Truncate(mid, a.width-lipgloss.Width(left)-lipgloss.Width(right)-6)
	return ui.Header.Width(a.width).Render(left + "  " + mid + strings.Repeat(" ", gap) + right)
}

func (a *App) stateBadge(s *session) string {
	switch s.state {
	case "online":
		return ui.Badge("● online", ui.ColMint, ui.ColMintLo)
	case "connecting":
		return ui.Badge(a.spin.View()+" connecting", ui.ColAmber, ui.ColAmberLo)
	case "error", "offline":
		return ui.Badge("● offline", ui.ColRose, ui.ColRoseLo)
	}
	return ui.Badge("○ idle", ui.ColDim, ui.ColPanelAlt)
}

func (a *App) viewFooter() string {
	var hints string
	switch a.screen {
	case screenWizard:
		hints = ui.KeyHint("tab", "поле", "enter", "далее", "esc", "отмена")
	case screenCard:
		hints = a.cardHints()
	default:
		hints = ui.KeyHint("enter", "открыть", "c", "подключить", "a", "добавить", "e", "изменить", "d", "удалить", "/", "фильтр", "q", "выход")
	}
	status := ""
	if a.status != "" && time.Since(a.statusAt) < 8*time.Second {
		status = ui.Accent.Render("▍") + " " + ui.Truncate(a.status, a.width-lipgloss.Width(hints)-6)
	}
	gap := a.width - lipgloss.Width(hints) - lipgloss.Width(status) - 2
	if gap < 1 {
		gap = 1
		hints = ui.Truncate(hints, a.width-lipgloss.Width(status)-4)
	}
	return ui.Footer.Width(a.width).Render(hints + strings.Repeat(" ", gap) + status)
}

// overlay centres dlg over base without a full compositor: it replaces the
// middle lines of base with the dialog lines padded to width.
func overlay(base, dlg string, width, height int) string {
	baseLines := strings.Split(base, "\n")
	dlgLines := strings.Split(dlg, "\n")
	for len(baseLines) < height {
		baseLines = append(baseLines, "")
	}
	top := (height - len(dlgLines)) / 2
	if top < 0 {
		top = 0
	}
	dw := lipgloss.Width(dlg)
	left := (width - dw) / 2
	if left < 0 {
		left = 0
	}
	for i, dl := range dlgLines {
		y := top + i
		if y >= len(baseLines) {
			break
		}
		bl := baseLines[y]
		prefix := ansiCut(bl, left)
		prefix = ui.Pad(prefix, left)
		suffixStart := left + dw
		suffix := ansiSkip(bl, suffixStart)
		baseLines[y] = prefix + dl + suffix
	}
	return strings.Join(baseLines, "\n")
}

// ansiCut returns the first n visible columns of s (ANSI-aware via lipgloss width).
func ansiCut(s string, n int) string {
	if n <= 0 {
		return ""
	}
	return lipgloss.NewStyle().MaxWidth(n).Render(s)
}

// ansiSkip returns s with the first n visible columns removed. Styled text is
// reset at the cut; this is acceptable for a background behind a modal.
func ansiSkip(s string, n int) string {
	plain := stripANSI(s)
	r := []rune(plain)
	if n >= len(r) {
		return ""
	}
	return ui.Faint.Render(string(r[n:]))
}

func stripANSI(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		switch {
		case inEsc:
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
		case r == 0x1b:
			inEsc = true
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
