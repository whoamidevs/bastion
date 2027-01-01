package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/stats"
	"bastion/internal/ui"
)

func (a *App) updateList(msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if a.filterOn {
		switch key.String() {
		case "esc":
			a.filterOn = false
			a.filter.SetValue("")
			a.filter.Blur()
			return nil
		case "enter":
			a.filterOn = false
			a.filter.Blur()
			return nil
		}
		var cmd tea.Cmd
		a.filter, cmd = a.filter.Update(msg)
		a.cursor = 0
		return cmd
	}
	vis := a.visibleServers()
	switch key.String() {
	case "q":
		return a.quit()
	case "j", "down":
		if a.cursor < len(vis)-1 {
			a.cursor++
		}
	case "k", "up":
		if a.cursor > 0 {
			a.cursor--
		}
	case "g", "home":
		a.cursor = 0
	case "G", "end":
		if len(vis) > 0 {
			a.cursor = len(vis) - 1
		}
	case "/":
		a.filterOn = true
		return a.filter.Focus()
	case "a":
		a.wizard = newWizard(a, nil)
		a.screen = screenWizard
		return a.wizard.init()
	case "e":
		if sv := a.selected(); sv != nil {
			a.wizard = newWizard(a, sv)
			a.screen = screenWizard
			return a.wizard.init()
		}
	case "enter", "l", "right":
		if sv := a.selected(); sv != nil {
			return a.openCard(sv.ID)
		}
	case "c":
		if sv := a.selected(); sv != nil {
			return a.connect(sv.ID)
		}
	case "x":
		if sv := a.selected(); sv != nil {
			if s := a.sess(sv.ID); s != nil {
				a.disconnect(s)
				a.setStatus("Отключено: " + sv.Name)
			}
		}
	case "f":
		if sv := a.selected(); sv != nil {
			sv.Fav = !sv.Fav
			_, _ = a.deps.Store.Upsert(*sv)
			a.servers = a.deps.Store.Servers()
		}
	case "d":
		if sv := a.selected(); sv != nil {
			id, name := sv.ID, sv.Name
			a.dialogs = append(a.dialogs, confirmDialog("Удалить сервер "+name+"?",
				"Профиль будет удалён из инвентаря. Ключи, known_hosts и журнал не трогаем.", true, "Удалить", "Отмена",
				func(ok bool, _ []string) tea.Cmd {
					if !ok {
						return nil
					}
					if s, exists := a.sessions[id]; exists {
						a.disconnect(s)
						delete(a.sessions, id)
					}
					_ = a.deps.Store.Delete(id)
					_ = a.deps.Journal.Append(journal.Entry{Server: name, ServerID: id, Event: "delete"})
					return func() tea.Msg { return serversChangedMsg{} }
				}))
		}
	}
	return nil
}

func (a *App) openCard(id string) tea.Cmd {
	s := a.sess(id)
	if s == nil {
		return nil
	}
	a.screen = screenCard
	a.card.open(id)
	a.card.resize(a.contentWidth(), a.contentHeight())
	a.pb = nil
	if s.client == nil && s.state != "connecting" {
		return a.connect(id)
	}
	return nil
}

func (a *App) viewList() string {
	w, h := a.contentWidth(), a.contentHeight()
	if len(a.servers) == 0 {
		return a.viewEmpty(w, h)
	}
	if a.narrow() {
		return a.viewServerList(w, h)
	}
	lw := 40
	if w > 140 {
		lw = 48
	}
	left := a.viewServerList(lw, h)
	right := a.viewPreview(w-lw, h)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

func (a *App) viewEmpty(w, h int) string {
	art := ui.Accent.Render(`
   ▄▄▄▄▄▄▄▄▄
  █ ⛨       █   Bastion Terminal — SSH через Tor/прокси
  █  BASTION █   и харденинг без потери доступа
  ▀▀▀▀▀▀▀▀▀▀▀`)
	body := art + "\n\n" + ui.Subtitle.Render("Серверов пока нет.") + "\n\n" +
		ui.KeyHint("a", "добавить сервер вручную") + "\n" +
		ui.Faint.Render("или в терминале: bastion add <name> user@host --route tor") + "\n" +
		ui.Faint.Render("импорт ~/.ssh/config: bastion import-ssh-config")
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, body)
}

func (a *App) viewServerList(w, h int) string {
	vis := a.visibleServers()
	var rows []string
	inner := w - 4
	if a.filterOn || a.filter.Value() != "" {
		rows = append(rows, a.filter.View(), "")
	}
	// group header rendering
	lastGroup := "\x00"
	avail := h - 2 - len(rows)
	start := 0
	if a.cursor >= avail && avail > 0 {
		start = a.cursor - avail + 1
	}
	for i := start; i < len(vis) && len(rows) < h-2; i++ {
		sv := vis[i]
		if sv.Group != lastGroup && !a.narrow() {
			lastGroup = sv.Group
			g := sv.Group
			if g == "" {
				g = "без группы"
			}
			rows = append(rows, ui.Faint.Render(strings.ToUpper(g)))
		}
		rows = append(rows, a.serverRow(sv, inner, i == a.cursor))
	}
	content := strings.Join(rows, "\n")
	st := ui.Panel
	if a.screen == screenList {
		st = ui.PanelActive
	}
	return st.Width(w - 2).Height(h - 2).Render(content)
}

func (a *App) serverRow(sv inventory.Server, w int, selected bool) string {
	s := a.sessions[sv.ID]
	state := "idle"
	if s != nil {
		state = s.state
	}
	dot := ui.StatusDot(map[string]string{"online": "online", "connecting": "busy", "error": "offline", "offline": "offline"}[state])
	if state == "connecting" {
		dot = a.spin.View()
	}
	fav := " "
	if sv.Fav {
		fav = ui.Warn.Render("★")
	}
	score := ui.ScorePill(-1)
	if sv.LastScore > 0 {
		score = ui.ScorePill(sv.LastScore)
	}
	route := ui.RouteBadge(a.routeKind(sv))
	name := ui.Truncate(sv.Name, w-lipgloss.Width(route)-lipgloss.Width(score)-8)
	line := fmt.Sprintf("%s %s %s", dot, fav, name)
	gap := w - lipgloss.Width(line) - lipgloss.Width(route) - lipgloss.Width(score) - 2
	if gap < 1 {
		gap = 1
	}
	line += strings.Repeat(" ", gap) + route + " " + score
	if selected {
		return ui.Selected.Width(w).Render(line)
	}
	return line
}

func (a *App) routeKind(sv inventory.Server) string {
	rt, err := a.deps.Store.Route(sv.Route)
	if err != nil {
		return "direct"
	}
	return rt.Kind()
}

func (a *App) viewPreview(w, h int) string {
	sv := a.selected()
	if sv == nil {
		return ui.Panel.Width(w - 2).Height(h - 2).Render("")
	}
	s := a.sess(sv.ID)
	inner := w - 6
	var b strings.Builder
	b.WriteString(ui.Title.Render(sv.Name) + "  " + ui.RouteBadge(s.route.Kind()) + "  " + a.stateBadge(s) + "\n")
	b.WriteString(ui.Faint.Render(ui.Truncate(sv.User+"@"+sv.Address(), inner)) + "\n\n")
	kv := func(k, v string) {
		if v == "" {
			return
		}
		b.WriteString(ui.Label.Render(k) + ui.Truncate(v, inner-17) + "\n")
	}
	kv("Маршрут", s.route.String())
	if s.route.UsesTor() {
		b.WriteString(ui.Label.Render("") + ui.Faint.Render("⚠ exit-IP не попадёт в whitelist fail2ban (GR-3)") + "\n")
	}
	kv("Аутентификация", authSummary(*sv))
	if sv.HostKey != "" {
		kv("Host key", sv.HostKey)
	} else {
		kv("Host key", ui.Warn.Render("ещё не закреплён — TOFU при первом входе"))
	}
	if s.env != nil {
		kv("Система", fmt.Sprintf("%s · %s · %s", s.env.PrettyName, s.env.Kernel, s.env.Arch))
		kv("Инструменты", envTools(*s.env))
	}
	if !sv.LastSeen.IsZero() {
		kv("Последний раз", sv.LastSeen.Format("02.01 15:04")+" ("+stats.Dur(time.Since(sv.LastSeen))+" назад)")
	}
	if len(sv.Tags) > 0 {
		kv("Теги", strings.Join(sv.Tags, ", "))
	}
	if sv.Notes != "" {
		kv("Заметки", sv.Notes)
	}
	if s.err != nil {
		b.WriteString("\n" + ui.Danger.Render("✖ ") + lipgloss.NewStyle().Width(inner-2).Render(s.err.Error()) + "\n")
	}
	if s.snap != nil {
		b.WriteString("\n" + ui.Divider(inner) + "\n")
		b.WriteString(ui.Meter("CPU", s.snap.CPU.Pct/100, inner-14) + "\n")
		b.WriteString(ui.Meter("RAM", s.snap.Mem.UsedPct/100, inner-14) + "\n")
		if len(s.snap.Disks) > 0 {
			b.WriteString(ui.Meter("Диск", s.snap.Disks[0].UsePct/100, inner-14) + "\n")
		}
		hist := s.collector.History()
		b.WriteString("\n" + ui.Label.Render("CPU 10 мин") + ui.Sparkline(hist.CPU, inner-16, 100, ui.ColAccent) + "\n")
		b.WriteString(ui.Label.Render("load") + fmt.Sprintf("%.2f %.2f %.2f", s.snap.Load[0], s.snap.Load[1], s.snap.Load[2]) + ui.Faint.Render(fmt.Sprintf("   up %s", stats.Dur(s.snap.Uptime))) + "\n")
	}
	if sv.LastScore > 0 {
		b.WriteString("\n" + ui.ScoreRing(sv.LastScore, min(inner, 40)) + "\n")
	} else {
		b.WriteString("\n" + ui.Faint.Render("Security score появится после первой проверки (вкладка Безопасность)") + "\n")
	}
	return ui.Panel.Width(w - 2).Height(h - 2).Render(b.String())
}

func authSummary(sv inventory.Server) string {
	var parts []string
	if sv.KeyFile != "" {
		parts = append(parts, "ключ "+sv.KeyFile)
	}
	if sv.UseAgent {
		parts = append(parts, "ssh-agent")
	}
	if sv.AskPassword {
		parts = append(parts, "пароль/2FA по запросу")
	}
	if len(parts) == 0 {
		return "ssh-agent (по умолчанию)"
	}
	return strings.Join(parts, ", ")
}

func envTools(e inventory.Environment) string {
	var t []string
	t = append(t, e.PkgManager, e.Init)
	if e.Firewall != "" && e.Firewall != "none" {
		t = append(t, e.Firewall)
	}
	if e.Fail2ban {
		t = append(t, "fail2ban")
	}
	if e.Docker {
		t = append(t, "docker")
	}
	if e.IsRoot {
		t = append(t, "root")
	} else if e.Sudo {
		t = append(t, "sudo✓")
	} else {
		t = append(t, ui.Warn.Render("sudo✗"))
	}
	return strings.Join(t, " · ")
}
