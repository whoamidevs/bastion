package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bastion/internal/security"
	"bastion/internal/ui"
)

func (a *App) updateSecurity(s *session, key tea.KeyMsg) tea.Cmd {
	switch key.String() {
	case "s":
		if s.client == nil {
			a.setStatus("Нет соединения")
			return nil
		}
		a.setStatus("Проверка безопасности…")
		return a.assess(s)
	case "j", "down":
		if a.card.secCursor < len(s.findings)-1 {
			a.card.secCursor++
		}
	case "k", "up":
		if a.card.secCursor > 0 {
			a.card.secCursor--
		}
	case "g":
		a.card.secCursor = 0
	case "G":
		a.card.secCursor = max(0, len(s.findings)-1)
	case "f", "enter":
		if a.card.secCursor < len(s.findings) {
			f := s.findings[a.card.secCursor]
			if f.Check.Fix == "" {
				a.setStatus("Для этой проверки нет плейбука: " + f.Check.Advice)
				return nil
			}
			if _, ok := a.deps.Catalog.Get(f.Check.Fix); !ok {
				a.setStatus("Плейбук " + f.Check.Fix + " ещё не входит в каталог: " + f.Check.Advice)
				return nil
			}
			a.card.tab = tabPlaybooks
			a.pb = newPlaybookView(a, s)
			a.pb.resize(a.contentWidth(), a.contentHeight())
			a.pb.selectID(f.Check.Fix)
			return a.pb.startPlan()
		}
	}
	return nil
}

func (a *App) viewSecurity(s *session, w, h int) string {
	if s.client == nil || (s.findings == nil && s.state != "online") {
		if v, wait := a.waiting(s, w, h); wait && s.snap == nil {
			return v
		}
	}
	if s.findings == nil {
		msg := a.spin.View() + " Собираю данные для проверки безопасности…"
		if !s.assessing {
			msg = ui.Subtitle.Render("Проверка ещё не выполнялась.") + "  " + ui.KeyHint("s", "запустить")
		}
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, msg)
	}
	leftW := 36
	if a.narrow() {
		leftW = w - 4
	}
	// Left: ring + categories + top priorities
	var l strings.Builder
	l.WriteString(ui.ScoreRing(s.score.Total, leftW-4) + "\n")
	l.WriteString(lipgloss.NewStyle().Width(leftW-4).Align(lipgloss.Center).Render(ui.Subtitle.Render(s.score.Label())) + "\n\n")
	cats := security.Categories
	for _, c := range cats {
		v, ok := s.score.ByCategory[c]
		if !ok {
			continue
		}
		l.WriteString(fmt.Sprintf("%s %s %s\n", ui.Label.Width(13).Render(ui.Truncate(c.Title(), 13)), ui.Gauge(float64(v)/100, leftW-25, ui.ScoreColor(v)), lipgloss.NewStyle().Foreground(ui.ScoreColor(v)).Render(fmt.Sprintf("%3d", v))))
	}
	l.WriteString("\n" + ui.Faint.Render(fmt.Sprintf("%d ✔  %d ✖  %d ▲  %d ?  · %s", s.score.Passed, s.score.Failed, s.score.Warned, s.score.Unknown, s.assessed.Format("15:04:05"))) + "\n")
	prio := security.Prioritized(s.findings)
	if len(prio) > 0 {
		l.WriteString("\n" + ui.Title.Render("Сделать первым") + "\n")
		for i, f := range prio {
			l.WriteString(fmt.Sprintf(" %d. %s\n", i+1, ui.Truncate(f.Check.Title, leftW-8)))
		}
	}
	if s.assessing {
		l.WriteString("\n" + a.spin.View() + " обновляю…")
	}

	// Right: findings list with cursor + detail of selected
	var r strings.Builder
	rightW := w - leftW - 4
	listH := h - 12
	if listH < 5 {
		listH = 5
	}
	start := 0
	if a.card.secCursor >= listH {
		start = a.card.secCursor - listH + 1
	}
	for i := start; i < len(s.findings) && i-start < listH; i++ {
		f := s.findings[i]
		line := fmt.Sprintf("%s %s %s", ui.StatusGlyph(string(f.Status)), ui.SeverityBadge(string(f.Check.Severity)), ui.Truncate(f.Check.Title, rightW-28))
		fix := ""
		if f.Check.Fix != "" && (f.Status == security.StatusFail || f.Status == security.StatusWarn) {
			fix = ui.Accent.Render(" ⚒")
		}
		gap := rightW - lipgloss.Width(line) - lipgloss.Width(fix) - 2
		if gap < 0 {
			gap = 0
		}
		line += strings.Repeat(" ", gap) + fix
		if i == a.card.secCursor {
			line = ui.Selected.Width(rightW - 2).Render(line)
		}
		r.WriteString(line + "\n")
	}
	if len(s.findings) > listH {
		r.WriteString(ui.Faint.Render(fmt.Sprintf("  %d/%d", a.card.secCursor+1, len(s.findings))) + "\n")
	}
	r.WriteString(ui.Divider(rightW-2) + "\n")
	if a.card.secCursor < len(s.findings) {
		f := s.findings[a.card.secCursor]
		r.WriteString(ui.Title.Render(f.Check.Title) + "  " + ui.Faint.Render(f.Check.ID) + "\n")
		kv := func(k, v string) {
			if v == "" {
				return
			}
			r.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, ui.Label.Render(k), lipgloss.NewStyle().Width(rightW-20).Render(v)) + "\n")
		}
		kv("Что видим", f.Evidence)
		kv("Подробнее", f.Detail)
		kv("Что сделать", f.Check.Advice)
		if f.Check.Fix != "" {
			r.WriteString(ui.Label.Render("Плейбук") + ui.Accent.Render(f.Check.Fix) + ui.Faint.Render("  — f: открыть план") + "\n")
		}
	}
	if a.narrow() {
		return ui.Panel.Width(w - 2).Height(h - 2).Render(l.String() + "\n" + r.String())
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, ui.Panel.Width(leftW).Height(h-2).Render(l.String()), ui.Panel.Width(w-leftW-2).Height(h-2).Render(r.String()))
}
