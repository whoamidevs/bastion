package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bastion/internal/journal"
	"bastion/internal/playbook"
	"bastion/internal/remote"
	"bastion/internal/sshx"
	"bastion/internal/ui"
)

// pbStage is where the playbook flow is.
type pbStage int

const (
	pbList pbStage = iota
	pbPlanning
	pbPlan
	pbApplying
	pbAwaitConfirm
	pbConfirming
	pbDone
)

type (
	planMsg struct {
		plan *playbook.Plan
		err  error
	}
	applyEventMsg struct{ ev playbook.Event }
	applyDoneMsg  struct {
		run *playbook.Run
		err error
	}
	confirmDoneMsg struct {
		err      error
		rollback bool
	}
)

// playbookView drives list → plan → apply → confirm for one session.
type playbookView struct {
	app    *App
	sess   *session
	items  []*playbook.Playbook
	cursor int
	stage  pbStage
	plan   *playbook.Plan
	run    *playbook.Run
	engine *playbook.Engine
	events []playbook.Event
	vp     viewport.Model
	err    error
	width  int
	height int
	now    time.Time
	done   string
}

func newPlaybookView(a *App, s *session) *playbookView {
	v := &playbookView{app: a, sess: s, vp: viewport.New(80, 20), now: time.Now()}
	distro := ""
	if s.env != nil {
		distro = s.env.Distro
	}
	for _, p := range a.deps.Catalog.List() {
		if distro == "" || p.AppliesTo(distro) {
			v.items = append(v.items, p)
		}
	}
	return v
}

func (v *playbookView) resize(w, h int) {
	v.width, v.height = w, h
	v.vp.Width, v.vp.Height = w-6, h-12
}

func (v *playbookView) busy() bool {
	return v.stage == pbApplying || v.stage == pbAwaitConfirm || v.stage == pbConfirming || v.stage == pbPlanning
}

func (v *playbookView) selectID(id string) {
	for i, p := range v.items {
		if p.ID == id {
			v.cursor = i
		}
	}
}

func (v *playbookView) current() *playbook.Playbook {
	if v.cursor < len(v.items) {
		return v.items[v.cursor]
	}
	return nil
}

func (v *playbookView) hints() string {
	switch v.stage {
	case pbList:
		return ui.KeyHint("enter", "план (dry-run)", "j/k", "выбор")
	case pbPlan:
		return ui.KeyHint("a", "применить", "j/k", "скролл", "esc", "к списку")
	case pbAwaitConfirm:
		return ui.KeyHint("enter", "ВСЁ ОК — подтвердить новой сессией", "x", "откатить сейчас")
	case pbDone:
		return ui.KeyHint("esc", "к списку")
	}
	return ""
}

func (v *playbookView) tick(t time.Time) tea.Cmd {
	v.now = t
	return nil
}

// facts builds display-only facts (no network) for rendering step names.
func (v *playbookView) facts() playbook.Facts {
	f := playbook.Facts{Route: v.sess.route, User: v.sess.server.User, ClientIP: "<ваш IP>"}
	if v.sess.env != nil {
		f.Env = *v.sess.env
	}
	return f
}

// newEngine builds the playbook engine for the session's live client.
func (v *playbookView) newEngine(ctx context.Context) (*playbook.Engine, error) {
	s := v.sess
	if s.client == nil {
		return nil, fmt.Errorf("нет соединения с сервером")
	}
	facts := playbook.Facts{Route: s.route, User: s.server.User}
	if s.env != nil {
		facts.Env = *s.env
	}
	if ip, err := s.client.ClientIP(ctx); err == nil {
		facts.ClientIP = ip
	}
	eng := &playbook.Engine{Runner: s.client, Facts: facts, Watchdog: v.app.deps.Settings.WatchdogTimeout, Prober: &keyProber{app: v.app, sess: s}}
	return eng, nil
}

// keyProber implements GR-1 by opening a brand-new key-only SSH session.
type keyProber struct {
	app  *App
	sess *session
}

func (k *keyProber) KeyLogin(ctx context.Context) (remote.Runner, func(), error) {
	sv := k.sess.server
	cfg := sshx.Config{Route: k.sess.route, TorSocks: k.app.deps.Settings.TorSocks, TorOnly: k.app.deps.Settings.TorOnly, Timeout: k.app.deps.Settings.ConnectTimeout,
		KnownHosts: k.app.deps.HostKeys, Prompter: k.app.prompter(), KeyOnly: true}
	c, err := sshx.Connect(ctx, sv, cfg)
	if err != nil {
		return nil, nil, err
	}
	return c, func() { c.Close() }, nil
}

// freshSession opens a new full session for GR-4 confirmation.
func (v *playbookView) freshSession(ctx context.Context) (*sshx.Client, error) {
	s := v.sess
	cfg := sshx.Config{Route: s.route, TorSocks: v.app.deps.Settings.TorSocks, TorOnly: v.app.deps.Settings.TorOnly, Timeout: v.app.deps.Settings.ConnectTimeout,
		KnownHosts: v.app.deps.HostKeys, Prompter: v.app.prompter()}
	return sshx.Connect(ctx, s.server, cfg)
}

func (v *playbookView) startPlan() tea.Cmd {
	p := v.current()
	if p == nil {
		return nil
	}
	ctx := context.Background()
	eng, err := v.newEngine(ctx)
	if err != nil {
		v.err = err
		return nil
	}
	v.engine, v.err, v.stage, v.plan = eng, nil, pbPlanning, nil
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		pl, err := eng.DryRun(ctx, p, nil)
		return planMsg{plan: pl, err: err}
	}
}

func (v *playbookView) apply() tea.Cmd {
	p := v.current()
	if p == nil || v.engine == nil || v.plan == nil || len(v.plan.Blockers) > 0 {
		return nil
	}
	eng := v.engine
	send := v.app.send
	eng.OnEvent = func(ev playbook.Event) { send(applyEventMsg{ev: ev}) }
	v.stage, v.events, v.err = pbApplying, nil, nil
	_ = v.app.deps.Journal.Append(journal.Entry{Server: v.sess.server.Name, ServerID: v.sess.server.ID, Playbook: p.ID, Event: "apply", Detail: "start", Route: v.sess.route.String()})
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		run, err := eng.Apply(ctx, p, nil)
		return applyDoneMsg{run: run, err: err}
	}
}

func (v *playbookView) confirm() tea.Cmd {
	if v.run == nil || v.engine == nil {
		return nil
	}
	v.stage = pbConfirming
	eng, run := v.engine, v.run
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		fresh, err := v.freshSession(ctx)
		if err != nil {
			return confirmDoneMsg{err: fmt.Errorf("новая сессия не открылась — изменения НЕ подтверждены, откат произойдёт по таймеру: %w", err)}
		}
		defer fresh.Close()
		if err := eng.Confirm(ctx, run, fresh); err != nil {
			return confirmDoneMsg{err: err}
		}
		return confirmDoneMsg{}
	}
}

func (v *playbookView) rollback() tea.Cmd {
	if v.run == nil || v.engine == nil {
		return nil
	}
	v.stage = pbConfirming
	eng, run := v.engine, v.run
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		eng.RollbackRun(ctx, run)
		return confirmDoneMsg{rollback: true}
	}
}

func (v *playbookView) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case planMsg:
		if m.err != nil {
			v.err, v.stage = m.err, pbList
			return nil
		}
		v.plan, v.stage = m.plan, pbPlan
		v.vp.SetContent(v.renderPlan())
		v.vp.GotoTop()
		_ = v.app.deps.Journal.Append(journal.Entry{Server: v.sess.server.Name, ServerID: v.sess.server.ID, Playbook: m.plan.Playbook.ID, Event: "plan", Detail: fmt.Sprintf("%d шагов, %d diff, blockers=%d", len(m.plan.Steps), len(m.plan.Diffs), len(m.plan.Blockers))})
	case applyEventMsg:
		v.events = append(v.events, m.ev)
		v.vp.SetContent(v.renderProgress())
		v.vp.GotoBottom()
	case applyDoneMsg:
		v.run = m.run
		if m.err != nil {
			v.err = m.err
			v.stage = pbDone
			v.done = "Ошибка: " + m.err.Error()
			_ = v.app.deps.Journal.Append(journal.Entry{Server: v.sess.server.Name, ServerID: v.sess.server.ID, Playbook: v.current().ID, Event: "fail", Detail: m.err.Error()})
			v.vp.SetContent(v.renderProgress())
			return nil
		}
		if m.run.Confirmed {
			v.stage = pbDone
			v.done = "Плейбук применён. Опасных изменений не было — подтверждение не требуется."
			_ = v.app.deps.Journal.Append(journal.Entry{Server: v.sess.server.Name, ServerID: v.sess.server.ID, Playbook: v.current().ID, RunID: m.run.ID, Event: "confirm", Detail: "non-danger"})
			return v.app.assess(v.sess)
		}
		v.stage = pbAwaitConfirm
		v.vp.SetContent(v.renderProgress())
	case confirmDoneMsg:
		v.stage = pbDone
		switch {
		case m.rollback:
			v.done = "Изменения откачены. Конфиги восстановлены из бэкапа."
			_ = v.app.deps.Journal.Append(journal.Entry{Server: v.sess.server.Name, ServerID: v.sess.server.ID, Playbook: v.current().ID, RunID: v.run.ID, Event: "rollback", Detail: "manual"})
		case m.err != nil:
			v.err = m.err
			v.stage = pbAwaitConfirm
			v.app.setStatus(m.err.Error())
			return nil
		default:
			v.done = "Подтверждено новой сессией. Сторожевой таймер снят, изменения закреплены."
			_ = v.app.deps.Journal.Append(journal.Entry{Server: v.sess.server.Name, ServerID: v.sess.server.ID, Playbook: v.current().ID, RunID: v.run.ID, Event: "confirm", Detail: "new session"})
			return tea.Batch(v.app.assess(v.sess), v.app.detectEnv(v.sess))
		}
	}
	return nil
}

func (v *playbookView) handleKey(msg tea.Msg) (tea.Cmd, bool) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil, false
	}
	switch v.stage {
	case pbList:
		switch key.String() {
		case "j", "down":
			if v.cursor < len(v.items)-1 {
				v.cursor++
			}
			return nil, true
		case "k", "up":
			if v.cursor > 0 {
				v.cursor--
			}
			return nil, true
		case "enter":
			return v.startPlan(), true
		}
	case pbPlan:
		switch key.String() {
		case "esc", "q":
			v.stage = pbList
			return nil, true
		case "a":
			p := v.current()
			if len(v.plan.Blockers) > 0 {
				v.app.setStatus("Есть блокеры — применение запрещено")
				return nil, true
			}
			if v.plan.NoChanges {
				v.app.setStatus("Изменений нет — всё уже применено")
				return nil, true
			}
			body := fmt.Sprintf("Будет применён плейбук «%s» на %s.", p.Title, v.sess.server.Name)
			if p.Danger {
				body += fmt.Sprintf("\n\nЭто ОПАСНОЕ изменение: оно может затронуть доступ по SSH. Сначала на сервере будет поставлен сторожевой таймер (%s). Если за %d минут вы не подтвердите «всё ок» новой сессией, конфиги откатятся автоматически.", v.plan.Watchdog, int(v.app.deps.Settings.WatchdogTimeout.Minutes()))
			}
			v.app.dialogs = append(v.app.dialogs, confirmDialog("Применить плейбук?", body, p.Danger, "Применить", "Отмена", func(ok bool, _ []string) tea.Cmd {
				if !ok {
					return nil
				}
				return v.apply()
			}))
			return nil, true
		}
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		return cmd, true
	case pbAwaitConfirm:
		switch key.String() {
		case "enter":
			return v.confirm(), true
		case "x":
			v.app.dialogs = append(v.app.dialogs, confirmDialog("Откатить изменения сейчас?", "Конфиги будут восстановлены из бэкапа, сервисы перезапущены.", true, "Откатить", "Отмена", func(ok bool, _ []string) tea.Cmd {
				if !ok {
					return nil
				}
				return v.rollback()
			}))
			return nil, true
		}
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		return cmd, true
	case pbDone:
		switch key.String() {
		case "esc", "q", "enter":
			v.stage, v.plan, v.run, v.err, v.events = pbList, nil, nil, nil, nil
			return nil, true
		}
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		return cmd, true
	case pbApplying, pbConfirming, pbPlanning:
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		return cmd, true
	}
	return nil, false
}

// --- rendering --------------------------------------------------------------

func (v *playbookView) view(w, h int) string {
	switch v.stage {
	case pbList:
		return v.viewList(w, h)
	default:
		return v.viewFlow(w, h)
	}
}

func (v *playbookView) viewList(w, h int) string {
	leftW := 44
	if v.app.narrow() {
		leftW = w - 4
	}
	var l strings.Builder
	lastCat := ""
	for i, p := range v.items {
		if p.Category != lastCat {
			lastCat = p.Category
			if i > 0 {
				l.WriteString("\n")
			}
			l.WriteString(ui.Faint.Render(strings.ToUpper(catTitle(p.Category))) + "\n")
		}
		mark := " "
		if p.Danger {
			mark = ui.Danger.Render("‼")
		}
		line := fmt.Sprintf("%s %s", mark, ui.Truncate(p.Title, leftW-8))
		if i == v.cursor {
			line = ui.Selected.Width(leftW - 4).Render(line)
		}
		l.WriteString(line + "\n")
	}
	if v.err != nil {
		l.WriteString("\n" + ui.Danger.Render("✖ "+ui.Truncate(v.err.Error(), leftW-6)))
	}
	var r strings.Builder
	if p := v.current(); p != nil {
		rightW := w - leftW - 6
		r.WriteString(ui.Title.Render(p.Title) + "  " + ui.Faint.Render("v"+p.Version) + "\n")
		if p.Danger {
			r.WriteString(ui.Badge("‼ опасное изменение — со сторожевым таймером", ui.ColRose, ui.ColRoseLo) + "\n")
		}
		body := lipgloss.NewStyle().Width(rightW)
		if e := p.Explain.Render(playbook.Facts{Vars: p.Vars}); !e.Empty() {
			r.WriteString("\n")
			for _, it := range [][2]string{{"Что это", e.What}, {"Зачем", e.Why}, {"Что поменяется", e.Changes}, {"Риски", e.Risk}} {
				if t := strings.TrimSpace(it[1]); t != "" {
					r.WriteString(ui.Label.Render(it[0]) + "\n" + body.Render(t) + "\n\n")
				}
			}
		} else {
			r.WriteString("\n" + body.Render(strings.TrimSpace(p.Description)) + "\n\n")
		}
		if len(p.Requires) > 0 {
			r.WriteString(ui.Label.Render("Требует") + strings.Join(p.Requires, ", ") + "\n")
		}
		if len(p.Distros) > 0 {
			r.WriteString(ui.Label.Render("Дистрибутивы") + strings.Join(p.Distros, ", ") + "\n")
		}
		if len(p.Files) > 0 {
			r.WriteString(ui.Label.Render("Файлы") + ui.Mono.Render(strings.Join(p.Files, "\n"+strings.Repeat(" ", 16))) + "\n")
		}
		if len(p.Vars) > 0 {
			r.WriteString(ui.Label.Render("Переменные"))
			first := true
			for k, val := range p.Vars {
				if !first {
					r.WriteString(strings.Repeat(" ", 16))
				}
				first = false
				r.WriteString(ui.Accent.Render(k) + " = " + ui.Faint.Render(firstNonEmpty(val, "«пусто»")) + "\n")
			}
		}
		r.WriteString("\n" + ui.Title.Render("Шаги") + "\n")
		facts := v.facts()
		for _, s := range p.Steps {
			glyph := ui.Faint.Render("○")
			if s.Danger {
				glyph = ui.Danger.Render("‼")
			}
			r.WriteString("  " + glyph + " " + ui.Truncate(playbook.RenderText(facts, s.Name), rightW-4) + "\n")
		}
		r.WriteString("\n" + ui.Faint.Render("enter — построить план (dry-run, ничего не меняет)"))
	}
	if v.app.narrow() {
		return ui.Panel.Width(w - 2).Height(h - 2).Render(l.String() + "\n" + r.String())
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, ui.Panel.Width(leftW).Height(h-2).Render(l.String()), ui.Panel.Width(w-leftW-2).Height(h-2).Render(r.String()))
}

func catTitle(c string) string {
	switch c {
	case "ssh":
		return "SSH"
	case "firewall":
		return "Фаервол"
	case "bruteforce":
		return "Защита от подбора паролей"
	case "updates":
		return "Обновления"
	case "users":
		return "Пользователи"
	case "system":
		return "Система"
	}
	return c
}

func (v *playbookView) viewFlow(w, h int) string {
	p := v.current()
	var head strings.Builder
	head.WriteString(ui.Title.Render(p.Title) + "  ")
	switch v.stage {
	case pbPlanning:
		head.WriteString(v.app.spin.View() + " строю план…")
	case pbPlan:
		head.WriteString(ui.Badge("ПЛАН · dry-run", ui.ColAccent, ui.ColAccentLo))
	case pbApplying:
		head.WriteString(ui.Badge(v.app.spin.View()+" ПРИМЕНЯЮ", ui.ColAmber, ui.ColAmberLo))
	case pbAwaitConfirm:
		head.WriteString(ui.Badge("ЖДУ ПОДТВЕРЖДЕНИЯ", ui.ColRose, ui.ColRoseLo))
	case pbConfirming:
		head.WriteString(ui.Badge(v.app.spin.View()+" открываю новую сессию…", ui.ColAmber, ui.ColAmberLo))
	case pbDone:
		if v.err != nil {
			head.WriteString(ui.Badge("ОШИБКА", ui.ColPanel, ui.ColRose))
		} else {
			head.WriteString(ui.Badge("ГОТОВО", ui.ColPanel, ui.ColMint))
		}
	}
	var banner string
	if v.stage == pbAwaitConfirm && v.run != nil {
		left := v.run.Deadline.Sub(v.now).Round(time.Second)
		if left < 0 {
			left = 0
		}
		pct := 1 - float64(left)/float64(v.app.deps.Settings.WatchdogTimeout)
		banner = ui.DialogDanger.Width(w - 8).Render(
			ui.Danger.Render("⏱ Сторожевой таймер: откат через "+left.String()) + "   " + ui.Gauge(pct, w-50, ui.ColRose) + "\n" +
				"Откройте проверку в новой сессии: " + ui.Key.Render("enter") + " — Bastion Terminal сам подключится заново и снимет таймер. " +
				ui.Key.Render("x") + " — откатить сейчас.\n" +
				ui.Faint.Render(fmt.Sprintf("механизм: %s · run %s · бэкап %s", v.run.Watchdog, v.run.ID, v.run.Dir)))
	}
	if v.stage == pbDone {
		style := ui.Good
		if v.err != nil {
			style = ui.Danger
		}
		banner = style.Render(v.done)
	}
	body := v.vp.View()
	content := head.String() + "\n"
	if banner != "" {
		content += banner + "\n"
	}
	content += body
	return ui.Panel.Width(w - 2).Height(h - 2).Render(content)
}

func (v *playbookView) renderPlan() string {
	pl := v.plan
	var b strings.Builder
	if len(pl.Blockers) > 0 {
		b.WriteString(ui.Danger.Render("Применение заблокировано:") + "\n")
		for _, bl := range pl.Blockers {
			b.WriteString("  " + ui.Danger.Render("✖") + " " + bl + "\n")
		}
		b.WriteString("\n")
	}
	for _, wn := range pl.Warnings {
		b.WriteString("  " + ui.Warn.Render("▲") + " " + wn + "\n")
	}
	if len(pl.Warnings) > 0 {
		b.WriteString("\n")
	}
	b.WriteString(ui.Faint.Render(fmt.Sprintf("сторожевой таймер: %s · dry-run выполнен на копиях файлов, сервер не изменён", pl.Watchdog)) + "\n\n")
	b.WriteString(ui.Title.Render("Шаги") + "\n")
	for i, s := range pl.Steps {
		b.WriteString(fmt.Sprintf(" %s %d. %s", ui.StatusGlyph(string(s.Status)), i+1, s.Step.Name))
		switch s.Status {
		case playbook.StatusSkipped:
			b.WriteString(ui.Faint.Render("  — " + s.Reason))
		case playbook.StatusSimulate:
			b.WriteString(ui.Accent.Render("  — симулировано, см. diff"))
		case playbook.StatusListed:
			b.WriteString(ui.Faint.Render("  — будет выполнено при применении"))
		case playbook.StatusFailed:
			b.WriteString(ui.Danger.Render("  — " + s.Err.Error()))
		}
		b.WriteString("\n")
		if s.Command != "" && s.Status != playbook.StatusSkipped {
			for _, ln := range strings.Split(strings.TrimSpace(s.Command), "\n") {
				b.WriteString("      " + ui.Mono.Render("$ "+ln) + "\n")
			}
		}
	}
	if pl.NoChanges {
		b.WriteString("\n" + ui.Good.Render("✔ Изменений нет — сервер уже в нужном состоянии (идемпотентность).") + "\n")
	}
	if len(pl.Diffs) > 0 {
		b.WriteString("\n" + ui.Title.Render("Изменения файлов") + "\n")
		for _, d := range pl.Diffs {
			tag := "изменён"
			if d.Created {
				tag = "будет создан"
			}
			b.WriteString(ui.Accent.Render("── "+d.Path) + " " + ui.Faint.Render(tag) + "\n")
			b.WriteString(colorizeDiff(d.Diff) + "\n")
		}
	}
	return b.String()
}

func colorizeDiff(d string) string {
	lines := strings.Split(strings.TrimRight(d, "\n"), "\n")
	for i, ln := range lines {
		switch {
		case strings.HasPrefix(ln, "+++") || strings.HasPrefix(ln, "---"):
			lines[i] = ui.Faint.Render(ln)
		case strings.HasPrefix(ln, "@@"):
			lines[i] = ui.Mono.Render(ln)
		case strings.HasPrefix(ln, "+"):
			lines[i] = ui.Good.Render(ln)
		case strings.HasPrefix(ln, "-"):
			lines[i] = ui.Danger.Render(ln)
		default:
			lines[i] = ui.Subtitle.Render(ln)
		}
	}
	return strings.Join(lines, "\n")
}

func (v *playbookView) renderProgress() string {
	var b strings.Builder
	for _, ev := range v.events {
		switch ev.Kind {
		case "step_start":
			b.WriteString(ui.StatusGlyph("running") + " " + ev.Text + "\n")
		case "step_done":
			b.WriteString(ui.StatusGlyph(string(ev.Status)) + " " + ev.Text + "\n")
		case "step_skip":
			b.WriteString(ui.StatusGlyph("skipped") + " " + ev.Step + ui.Faint.Render("  — "+ev.Text) + "\n")
		case "watchdog":
			b.WriteString(ui.Warn.Render("⏱ "+ev.Text) + "\n")
		case "rollback":
			b.WriteString(ui.Danger.Render("↶ "+ev.Text) + "\n")
		case "warn":
			b.WriteString(ui.Warn.Render("▲ "+ev.Text) + "\n")
		default:
			b.WriteString(ui.Faint.Render("· "+ev.Text) + "\n")
		}
	}
	if v.run != nil && v.stage != pbApplying {
		b.WriteString("\n" + ui.Faint.Render(fmt.Sprintf("run %s · бэкап и rollback.sh в %s", v.run.ID, v.run.Dir)) + "\n")
	}
	return b.String()
}
