package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bastion/internal/ui"
)

// dialog is a modal rendered over the current screen.
type dialog struct {
	kind    promptKind
	title   string
	body    string
	danger  bool
	inputs  []textinput.Model
	labels  []string
	focus   int
	reply   chan promptReply
	onDone  func(ok bool, answers []string) tea.Cmd // for internal dialogs (no reply chan)
	yesText string
	noText  string
}

func newDialogFromPrompt(m promptMsg) *dialog {
	d := &dialog{kind: m.kind, title: m.title, body: m.body, reply: m.reply, danger: m.danger, yesText: "Да", noText: "Нет"}
	switch m.kind {
	case promptSecret:
		ti := textinput.New()
		ti.EchoMode = textinput.EchoPassword
		ti.EchoCharacter = '•'
		ti.Prompt = "› "
		ti.Focus()
		d.inputs = []textinput.Model{ti}
		d.labels = []string{""}
	case promptChallenge:
		for i, q := range m.questions {
			ti := textinput.New()
			ti.Prompt = "› "
			if i < len(m.echos) && !m.echos[i] {
				ti.EchoMode = textinput.EchoPassword
				ti.EchoCharacter = '•'
			}
			if i == 0 {
				ti.Focus()
			}
			d.inputs = append(d.inputs, ti)
			d.labels = append(d.labels, strings.TrimSpace(q))
		}
	case promptConfirm:
		d.yesText, d.noText = "Доверять", "Отмена"
	}
	return d
}

// confirmDialog builds an internal yes/no dialog.
func confirmDialog(title, body string, danger bool, yes, no string, onDone func(ok bool, answers []string) tea.Cmd) *dialog {
	return &dialog{kind: promptConfirm, title: title, body: body, danger: danger, yesText: yes, noText: no, onDone: onDone}
}

// inputDialog builds an internal single-field dialog.
func inputDialog(title, body, placeholder string, secret bool, onDone func(ok bool, answers []string) tea.Cmd) *dialog {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.Placeholder = placeholder
	if secret {
		ti.EchoMode = textinput.EchoPassword
		ti.EchoCharacter = '•'
	}
	ti.Focus()
	return &dialog{kind: promptSecret, title: title, body: body, inputs: []textinput.Model{ti}, labels: []string{""}, onDone: onDone}
}

func (d *dialog) finish(ok bool) tea.Cmd {
	answers := make([]string, len(d.inputs))
	for i := range d.inputs {
		answers[i] = d.inputs[i].Value()
	}
	if d.reply != nil {
		r := promptReply{ok: ok, answers: answers}
		if len(answers) > 0 {
			r.text = answers[0]
		}
		d.reply <- r
		return nil
	}
	if d.onDone != nil {
		return d.onDone(ok, answers)
	}
	return nil
}

func (d *dialog) update(msg tea.Msg) (tea.Cmd, bool) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil, false
	}
	switch key.String() {
	case "esc", "ctrl+c":
		return d.finish(false), true
	case "enter":
		if d.kind == promptConfirm {
			return d.finish(true), true
		}
		if d.focus < len(d.inputs)-1 {
			d.inputs[d.focus].Blur()
			d.focus++
			d.inputs[d.focus].Focus()
			return nil, false
		}
		return d.finish(true), true
	case "tab", "down":
		if len(d.inputs) > 1 {
			d.inputs[d.focus].Blur()
			d.focus = (d.focus + 1) % len(d.inputs)
			d.inputs[d.focus].Focus()
		}
		return nil, false
	case "y", "Y", "д", "Д":
		if d.kind == promptConfirm {
			return d.finish(true), true
		}
	case "n", "N", "н", "Н":
		if d.kind == promptConfirm {
			return d.finish(false), true
		}
	}
	if len(d.inputs) > 0 {
		var cmd tea.Cmd
		d.inputs[d.focus], cmd = d.inputs[d.focus].Update(msg)
		return cmd, false
	}
	return nil, false
}

func (d *dialog) view(width int) string {
	w := width - 10
	if w > 78 {
		w = 78
	}
	if w < 30 {
		w = 30
	}
	var b strings.Builder
	titleStyle := ui.Title
	if d.danger {
		titleStyle = ui.Danger
	}
	b.WriteString(titleStyle.Render(d.title))
	if d.body != "" {
		b.WriteString("\n\n" + lipgloss.NewStyle().Width(w-6).Render(d.body))
	}
	for i, in := range d.inputs {
		b.WriteString("\n\n")
		if d.labels[i] != "" {
			b.WriteString(ui.Subtitle.Render(d.labels[i]) + "\n")
		}
		b.WriteString(in.View())
	}
	b.WriteString("\n\n")
	if d.kind == promptConfirm {
		yes := ui.Badge(d.yesText+" (y)", ui.ColPanel, ui.ColAccent)
		if d.danger {
			yes = ui.Badge(d.yesText+" (y)", ui.ColPanel, ui.ColRose)
		}
		b.WriteString(yes + "  " + ui.Badge(d.noText+" (n/esc)", ui.ColDim, ui.ColPanelAlt))
	} else {
		b.WriteString(ui.KeyHint("enter", "ок", "esc", "отмена"))
	}
	style := ui.Dialog
	if d.danger {
		style = ui.DialogDanger
	}
	return style.Width(w).Render(b.String())
}
