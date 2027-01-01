// Package report renders a security assessment as Markdown and JSON
// (TЗ FR-9.3, acceptance criterion 11: score, findings, date, playbook
// versions) and saves both next to each other with 0600 permissions.
//
// Nothing here echoes raw collector output: only the evaluated findings
// (title, evidence, advice) reach the files, so no secret can leak through.
package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/security"
)

// Report is everything a rendered report needs.
type Report struct {
	GeneratedAt      time.Time
	Server           inventory.Server
	Env              *inventory.Environment
	Route            string // human-readable route (inventory.Route.String())
	Findings         []security.Finding
	Score            security.Score
	PlaybookVersions map[string]string // playbook id → version
	BastionVersion   string

	// Optional extras used by the PDF report only (Markdown/JSON ignore them).
	// History is past assessments, oldest first; the PDF chart adds the current
	// score at GeneratedAt unless the last point is already within a minute of it.
	History []ScorePoint
	// Changes are recent changes made through Bastion, newest first.
	Changes []ChangeLine
}

// SchemaVersion is bumped whenever the JSON layout changes incompatibly.
const SchemaVersion = 1

// Document is the machine-readable JSON shape of a Report (snake_case keys).
// Server and environment are reduced to non-sensitive connection metadata.
type Document struct {
	SchemaVersion    int                `json:"schema_version"`
	BastionVersion   string             `json:"bastion_version"`
	GeneratedAt      time.Time          `json:"generated_at"`
	Server           ServerInfo         `json:"server"`
	Environment      *EnvInfo           `json:"environment,omitempty"`
	Route            string             `json:"route"`
	Score            security.Score     `json:"score"`
	Priority         []string           `json:"priority"` // check ids, "do this first" order
	Findings         []security.Finding `json:"findings"`
	PlaybookVersions map[string]string  `json:"playbook_versions"`
}

// ServerInfo is the subset of inventory.Server that goes into reports.
type ServerInfo struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Host  string   `json:"host"`
	Port  int      `json:"port"`
	User  string   `json:"user"`
	Route string   `json:"route,omitempty"`
	Group string   `json:"group,omitempty"`
	Tags  []string `json:"tags,omitempty"`
}

// EnvInfo mirrors inventory.Environment with snake_case JSON keys.
type EnvInfo struct {
	Distro     string `json:"distro"`
	Version    string `json:"version"`
	PrettyName string `json:"pretty_name"`
	Kernel     string `json:"kernel"`
	Arch       string `json:"arch"`
	PkgManager string `json:"pkg_manager"`
	Init       string `json:"init"`
	Firewall   string `json:"firewall"`
	Fail2ban   bool   `json:"fail2ban"`
	Docker     bool   `json:"docker"`
	SSHPort    int    `json:"ssh_port"`
	IsRoot     bool   `json:"is_root"`
	Sudo       bool   `json:"sudo"`
}

// ToDocument converts a Report into its JSON document.
func ToDocument(r Report) Document {
	d := Document{
		SchemaVersion:  SchemaVersion,
		BastionVersion: r.BastionVersion,
		GeneratedAt:    r.GeneratedAt.UTC().Truncate(time.Second),
		Server: ServerInfo{
			ID: r.Server.ID, Name: r.Server.Name, Host: r.Server.Host, Port: r.Server.Port,
			User: r.Server.User, Route: r.Server.Route, Group: r.Server.Group, Tags: r.Server.Tags,
		},
		Route:            r.Route,
		Score:            r.Score,
		Findings:         r.Findings,
		PlaybookVersions: r.PlaybookVersions,
	}
	if d.Findings == nil {
		d.Findings = []security.Finding{}
	}
	if d.PlaybookVersions == nil {
		d.PlaybookVersions = map[string]string{}
	}
	if d.Score.ByCategory == nil {
		d.Score.ByCategory = map[security.Category]int{}
	}
	d.Priority = []string{}
	for _, f := range security.Prioritized(r.Findings) {
		d.Priority = append(d.Priority, f.Check.ID)
	}
	if e := r.Env; e != nil {
		d.Environment = &EnvInfo{
			Distro: e.Distro, Version: e.Version, PrettyName: e.PrettyName, Kernel: e.Kernel, Arch: e.Arch,
			PkgManager: e.PkgManager, Init: e.Init, Firewall: e.Firewall, Fail2ban: e.Fail2ban,
			Docker: e.Docker, SSHPort: e.SSHPort, IsRoot: e.IsRoot, Sudo: e.Sudo,
		}
	}
	return d
}

// FromDocument rebuilds a Report from a parsed Document (connection metadata only).
func FromDocument(d Document) Report {
	r := Report{
		GeneratedAt: d.GeneratedAt,
		Server: inventory.Server{
			ID: d.Server.ID, Name: d.Server.Name, Host: d.Server.Host, Port: d.Server.Port,
			User: d.Server.User, Route: d.Server.Route, Group: d.Server.Group, Tags: d.Server.Tags,
		},
		Route:            d.Route,
		Findings:         d.Findings,
		Score:            d.Score,
		PlaybookVersions: d.PlaybookVersions,
		BastionVersion:   d.BastionVersion,
	}
	if e := d.Environment; e != nil {
		r.Env = &inventory.Environment{
			Distro: e.Distro, Version: e.Version, PrettyName: e.PrettyName, Kernel: e.Kernel, Arch: e.Arch,
			PkgManager: e.PkgManager, Init: e.Init, Firewall: e.Firewall, Fail2ban: e.Fail2ban,
			Docker: e.Docker, SSHPort: e.SSHPort, IsRoot: e.IsRoot, Sudo: e.Sudo,
		}
	}
	return r
}

// JSON renders the report as indented, stable JSON (map keys sorted by encoding/json).
func JSON(r Report) ([]byte, error) {
	b, err := json.MarshalIndent(ToDocument(r), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("report: marshal: %w", err)
	}
	return append(b, '\n'), nil
}

// ParseJSON reads a report written by JSON.
func ParseJSON(b []byte) (Report, error) {
	var d Document
	if err := json.Unmarshal(b, &d); err != nil {
		return Report{}, fmt.Errorf("report: parse: %w", err)
	}
	if d.SchemaVersion > SchemaVersion {
		return Report{}, fmt.Errorf("report: schema version %d is newer than supported %d", d.SchemaVersion, SchemaVersion)
	}
	return FromDocument(d), nil
}

// Markdown renders the human-readable Russian report.
func Markdown(r Report) string {
	var b strings.Builder
	name := r.Server.Name
	if name == "" {
		name = r.Server.Host
	}
	fmt.Fprintf(&b, "# Отчёт по безопасности: %s\n\n", esc(name))

	// Meta table.
	b.WriteString("| Параметр | Значение |\n|---|---|\n")
	row(&b, "Сервер", name)
	host := r.Server.Address()
	if r.Server.User != "" {
		host = r.Server.User + "@" + host
	}
	row(&b, "Хост", host)
	route := r.Route
	if route == "" {
		route = "direct"
	}
	row(&b, "Маршрут", route)
	if e := r.Env; e != nil {
		os := e.PrettyName
		if os == "" {
			os = strings.TrimSpace(e.Distro + " " + e.Version)
		}
		if e.Kernel != "" {
			os += " (ядро " + e.Kernel + ")"
		}
		row(&b, "ОС", os)
	}
	ts := r.GeneratedAt
	if ts.IsZero() {
		ts = time.Now()
	}
	row(&b, "Дата", ts.UTC().Format("2006-01-02 15:04 UTC"))
	if r.BastionVersion != "" {
		row(&b, "Bastion Terminal", r.BastionVersion)
	}
	b.WriteString("\n")

	// Score.
	s := r.Score
	fmt.Fprintf(&b, "## Оценка\n\n**%s %d/100** — %s\n\n", bar(s.Total), s.Total, s.Label())
	fmt.Fprintf(&b, "Пройдено: %d · Провалено: %d · Предупреждений: %d · Не проверено: %d · Информация: %d\n\n",
		s.Passed, s.Failed, s.Warned, s.Unknown, s.Info)
	b.WriteString("| Категория | Оценка | Провалено | Предупреждений |\n|---|---|---|---|\n")
	for _, c := range categoriesOf(r) {
		fails, warns := 0, 0
		for _, f := range r.Findings {
			if f.Check.Category != c {
				continue
			}
			switch f.Status {
			case security.StatusFail:
				fails++
			case security.StatusWarn:
				warns++
			}
		}
		v, ok := s.ByCategory[c]
		val := "—"
		if ok {
			val = fmt.Sprintf("%s %d", bar(v), v)
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d |\n", esc(c.Title()), val, fails, warns)
	}
	b.WriteString("\n")

	// Priorities.
	b.WriteString("## Сделать первым\n\n")
	top := security.Prioritized(r.Findings)
	if len(top) == 0 {
		b.WriteString("Критичных проблем не найдено.\n\n")
	} else {
		for i, f := range top {
			fmt.Fprintf(&b, "%d. **%s** (%s, −%d) — %s", i+1, esc(f.Check.Title), f.Check.Severity.Title(), f.Deduction(), esc(f.Check.Advice))
			if f.Check.Fix != "" {
				fmt.Fprintf(&b, " Плейбук: `%s`.", f.Check.Fix)
			}
			b.WriteString("\n")
			if e := f.Check.Explain; e.Why != "" {
				fmt.Fprintf(&b, "   Простыми словами: %s %s\n", esc(e.Why), esc(e.How))
			}
		}
		b.WriteString("\n")
	}

	// Findings grouped by status.
	b.WriteString("## Все проверки\n\n")
	groups := []struct {
		status security.Status
		title  string
	}{
		{security.StatusFail, "Провалено"},
		{security.StatusWarn, "Предупреждения"},
		{security.StatusUnknown, "Не удалось проверить"},
		{security.StatusPass, "Пройдено"},
		{security.StatusInfo, "Информация"},
	}
	sorted := make([]security.Finding, len(r.Findings))
	copy(sorted, r.Findings)
	security.SortFindings(sorted)
	for _, g := range groups {
		var fs []security.Finding
		for _, f := range sorted {
			if f.Status == g.status {
				fs = append(fs, f)
			}
		}
		if len(fs) == 0 {
			continue
		}
		fmt.Fprintf(&b, "### %s (%d)\n\n", g.title, len(fs))
		switch g.status {
		case security.StatusPass:
			b.WriteString("| Проверка | Категория | Что видим |\n|---|---|---|\n")
			for _, f := range fs {
				fmt.Fprintf(&b, "| %s | %s | %s |\n", esc(f.Check.Title), esc(f.Check.Category.Title()), esc(f.Evidence))
			}
		default:
			b.WriteString("| Проверка | Серьёзность | Что видим | Что сделать | Плейбук |\n|---|---|---|---|---|\n")
			for _, f := range fs {
				fix := "—"
				if f.Check.Fix != "" {
					fix = "`" + f.Check.Fix + "`"
				}
				ev := f.Evidence
				if f.Detail != "" {
					ev += " — " + f.Detail
				}
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", esc(f.Check.Title), f.Check.Severity.Title(), esc(ev), esc(f.Check.Advice), fix)
			}
		}
		b.WriteString("\n")
	}

	// Playbook versions.
	if len(r.PlaybookVersions) > 0 {
		b.WriteString("## Версии плейбуков\n\n| Плейбук | Версия |\n|---|---|\n")
		ids := make([]string, 0, len(r.PlaybookVersions))
		for id := range r.PlaybookVersions {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Fprintf(&b, "| `%s` | %s |\n", esc(id), esc(r.PlaybookVersions[id]))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Save writes <dir>/<server>-<YYYYMMDD-HHMMSS>.md and .json with 0600 permissions.
func Save(dir string, r Report) (mdPath, jsonPath string, err error) {
	if dir == "" {
		return "", "", errors.New("report: empty directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("report: mkdir: %w", err)
	}
	ts := r.GeneratedAt
	if ts.IsZero() {
		ts = time.Now()
		r.GeneratedAt = ts
	}
	stem := filepath.Join(dir, fileStem(r))
	mdPath, jsonPath = stem+".md", stem+".json"

	js, err := JSON(r)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(mdPath, []byte(Markdown(r)), 0o600); err != nil {
		return "", "", fmt.Errorf("report: write md: %w", err)
	}
	if err := os.WriteFile(jsonPath, js, 0o600); err != nil {
		return "", "", fmt.Errorf("report: write json: %w", err)
	}
	return mdPath, jsonPath, nil
}

// fileStem is "<server>-<YYYYMMDD-HHMMSS>" shared by all saved formats.
func fileStem(r Report) string {
	base := safeName(r.Server.Name)
	if base == "" {
		base = safeName(r.Server.Host)
	}
	if base == "" {
		base = "server"
	}
	return fmt.Sprintf("%s-%s", base, r.GeneratedAt.Format("20060102-150405"))
}

// bar renders a 10-cell textual progress bar.
func bar(v int) string {
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	full := (v + 5) / 10
	return strings.Repeat("█", full) + strings.Repeat("░", 10-full)
}

// esc makes a value safe inside a Markdown table cell.
func esc(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func row(b *strings.Builder, k, v string) {
	fmt.Fprintf(b, "| %s | %s |\n", esc(k), esc(v))
}

// categoriesOf returns the display-ordered categories plus any unknown ones
// present in the findings (future-proof against catalogue additions).
func categoriesOf(r Report) []security.Category {
	out := append([]security.Category(nil), security.Categories...)
	seen := map[security.Category]bool{}
	for _, c := range out {
		seen[c] = true
	}
	for _, f := range r.Findings {
		if !seen[f.Check.Category] {
			seen[f.Check.Category] = true
			out = append(out, f.Check.Category)
		}
	}
	return out
}

// safeName keeps [A-Za-z0-9._-] and replaces everything else with '_'.
func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "._")
}
