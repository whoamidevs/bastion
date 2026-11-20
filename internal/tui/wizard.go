package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshx"
	"bastion/internal/transport"
	"bastion/internal/ui"
)

// wizardModel is the add/edit server form with an integrated route test.
type wizardModel struct {
	app     *App
	editing *inventory.Server
	fields  []textinput.Model
	focus   int
	auth    int // 0 agent, 1 key file, 2 password/2FA, 3 key+password
	routes  []inventory.Route
	routeIx int
	steps   []transport.Step
	testing bool
	err     string
	saved   bool
}

const (
	fName = iota
	fHost
	fPort
	fUser
	fKey
	fGroup
	fTags
	fNotes
	fCount
)

var fieldLabels = [fCount]string{"Имя", "Хост / .onion", "Порт", "Пользователь", "Файл ключа", "Группа", "Теги (через запятую)", "Заметки"}
var authNames = []string{"ssh-agent", "файл ключа", "пароль / 2FA", "ключ + пароль"}

type (
	wizardResultMsg struct {
		server inventory.Server
		err    error
	}
	diagMsg struct {
		steps []transport.Step
	}
)

func newWizard(a *App, edit *inventory.Server) *wizardModel {
	w := &wizardModel{app: a, editing: edit, routes: a.deps.Store.Routes()}
	for i := 0; i < fCount; i++ {
		ti := textinput.New()
		ti.Prompt = ""
		ti.CharLimit = 200
		ti.Width = 40
		w.fields = append(w.fields, ti)
	}
	w.fields[fPort].SetValue("22")
	w.fields[fUser].SetValue("root")
	w.fields[fKey].Placeholder = "~/.ssh/id_ed25519"
	w.fields[fHost].Placeholder = "203.0.113.10 или xyz.onion"
	w.fields[fName].Placeholder = "prod-web-1"
	if edit != nil {
		w.fields[fName].SetValue(edit.Name)
		w.fields[fHost].SetValue(edit.Host)
		w.fields[fPort].SetValue(strconv.Itoa(edit.Port))
		w.fields[fUser].SetValue(edit.User)
		w.fields[fKey].SetValue(edit.KeyFile)
		w.fields[fGroup].SetValue(edit.Group)
		w.fields[fTags].SetValue(strings.Join(edit.Tags, ", "))
		w.fields[fNotes].SetValue(edit.Notes)
		switch {
		case edit.KeyFile != "" && edit.AskPassword:
			w.auth = 3
		case edit.KeyFile != "":
			w.auth = 1
		case edit.AskPassword:
			w.auth = 2
		}
		for i, r := range w.routes {
			if r.Name == edit.Route || (edit.Route == "" && r.Name == "direct") {
				w.routeIx = i
			}
		}
	}
	w.fields[0].Focus()
	return w
}

func (w *wizardModel) init() tea.Cmd { return textinput.Blink }

func (w *wizardModel) build() (inventory.Server, error) {
	sv := inventory.Server{}
	if w.editing != nil {
		sv = *w.editing
	}
	sv.Name = strings.TrimSpace(w.fields[fName].Value())
	sv.Host = strings.TrimSpace(w.fields[fHost].Value())
	sv.User = strings.TrimSpace(w.fields[fUser].Value())
	port, err := strconv.Atoi(strings.TrimSpace(w.fields[fPort].Value()))
	if err != nil || port <= 0 || port > 65535 {
		return sv, fmt.Errorf("порт должен быть числом 1–65535")
	}
	sv.Port = port
	if sv.Name == "" {
		sv.Name = sv.Host
	}
	if sv.Host == "" || sv.User == "" {
		return sv, fmt.Errorf("хост и пользователь обязательны")
	}
	sv.KeyFile, sv.UseAgent, sv.AskPassword = "", false, false
	switch w.auth {
	case 0:
		sv.UseAgent = true
	case 1:
		sv.KeyFile = strings.TrimSpace(w.fields[fKey].Value())
		if sv.KeyFile == "" {
			return sv, fmt.Errorf("укажите путь к файлу ключа")
		}
	case 2:
		sv.AskPassword = true
	case 3:
		sv.KeyFile = strings.TrimSpace(w.fields[fKey].Value())
		sv.AskPassword = true
	}
	sv.Group = strings.TrimSpace(w.fields[fGroup].Value())
	sv.Tags = nil
	for _, t := range strings.Split(w.fields[fTags].Value(), ",") {
		if t = strings.TrimSpace(t); t != "" {
			sv.Tags = append(sv.Tags, t)
		}
	}
	sv.Notes = strings.TrimSpace(w.fields[fNotes].Value())
	rt := w.routes[w.routeIx]
	sv.Route = rt.Name
	if rt.Name == "direct" {
		sv.Route = ""
	}
	if sv.IsOnion() && !rt.UsesTor() {
		return sv, fmt.Errorf(".onion-адрес требует маршрут через Tor")
	}
	return sv, nil
}

func (w *wizardModel) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case diagMsg:
		w.testing = false
		w.steps = m.steps
		return nil
	case tea.KeyMsg:
		switch m.String() {
		case "esc":
			w.app.screen = screenList
			w.app.wizard = nil
			return nil
		case "tab", "down":
			w.move(1)
			return nil
		case "shift+tab", "up":
			w.move(-1)
			return nil
		case "left", "right":
			delta := 1
			if m.String() == "left" {
				delta = -1
			}
			switch w.focus {
			case fCount: // auth selector
				w.auth = (w.auth + delta + len(authNames)) % len(authNames)
				return nil
			case fCount + 1: // route selector
				w.routeIx = (w.routeIx + delta + len(w.routes)) % len(w.routes)
				return nil
			}
		case "enter":
			if w.focus < fCount {
				w.move(1)
				return nil
			}
			if w.focus == fCount+2 { // test
				return w.test()
			}
			if w.focus == fCount+3 { // save
				return w.save()
			}
			w.move(1)
			return nil
		case "ctrl+t":
			return w.test()
		case "ctrl+s":
			return w.save()
		}
	}
	if w.focus < fCount {
		var cmd tea.Cmd
		w.fields[w.focus], cmd = w.fields[w.focus].Update(msg)
		return cmd
	}
	return nil
}

func (w *wizardModel) move(d int) {
	if w.focus < fCount {
		w.fields[w.focus].Blur()
	}
	n := fCount + 4 // fields + auth + route + test + save
	w.focus = (w.focus + d + n) % n
	// skip key field when auth doesn't use it
	if w.focus == fKey && w.auth != 1 && w.auth != 3 {
		w.focus = (w.focus + d + n) % n
	}
	if w.focus < fCount {
		w.fields[w.focus].Focus()
	}
}

func (w *wizardModel) test() tea.Cmd {
	sv, err := w.build()
	if err != nil {
		w.err = err.Error()
		return nil
	}
	w.err, w.steps, w.testing = "", nil, true
	rt := w.routes[w.routeIx]
	a := w.app
	if sv.ID == "" {
		sv.ID = "probe"
	}
	cfg := sshx.Config{Route: rt, TorSocks: a.deps.Settings.TorSocks, TorOnly: a.deps.Settings.TorOnly, Timeout: a.deps.Settings.ConnectTimeout, KnownHosts: a.deps.HostKeys, Prompter: a.prompter()}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		return diagMsg{steps: sshx.Diagnose(ctx, sv, cfg)}
	}
}

func (w *wizardModel) save() tea.Cmd {
	sv, err := w.build()
	if err != nil {
		w.err = err.Error()
		return nil
	}
	return func() tea.Msg {
		saved, err := w.app.deps.Store.Upsert(sv)
		return wizardResultMsg{server: saved, err: err}
	}
}

func (a *App) onWizardResult(m wizardResultMsg) tea.Cmd {
	if m.err != nil {
		if a.wizard != nil {
			a.wizard.err = m.err.Error()
		}
		return nil
	}
	_ = a.deps.Journal.Append(journal.Entry{Server: m.server.Name, ServerID: m.server.ID, Event: "save", Detail: m.server.User + "@" + m.server.Address() + " route=" + firstNonEmpty(m.server.Route, "direct")})
	delete(a.sessions, m.server.ID) // route/auth may have changed
	a.servers = a.deps.Store.Servers()
	for i, s := range a.visibleServers() {
		if s.ID == m.server.ID {
			a.cursor = i
		}
	}
	a.screen = screenList
	a.wizard = nil
	a.setStatus("Сохранено: " + m.server.Name)
	return nil
}

func (w *wizardModel) view(width, height int) string {
	title := "Новый сервер"
	if w.editing != nil {
		title = "Изменить сервер"
	}
	var b strings.Builder
	b.WriteString(ui.Title.Render(title) + "\n\n")
	row := func(i int, label, val string, hint string) {
		lab := ui.Label.Width(22).Render(label)
		if i == w.focus {
			lab = lipgloss.NewStyle().Foreground(ui.ColAccent).Bold(true).Width(22).Render("▸ " + label)
		}
		b.WriteString(lab + val)
		if hint != "" {
			b.WriteString("  " + ui.Faint.Render(hint))
		}
		b.WriteString("\n")
	}
	for i := 0; i < fCount; i++ {
		if i == fKey && w.auth != 1 && w.auth != 3 {
			continue
		}
		row(i, fieldLabels[i], w.fields[i].View(), "")
	}
	b.WriteString("\n")
	row(fCount, "Аутентификация", ui.Badge("‹ "+authNames[w.auth]+" ›", ui.ColAccent, ui.ColAccentLo), "←/→")
	rt := w.routes[w.routeIx]
	row(fCount+1, "Маршрут", ui.RouteBadge(rt.Kind())+" "+ui.Subtitle.Render(rt.String()), "←/→  (новые маршруты: bastion route add)")
	b.WriteString("\n")
	testBtn := ui.Badge("Проверить соединение", ui.ColText, ui.ColPanelAlt)
	saveBtn := ui.Badge("Сохранить", ui.ColText, ui.ColPanelAlt)
	if w.focus == fCount+2 {
		testBtn = ui.Badge("Проверить соединение", ui.ColPanel, ui.ColAccent)
	}
	if w.focus == fCount+3 {
		saveBtn = ui.Badge("Сохранить", ui.ColPanel, ui.ColAccent)
	}
	b.WriteString(strings.Repeat(" ", 22) + testBtn + "  " + saveBtn + "   " + ui.Faint.Render("ctrl+t / ctrl+s") + "\n")
	if w.err != "" {
		b.WriteString("\n" + ui.Danger.Render("✖ "+w.err) + "\n")
	}
	if w.testing {
		b.WriteString("\n" + w.app.spin.View() + " Диагностика маршрута… (при первом подключении появится вопрос про отпечаток ключа)\n")
	}
	if len(w.steps) > 0 {
		b.WriteString("\n" + ui.Subtitle.Render("Диагностика маршрута") + "\n")
		b.WriteString(renderSteps(w.steps, width-30))
	}
	left := ui.PanelActive.Width(min(width-2, 96)).Render(b.String())
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Top, left)
}

// renderSteps draws the diagnostics list with timings and hints.
func renderSteps(steps []transport.Step, width int) string {
	var b strings.Builder
	for _, s := range steps {
		glyph := ui.StatusGlyph("ok")
		switch {
		case s.Skipped:
			glyph = ui.StatusGlyph("skipped")
		case s.Err != nil:
			glyph = ui.StatusGlyph("fail")
		case !s.OK:
			glyph = ui.StatusGlyph("pending")
		}
		took := ""
		if s.Took > 0 {
			took = ui.Faint.Render(fmt.Sprintf(" %dms", s.Took.Milliseconds()))
		}
		b.WriteString("  " + glyph + " " + s.Name + took + "\n")
		if s.Err != nil {
			b.WriteString("      " + ui.Danger.Render(ui.Truncate(s.Err.Error(), width)) + "\n")
		}
		if s.Detail != "" {
			b.WriteString("      " + ui.Subtitle.Render(ui.Truncate(s.Detail, width)) + "\n")
		}
	}
	return b.String()
}
