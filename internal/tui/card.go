package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bastion/internal/report"
	"bastion/internal/stats"
	"bastion/internal/ui"
)

var tabNames = []string{"Обзор", "Статистика", "Безопасность", "Сервисы", "Логи", "Плейбуки", "Журнал"}

const (
	tabOverview = iota
	tabStats
	tabSecurity
	tabServices
	tabLogs
	tabPlaybooks
	tabJournal
)

// cardModel is the per-server detail screen.
type cardModel struct {
	id        string
	tab       int
	width     int
	height    int
	logsVP    viewport.Model
	logFilter textinput.Model
	filtering bool
	secCursor int
	jrnVP     viewport.Model
}

func newCardModel() cardModel {
	lf := textinput.New()
	lf.Prompt = "unit: "
	lf.Placeholder = "ssh, nginx, docker… (пусто = всё)"
	return cardModel{logsVP: viewport.New(80, 20), jrnVP: viewport.New(80, 20), logFilter: lf}
}

func (c *cardModel) open(id string) {
	if c.id != id {
		c.tab = tabOverview
		c.secCursor = 0
	}
	c.id = id
}

func (c *cardModel) resize(w, h int) {
	c.width, c.height = w, h
	c.logsVP.Width, c.logsVP.Height = w-4, h-6
	c.jrnVP.Width, c.jrnVP.Height = w-4, h-5
}

func (c *cardModel) setLogs(text string) {
	c.logsVP.SetContent(colorizeLogs(text))
	c.logsVP.GotoBottom()
}

func (a *App) cardSession() *session {
	if a.card.id == "" {
		return nil
	}
	return a.sess(a.card.id)
}

func (a *App) cardHints() string {
	base := ui.KeyHint("←/→", "вкладка", "esc", "назад")
	switch a.card.tab {
	case tabOverview:
		return base + "  " + ui.KeyHint("c", "переподключить", "t", "терминал", "p", "пауза опроса", "R", "отчёт")
	case tabSecurity:
		return base + "  " + ui.KeyHint("s", "проверить", "enter", "детали", "f", "исправить", "R", "отчёт")
	case tabLogs:
		return base + "  " + ui.KeyHint("r", "обновить", "u", "фильтр по unit", "j/k", "скролл")
	case tabPlaybooks:
		if a.pb != nil {
			return base + "  " + a.pb.hints()
		}
		return base + "  " + ui.KeyHint("enter", "план (dry-run)")
	}
	return base
}

func (a *App) updateCard(msg tea.Msg) tea.Cmd {
	s := a.cardSession()
	if s == nil {
		a.screen = screenList
		return nil
	}
	if a.card.tab == tabPlaybooks && a.pb != nil {
		if cmd, handled := a.pb.handleKey(msg); handled {
			return cmd
		}
	}
	if a.card.tab == tabLogs && a.card.filtering {
		if key, ok := msg.(tea.KeyMsg); ok {
			switch key.String() {
			case "enter":
				a.card.filtering = false
				a.card.logFilter.Blur()
				return a.fetchLogs(s, strings.TrimSpace(a.card.logFilter.Value()))
			case "esc":
				a.card.filtering = false
				a.card.logFilter.Blur()
				return nil
			}
		}
		var cmd tea.Cmd
		a.card.logFilter, cmd = a.card.logFilter.Update(msg)
		return cmd
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	switch key.String() {
	case "esc", "q":
		if a.pb != nil && a.pb.busy() {
			a.setStatus("Дождитесь завершения плейбука или подтвердите/откатите изменения")
			return nil
		}
		a.screen = screenList
		return nil
	case "right", "tab", "l":
		a.card.tab = (a.card.tab + 1) % len(tabNames)
		return a.onTabEnter(s)
	case "left", "shift+tab", "h":
		a.card.tab = (a.card.tab + len(tabNames) - 1) % len(tabNames)
		return a.onTabEnter(s)
	case "1", "2", "3", "4", "5", "6", "7":
		a.card.tab = int(key.String()[0] - '1')
		return a.onTabEnter(s)
	case "c":
		return a.connect(s.server.ID)
	case "p":
		s.polling = !s.polling
		if s.polling {
			a.setStatus("Опрос статистики возобновлён")
			return a.collect(s)
		}
		a.setStatus("Опрос статистики на паузе")
		return nil
	case "t":
		return a.openShell(s)
	case "R":
		return a.saveReport(s)
	}
	switch a.card.tab {
	case tabSecurity:
		return a.updateSecurity(s, key)
	case tabLogs:
		switch key.String() {
		case "r":
			return a.fetchLogs(s, a.card.logFilter.Value())
		case "u":
			a.card.filtering = true
			return a.card.logFilter.Focus()
		}
		var cmd tea.Cmd
		a.card.logsVP, cmd = a.card.logsVP.Update(msg)
		return cmd
	case tabJournal:
		var cmd tea.Cmd
		a.card.jrnVP, cmd = a.card.jrnVP.Update(msg)
		return cmd
	case tabPlaybooks:
		if a.pb == nil {
			a.pb = newPlaybookView(a, s)
			a.pb.resize(a.contentWidth(), a.contentHeight())
		}
		cmd, _ := a.pb.handleKey(msg)
		return cmd
	}
	return nil
}

func (a *App) onTabEnter(s *session) tea.Cmd {
	switch a.card.tab {
	case tabSecurity:
		if s.findings == nil && s.client != nil && !s.assessing {
			return a.assess(s)
		}
	case tabLogs:
		a.card.setLogs(s.logs)
		if s.logs == "" && s.client != nil {
			return a.fetchLogs(s, "")
		}
	case tabPlaybooks:
		if a.pb == nil || a.pb.sess != s {
			a.pb = newPlaybookView(a, s)
			a.pb.resize(a.contentWidth(), a.contentHeight())
		}
	case tabJournal:
		a.card.jrnVP.SetContent(a.renderJournal(s))
	}
	return nil
}

func (a *App) saveReport(s *session) tea.Cmd {
	if s.findings == nil {
		a.setStatus("Сначала выполните проверку безопасности (вкладка Безопасность, s)")
		return nil
	}
	r := report.Report{GeneratedAt: time.Now(), Server: s.server, Env: s.env, Route: s.route.String(), Findings: s.findings, Score: s.score, BastionVersion: a.deps.Version, PlaybookVersions: a.playbookVersions()}
	dir := a.deps.Paths.Reports
	return func() tea.Msg {
		md, js, err := report.Save(dir, r)
		return reportSavedMsg{md: md, js: js, err: err}
	}
}

func (a *App) playbookVersions() map[string]string {
	out := map[string]string{}
	for _, p := range a.deps.Catalog.List() {
		out[p.ID] = p.Version
	}
	return out
}

// --- views ---------------------------------------------------------------------

func (a *App) viewCard() string {
	s := a.cardSession()
	if s == nil {
		return ""
	}
	w, h := a.contentWidth(), a.contentHeight()
	tabs := ui.Tabs(tabNames, a.card.tab, w-2)
	bodyH := h - 2
	var body string
	switch a.card.tab {
	case tabOverview:
		body = a.viewOverview(s, w, bodyH)
	case tabStats:
		body = a.viewStats(s, w, bodyH)
	case tabSecurity:
		body = a.viewSecurity(s, w, bodyH)
	case tabServices:
		body = a.viewServices(s, w, bodyH)
	case tabLogs:
		body = a.viewLogs(s, w, bodyH)
	case tabPlaybooks:
		if a.pb == nil {
			a.pb = newPlaybookView(a, s)
			a.pb.resize(w, h)
		}
		body = a.pb.view(w, bodyH)
	case tabJournal:
		body = ui.Panel.Width(w - 2).Height(bodyH - 2).Render(a.card.jrnVP.View())
	}
	return lipgloss.JoinVertical(lipgloss.Left, " "+tabs, body)
}

func (a *App) waiting(s *session, w, h int) (string, bool) {
	switch {
	case s.state == "connecting" && s.snap == nil:
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, a.spin.View()+" Подключаюсь через "+s.route.String()+"…\n"+ui.Faint.Render(a.status)), true
	case s.snap != nil:
		return "", false // show the last snapshot even when offline
	case s.client == nil:
		msg := ui.Subtitle.Render("Нет соединения.") + "  " + ui.KeyHint("c", "подключиться")
		if s.err != nil {
			msg += "\n\n" + ui.Danger.Render("✖ ") + lipgloss.NewStyle().Width(min(w-10, 90)).Render(s.err.Error())
		}
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, msg), true
	case s.snap == nil:
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, a.spin.View()+" Первый опрос статистики…"), true
	}
	return "", false
}

func (a *App) viewOverview(s *session, w, h int) string {
	if v, wait := a.waiting(s, w, h); wait {
		return v
	}
	sn := s.snap
	colW := (w - 6) / 2
	if a.narrow() {
		colW = w - 4
	}
	// Left column: identity + meters
	var l strings.Builder
	l.WriteString(ui.Title.Render(sn.Hostname) + "  " + ui.Faint.Render(sn.Kernel) + "\n")
	if s.env != nil {
		l.WriteString(ui.Subtitle.Render(s.env.PrettyName+" · "+s.env.Arch) + "\n")
	}
	l.WriteString(ui.Faint.Render(fmt.Sprintf("uptime %s · load %.2f %.2f %.2f · %d CPU · TZ %s", stats.Dur(sn.Uptime), sn.Load[0], sn.Load[1], sn.Load[2], sn.NCPU, sn.TZ)) + "\n\n")
	mw := colW - 38
	if mw < 10 {
		mw = 10
	}
	l.WriteString(ui.Meter("CPU", sn.CPU.Pct/100, mw) + "\n")
	l.WriteString(ui.Meter("RAM", sn.Mem.UsedPct/100, mw) + ui.Faint.Render("  "+stats.Bytes(sn.Mem.Used)+" / "+stats.Bytes(sn.Mem.Total)) + "\n")
	if sn.Mem.SwapTotal > 0 {
		l.WriteString(ui.Meter("Swap", sn.Mem.SwapPct/100, mw) + "\n")
	}
	for i, d := range sn.Disks {
		if i >= 3 {
			break
		}
		l.WriteString(ui.Meter(ui.Truncate(d.Mount, 6), d.UsePct/100, mw) + ui.Faint.Render("  "+stats.Bytes(d.Used)+" / "+stats.Bytes(d.Size)) + "\n")
	}
	hist := s.collector.History()
	l.WriteString("\n" + ui.Label.Render("CPU") + ui.Sparkline(hist.CPU, colW-16, 100, ui.ColAccent) + "\n")
	l.WriteString(ui.Label.Render("RAM") + ui.Sparkline(hist.Mem, colW-16, 100, ui.ColViolet) + "\n")
	l.WriteString(ui.Label.Render("net ↓") + ui.Sparkline(hist.RxRate, colW-16, 0, ui.ColSky) + "\n")
	l.WriteString(ui.Label.Render("net ↑") + ui.Sparkline(hist.TxRate, colW-16, 0, ui.ColMint) + "\n")
	var rx, tx float64
	for _, i := range sn.Ifaces {
		rx += i.RxRate
		tx += i.TxRate
	}
	l.WriteString(ui.Faint.Render(fmt.Sprintf("              ↓ %s  ↑ %s  · %d соединений", stats.Rate(rx), stats.Rate(tx), sn.Conns)) + "\n")

	// Right column: security & housekeeping at a glance
	var r strings.Builder
	r.WriteString(ui.Title.Render("Состояние") + "\n\n")
	kv := func(k string, v string) { r.WriteString(ui.Label.Width(16).Render(k) + v + "\n") }
	if s.score.Total > 0 || s.findings != nil {
		kv("Security score", ui.ScorePill(s.score.Total)+"  "+ui.Faint.Render(fmt.Sprintf("%d ✔ · %d ✖", s.score.Passed, s.score.Failed)))
	} else {
		kv("Security score", ui.Faint.Render("не проверялся — вкладка 3"))
	}
	conn := ui.Faint.Render("нет соединения — последние данные")
	if s.client != nil {
		conn = ui.Faint.Render(s.client.AuthMethod + " · " + ui.Truncate(s.client.Fingerprint, colW-30))
	}
	kv("Соединение", ui.RouteBadge(s.route.Kind())+" "+conn)
	upd := fmt.Sprintf("%d всего", sn.Updates.Total)
	if sn.Updates.Security > 0 {
		upd = ui.Warn.Render(fmt.Sprintf("%d security", sn.Updates.Security)) + ui.Faint.Render(" / "+upd)
	}
	kv("Обновления", upd)
	if sn.RebootRequired {
		kv("Перезагрузка", ui.Warn.Render("требуется"))
	}
	failed := ui.Good.Render("нет")
	if n := len(sn.FailedUnits); n > 0 {
		failed = ui.Danger.Render(fmt.Sprintf("%d failed", n))
	}
	kv("Сервисы", failed+ui.Faint.Render(fmt.Sprintf(" · %d слушающих портов", len(sn.Listening))))
	if sn.Fail2ban.Available {
		kv("fail2ban", fmt.Sprintf("%d в бане · %d всего", sn.Fail2ban.Banned, sn.Fail2ban.TotalBanned))
	} else {
		kv("fail2ban", ui.Faint.Render("нет данных"))
	}
	sshf := fmt.Sprintf("%d за 24ч", sn.SSHFailed24h)
	if sn.SSHFailed24h > 50 {
		sshf = ui.Warn.Render(sshf)
	}
	kv("Неудачные SSH", sshf)
	if len(sn.Containers) > 0 {
		kv("Docker", fmt.Sprintf("%d контейнеров", len(sn.Containers)))
	}
	if sn.TempC != nil {
		kv("Температура", fmt.Sprintf("%.0f °C", *sn.TempC))
	}
	r.WriteString("\n" + ui.Title.Render("Последние входы") + "\n")
	for i, lg := range sn.Logins {
		if i >= 6 {
			break
		}
		still := ""
		if lg.Still {
			still = ui.Good.Render(" ●")
		}
		r.WriteString(fmt.Sprintf("  %s %s %s%s\n", ui.Pad(ui.Truncate(lg.User, 10), 10), ui.Pad(ui.Truncate(lg.From, 18), 18), ui.Faint.Render(ui.Truncate(lg.When, colW-34)), still))
	}
	if len(sn.Sessions) > 0 {
		r.WriteString(ui.Faint.Render(fmt.Sprintf("  сейчас в системе: %d", len(sn.Sessions))) + "\n")
	}
	if s.lastErr != "" {
		r.WriteString("\n" + ui.Warn.Render("▲ "+ui.Truncate(s.lastErr, colW-4)) + "\n")
	}
	if a.narrow() {
		return ui.Panel.Width(w - 2).Height(h - 2).Render(l.String() + "\n" + r.String())
	}
	left := ui.Panel.Width(colW).Height(h - 2).Render(l.String())
	right := ui.Panel.Width(w - colW - 2).Height(h - 2).Render(r.String())
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

func (a *App) viewStats(s *session, w, h int) string {
	if v, wait := a.waiting(s, w, h); wait {
		return v
	}
	sn := s.snap
	colW := (w - 6) / 2
	var l, r strings.Builder
	// CPU per core
	l.WriteString(ui.Title.Render(fmt.Sprintf("CPU  %.0f%%", sn.CPU.Pct)) + "\n")
	cores := sn.CPU.PerCore
	perRow := 2
	if colW > 70 {
		perRow = 3
	}
	gw := (colW - 4 - perRow*10) / perRow
	for i := 0; i < len(cores); i += perRow {
		var cells []string
		for j := i; j < i+perRow && j < len(cores); j++ {
			cells = append(cells, fmt.Sprintf("%2d %s %3.0f%%", j, ui.Gauge(cores[j]/100, gw, ui.ColAccent), cores[j]))
		}
		l.WriteString(strings.Join(cells, "  ") + "\n")
	}
	l.WriteString("\n" + ui.Title.Render("Память") + "\n")
	l.WriteString(fmt.Sprintf("  used %s · avail %s · cached %s · buffers %s\n", stats.Bytes(sn.Mem.Used), stats.Bytes(sn.Mem.Available), stats.Bytes(sn.Mem.Cached), stats.Bytes(sn.Mem.Buffers)))
	l.WriteString("  " + ui.Gauge(sn.Mem.UsedPct/100, colW-6, ui.ColViolet) + "\n")
	if sn.Mem.SwapTotal > 0 {
		l.WriteString(fmt.Sprintf("  swap %s / %s\n", stats.Bytes(sn.Mem.SwapUsed), stats.Bytes(sn.Mem.SwapTotal)))
	}
	l.WriteString("\n" + ui.Title.Render("Диски") + "\n")
	for _, d := range sn.Disks {
		l.WriteString(fmt.Sprintf("  %s %s %5.1f%%  %s/%s  inode %.0f%%\n", ui.Pad(ui.Truncate(d.Mount, 14), 14), ui.Gauge(d.UsePct/100, colW-52, ui.ColSky), d.UsePct, stats.Bytes(d.Used), stats.Bytes(d.Size), d.InodePct))
	}
	l.WriteString("\n" + ui.Title.Render("Сеть") + "\n")
	for _, i := range sn.Ifaces {
		errs := ""
		if i.RxErr+i.TxErr+i.RxDrop+i.TxDrop > 0 {
			errs = ui.Warn.Render(fmt.Sprintf("  err %d drop %d", i.RxErr+i.TxErr, i.RxDrop+i.TxDrop))
		}
		l.WriteString(fmt.Sprintf("  %s ↓ %s ↑ %s  %s%s\n", ui.Pad(i.Name, 10), ui.Pad(stats.Rate(i.RxRate), 10), ui.Pad(stats.Rate(i.TxRate), 10), ui.Faint.Render("total "+stats.Bytes(i.RxBytes)+"/"+stats.Bytes(i.TxBytes)), errs))
	}
	hist := s.collector.History()
	l.WriteString("\n" + ui.Label.Render("CPU") + ui.Sparkline(hist.CPU, colW-16, 100, ui.ColAccent) + "\n")
	l.WriteString(ui.Label.Render("load1") + ui.Sparkline(hist.Load1, colW-16, 0, ui.ColAmber) + "\n")

	r.WriteString(ui.Title.Render("Процессы по CPU") + "\n")
	r.WriteString(procTable(sn.TopCPU, colW-4))
	r.WriteString("\n" + ui.Title.Render("Процессы по памяти") + "\n")
	r.WriteString(procTable(sn.TopMem, colW-4))
	if len(sn.Warnings) > 0 {
		r.WriteString("\n" + ui.Faint.Render("примечания: "+strings.Join(sn.Warnings, "; ")) + "\n")
	}
	if a.narrow() {
		return ui.Panel.Width(w - 2).Height(h - 2).Render(l.String() + "\n" + r.String())
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, ui.Panel.Width(colW).Height(h-2).Render(l.String()), ui.Panel.Width(w-colW-2).Height(h-2).Render(r.String()))
}

func procTable(ps []stats.Proc, w int) string {
	var b strings.Builder
	b.WriteString(ui.Faint.Render(fmt.Sprintf("  %6s %-10s %5s %5s  %s", "PID", "USER", "CPU%", "MEM%", "CMD")) + "\n")
	for _, p := range ps {
		b.WriteString(fmt.Sprintf("  %6d %-10s %5.1f %5.1f  %s\n", p.PID, ui.Truncate(p.User, 10), p.CPU, p.Mem, ui.Truncate(p.Cmd, w-34)))
	}
	return b.String()
}

func (a *App) viewServices(s *session, w, h int) string {
	if v, wait := a.waiting(s, w, h); wait {
		return v
	}
	sn := s.snap
	colW := (w - 6) / 2
	var l, r strings.Builder
	l.WriteString(ui.Title.Render("Слушающие порты") + "\n")
	ports := append([]stats.Port(nil), sn.Listening...)
	sort.Slice(ports, func(i, j int) bool { return ports[i].Port < ports[j].Port })
	for _, p := range ports {
		pub := ui.Faint.Render("local")
		if strings.HasPrefix(p.Addr, "0.0.0.0") || strings.HasPrefix(p.Addr, "*") || strings.HasPrefix(p.Addr, "::") || strings.HasPrefix(p.Addr, "[::]") {
			pub = ui.Warn.Render("public")
		}
		l.WriteString(fmt.Sprintf("  %-4s %5d  %-22s %s  %s\n", p.Proto, p.Port, ui.Truncate(p.Addr, 22), pub, ui.Accent.Render(p.Process)))
	}
	l.WriteString("\n" + ui.Title.Render("Docker") + "\n")
	if len(sn.Containers) == 0 {
		l.WriteString(ui.Faint.Render("  нет контейнеров или docker недоступен") + "\n")
	}
	for _, c := range sn.Containers {
		l.WriteString(fmt.Sprintf("  %s %s  %s\n", ui.Good.Render("▪"), ui.Pad(ui.Truncate(c.Name, 22), 22), ui.Faint.Render(ui.Truncate(c.Image+" · "+c.Status, colW-30))))
	}
	r.WriteString(ui.Title.Render("Сервисы в состоянии failed") + "\n")
	if len(sn.FailedUnits) == 0 {
		r.WriteString(ui.Good.Render("  ✔ все юниты в порядке") + "\n")
	}
	for _, u := range sn.FailedUnits {
		r.WriteString("  " + ui.Danger.Render("✖ ") + u.Name + "  " + ui.Faint.Render(ui.Truncate(u.Desc, colW-30)) + "\n")
	}
	r.WriteString("\n" + ui.Title.Render("fail2ban") + "\n")
	if !sn.Fail2ban.Available {
		r.WriteString(ui.Faint.Render("  нет данных (не установлен или нужен root)") + "\n")
	} else {
		r.WriteString(fmt.Sprintf("  забанено сейчас %d · всего %d · неудачных %d\n", sn.Fail2ban.Banned, sn.Fail2ban.TotalBanned, sn.Fail2ban.Failed))
		for i, ip := range sn.Fail2ban.IPs {
			if i >= 10 {
				r.WriteString(ui.Faint.Render(fmt.Sprintf("  … и ещё %d", len(sn.Fail2ban.IPs)-10)) + "\n")
				break
			}
			r.WriteString("  " + ui.Faint.Render(ip) + "\n")
		}
	}
	r.WriteString("\n" + ui.Title.Render("Сессии") + "\n")
	for _, se := range sn.Sessions {
		r.WriteString(fmt.Sprintf("  %s %s %s %s\n", ui.Pad(se.User, 10), ui.Pad(se.TTY, 8), ui.Pad(se.From, 18), ui.Faint.Render(se.Since)))
	}
	if a.narrow() {
		return ui.Panel.Width(w - 2).Height(h - 2).Render(l.String() + "\n" + r.String())
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, ui.Panel.Width(colW).Height(h-2).Render(l.String()), ui.Panel.Width(w-colW-2).Height(h-2).Render(r.String()))
}

func (a *App) viewLogs(s *session, w, h int) string {
	if s.client == nil {
		if v, wait := a.waiting(s, w, h); wait {
			return v
		}
	}
	head := a.card.logFilter.View()
	if !a.card.filtering && a.card.logFilter.Value() == "" {
		head = ui.Faint.Render("journalctl -n 300 · u — фильтр по unit · r — обновить")
	}
	return ui.Panel.Width(w - 2).Height(h - 2).Render(head + "\n" + ui.Divider(w-6) + "\n" + a.card.logsVP.View())
}

func colorizeLogs(text string) string {
	lines := strings.Split(text, "\n")
	for i, ln := range lines {
		low := strings.ToLower(ln)
		switch {
		case strings.Contains(low, "error") || strings.Contains(low, "failed") || strings.Contains(low, "invalid user"):
			lines[i] = ui.Danger.Render(ln)
		case strings.Contains(low, "warn"):
			lines[i] = ui.Warn.Render(ln)
		case strings.Contains(low, "accepted publickey") || strings.Contains(low, "accepted password"):
			lines[i] = ui.Good.Render(ln)
		}
	}
	return strings.Join(lines, "\n")
}

func (a *App) renderJournal(s *session) string {
	entries, err := a.deps.Journal.Read(s.server.ID, 200)
	if err != nil {
		return ui.Danger.Render(err.Error())
	}
	if len(entries) == 0 {
		return ui.Faint.Render("Журнал пуст. Здесь появятся подключения, закреплённые ключи, планы и применённые плейбуки.")
	}
	var b strings.Builder
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		glyph := ui.Faint.Render("·")
		switch e.Event {
		case "apply", "confirm":
			glyph = ui.Good.Render("✔")
		case "rollback", "fail":
			glyph = ui.Danger.Render("✖")
		case "plan":
			glyph = ui.Accent.Render("◐")
		case "hostkey":
			glyph = ui.Warn.Render("⚿")
		}
		pb := ""
		if e.Playbook != "" {
			pb = ui.Accent.Render(e.Playbook) + " "
		}
		b.WriteString(fmt.Sprintf("%s %s %s %s%s\n", ui.Faint.Render(e.Time.Format("02.01 15:04:05")), glyph, ui.Pad(e.Event, 9), pb, ui.Subtitle.Render(e.Detail)))
	}
	return b.String()
}
