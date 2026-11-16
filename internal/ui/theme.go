// Package ui is Bastion's visual language: palette, typography helpers and
// small widgets (badges, gauges, sparklines) shared by every TUI screen.
package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Palette "obsidian": cool dark neutrals, one luminous teal accent, violet for
// anonymity (Tor), amber for caution, rose for danger, mint for success.
var (
	ColText     = lipgloss.AdaptiveColor{Light: "#1F2430", Dark: "#E6E9EF"}
	ColDim      = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#8B93A5"}
	ColFaint    = lipgloss.AdaptiveColor{Light: "#A1A7B5", Dark: "#4B5160"}
	ColBorder   = lipgloss.AdaptiveColor{Light: "#D5D9E2", Dark: "#2E3340"}
	ColBorderHi = lipgloss.AdaptiveColor{Light: "#2DD4BF", Dark: "#2DD4BF"}
	ColPanel    = lipgloss.AdaptiveColor{Light: "#F5F6F9", Dark: "#161922"}
	ColPanelAlt = lipgloss.AdaptiveColor{Light: "#ECEEF3", Dark: "#1C2030"}
	ColAccent   = lipgloss.AdaptiveColor{Light: "#0D9488", Dark: "#5EEAD4"}
	ColAccentLo = lipgloss.AdaptiveColor{Light: "#99F6E4", Dark: "#134E4A"}
	ColViolet   = lipgloss.AdaptiveColor{Light: "#7C3AED", Dark: "#C4B5FD"}
	ColVioletLo = lipgloss.AdaptiveColor{Light: "#EDE9FE", Dark: "#2E1065"}
	ColAmber    = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	ColAmberLo  = lipgloss.AdaptiveColor{Light: "#FEF3C7", Dark: "#3F2E05"}
	ColRose     = lipgloss.AdaptiveColor{Light: "#BE123C", Dark: "#FB7185"}
	ColRoseLo   = lipgloss.AdaptiveColor{Light: "#FFE4E6", Dark: "#4C0519"}
	ColMint     = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}
	ColMintLo   = lipgloss.AdaptiveColor{Light: "#DCFCE7", Dark: "#052E16"}
	ColSky      = lipgloss.AdaptiveColor{Light: "#0369A1", Dark: "#7DD3FC"}
)

// Typography
var (
	Title    = lipgloss.NewStyle().Bold(true).Foreground(ColText)
	Subtitle = lipgloss.NewStyle().Foreground(ColDim)
	Faint    = lipgloss.NewStyle().Foreground(ColFaint)
	Accent   = lipgloss.NewStyle().Foreground(ColAccent)
	Bold     = lipgloss.NewStyle().Bold(true)
	Danger   = lipgloss.NewStyle().Foreground(ColRose).Bold(true)
	Warn     = lipgloss.NewStyle().Foreground(ColAmber)
	Good     = lipgloss.NewStyle().Foreground(ColMint)
	Key      = lipgloss.NewStyle().Foreground(ColAccent).Bold(true)
	KeyDesc  = lipgloss.NewStyle().Foreground(ColDim)
	Mono     = lipgloss.NewStyle().Foreground(ColSky)
	Label    = lipgloss.NewStyle().Foreground(ColDim).Width(16)
)

// Panels
var (
	Panel = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColBorder).
		Padding(0, 1)
	PanelActive = Panel.BorderForeground(ColBorderHi)
	Header      = lipgloss.NewStyle().Background(ColPanelAlt).Foreground(ColText).Padding(0, 1)
	Footer      = lipgloss.NewStyle().Foreground(ColDim).Padding(0, 1)
	Selected    = lipgloss.NewStyle().Background(ColPanelAlt).Foreground(ColText).Bold(true)
	Dialog      = lipgloss.NewStyle().
			Border(lipgloss.ThickBorder()).
			BorderForeground(ColAccent).
			Padding(1, 2)
	DialogDanger = Dialog.BorderForeground(ColRose)
)

// Logo renders the wordmark.
func Logo() string {
	return lipgloss.NewStyle().Foreground(ColAccent).Bold(true).Render("⛨ BASTION")
}

// Badge is a compact pill.
func Badge(text string, fg, bg lipgloss.AdaptiveColor) string {
	return lipgloss.NewStyle().Foreground(fg).Background(bg).Padding(0, 1).Bold(true).Render(text)
}

// RouteBadge colours the transport kind.
func RouteBadge(kind string) string {
	switch kind {
	case "tor":
		return Badge("◉ via Tor", ColViolet, ColVioletLo)
	case "chain":
		return Badge("⛓ chain", ColViolet, ColVioletLo)
	case "proxy":
		return Badge("⇄ proxy", ColSky, ColPanelAlt)
	case "jump":
		return Badge("↷ jump", ColSky, ColPanelAlt)
	default:
		return Badge("→ direct", ColDim, ColPanelAlt)
	}
}

// StatusDot shows online/offline/unknown.
func StatusDot(state string) string {
	switch state {
	case "online":
		return Good.Render("●")
	case "offline":
		return Danger.Render("●")
	case "busy":
		return Warn.Render("◌")
	default:
		return Faint.Render("○")
	}
}

// ScoreColor maps 0..100 to rose→amber→mint.
func ScoreColor(score int) lipgloss.AdaptiveColor {
	switch {
	case score >= 80:
		return ColMint
	case score >= 50:
		return ColAmber
	default:
		return ColRose
	}
}

// ScorePill renders " 82 " coloured by value.
func ScorePill(score int) string {
	if score < 0 {
		return Badge(" — ", ColDim, ColPanelAlt)
	}
	c := ScoreColor(score)
	return lipgloss.NewStyle().Foreground(ColPanel).Background(c).Bold(true).Padding(0, 1).Render(fmt.Sprintf("%3d", score))
}

// Gauge renders a horizontal bar, width cells, filled by pct (0..1), with a
// gradient from the given colour to a dimmed version of it.
func Gauge(pct float64, width int, col lipgloss.AdaptiveColor) string {
	if width < 3 {
		width = 3
	}
	pct = math.Max(0, math.Min(1, pct))
	filled := int(math.Round(pct * float64(width)))
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(col).Render(strings.Repeat("█", filled)))
	b.WriteString(lipgloss.NewStyle().Foreground(ColFaint).Render(strings.Repeat("░", width-filled)))
	return b.String()
}

// Meter is a labelled gauge: "CPU   ████░░░░  43%".
func Meter(label string, pct float64, width int) string {
	col := ColAccent
	switch {
	case pct >= 0.9:
		col = ColRose
	case pct >= 0.7:
		col = ColAmber
	}
	return fmt.Sprintf("%s %s %s", Label.Width(6).Render(label), Gauge(pct, width, col),
		lipgloss.NewStyle().Foreground(col).Width(5).Align(lipgloss.Right).Render(fmt.Sprintf("%.0f%%", pct*100)))
}

var sparkRunes = []rune("▁▂▃▄▅▆▇█")

// Sparkline renders values as block glyphs scaled to max (auto when max<=0),
// right-aligned into width cells.
func Sparkline(vals []float64, width int, max float64, col lipgloss.AdaptiveColor) string {
	if width <= 0 {
		return ""
	}
	if len(vals) > width {
		vals = vals[len(vals)-width:]
	}
	if max <= 0 {
		for _, v := range vals {
			if v > max {
				max = v
			}
		}
		if max == 0 {
			max = 1
		}
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", width-len(vals)))
	for _, v := range vals {
		i := int(math.Round(v / max * float64(len(sparkRunes)-1)))
		if i < 0 {
			i = 0
		}
		if i >= len(sparkRunes) {
			i = len(sparkRunes) - 1
		}
		b.WriteRune(sparkRunes[i])
	}
	return lipgloss.NewStyle().Foreground(col).Render(b.String())
}

// ScoreRing draws a big-number score block with a semicircular arc made of
// block glyphs — the "кольцо" from the spec, sized for a terminal.
func ScoreRing(score int, width int) string {
	if width < 20 {
		width = 20
	}
	col := ScoreColor(score)
	num := lipgloss.NewStyle().Foreground(col).Bold(true).Render(fmt.Sprintf("%d", score))
	label := Subtitle.Render("security score")
	arcW := width - 4
	filled := int(math.Round(float64(score) / 100 * float64(arcW)))
	top := lipgloss.NewStyle().Foreground(col).Render(strings.Repeat("▀", filled)) +
		lipgloss.NewStyle().Foreground(ColFaint).Render(strings.Repeat("▀", arcW-filled))
	bottom := lipgloss.NewStyle().Foreground(col).Render(strings.Repeat("▄", filled)) +
		lipgloss.NewStyle().Foreground(ColFaint).Render(strings.Repeat("▄", arcW-filled))
	inner := lipgloss.NewStyle().Width(arcW).Align(lipgloss.Center).Render(num + "  " + Faint.Render("/100") + "\n" + label)
	return lipgloss.JoinVertical(lipgloss.Center, top, inner, bottom)
}

// SeverityBadge colours critical/high/medium/low/info.
func SeverityBadge(sev string) string {
	switch sev {
	case "critical":
		return Badge("CRIT", ColPanel, ColRose)
	case "high":
		return Badge("HIGH", ColRose, ColRoseLo)
	case "medium":
		return Badge("MED ", ColAmber, ColAmberLo)
	case "low":
		return Badge("LOW ", ColSky, ColPanelAlt)
	default:
		return Badge("INFO", ColDim, ColPanelAlt)
	}
}

// StatusGlyph for findings and steps.
func StatusGlyph(status string) string {
	switch status {
	case "pass", "applied", "ok":
		return Good.Render("✔")
	case "fail", "failed":
		return Danger.Render("✖")
	case "warn":
		return Warn.Render("▲")
	case "skipped":
		return Faint.Render("↷")
	case "pending", "listed":
		return Faint.Render("○")
	case "simulated":
		return Accent.Render("◐")
	case "running":
		return Accent.Render("◍")
	default:
		return Faint.Render("·")
	}
}

// KeyHint renders "k description" pairs for the footer.
func KeyHint(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, Key.Render(pairs[i])+" "+KeyDesc.Render(pairs[i+1]))
	}
	return strings.Join(parts, Faint.Render("  ·  "))
}

// Truncate shortens s to width with an ellipsis.
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	r := []rune(s)
	if width <= 1 {
		return string(r[:width])
	}
	for len(r) > 0 && lipgloss.Width(string(r)) > width-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// Pad right-pads to width.
func Pad(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

// Divider draws a horizontal rule.
func Divider(width int) string {
	return Faint.Render(strings.Repeat("─", width))
}

// Tabs renders a tab strip; active index highlighted with an underline accent.
func Tabs(names []string, active int, width int) string {
	var parts []string
	for i, n := range names {
		if i == active {
			parts = append(parts, lipgloss.NewStyle().Foreground(ColAccent).Bold(true).Underline(true).Render(n))
		} else {
			parts = append(parts, Subtitle.Render(n))
		}
	}
	line := strings.Join(parts, Faint.Render("  │  "))
	return lipgloss.NewStyle().Width(width).Render(line)
}
