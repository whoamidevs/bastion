package security

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/remote"
)

// Status is the outcome of one check.
type Status string

const (
	StatusPass    Status = "pass"
	StatusFail    Status = "fail"
	StatusWarn    Status = "warn"
	StatusUnknown Status = "unknown" // could not be checked (no root, missing tool)
	StatusInfo    Status = "info"    // informational, never affects the score
)

// Title returns the Russian display name of the status.
func (s Status) Title() string {
	switch s {
	case StatusPass:
		return "пройдено"
	case StatusFail:
		return "провалено"
	case StatusWarn:
		return "предупреждение"
	case StatusUnknown:
		return "не удалось проверить"
	case StatusInfo:
		return "информация"
	}
	return string(s)
}

// rank orders statuses for display: problems first, information last.
func (s Status) rank() int {
	switch s {
	case StatusFail:
		return 0
	case StatusWarn:
		return 1
	case StatusUnknown:
		return 2
	case StatusPass:
		return 3
	default:
		return 4
	}
}

// Finding is the result of one check on one server.
type Finding struct {
	Check    Check  `json:"check"`
	Status   Status `json:"status"`
	Evidence string `json:"evidence"`         // short: what we saw
	Detail   string `json:"detail,omitempty"` // optional longer text
}

// Deduction is how many points this finding costs.
func (f Finding) Deduction() int {
	switch f.Status {
	case StatusFail:
		return f.Check.Weight
	case StatusWarn:
		return f.Check.Weight / 2
	}
	return 0
}

// Score is the 0–100 rating with per-category breakdown (FR-9.2).
type Score struct {
	Total      int              `json:"total"`
	ByCategory map[Category]int `json:"by_category"`
	Passed     int              `json:"passed"`
	Failed     int              `json:"failed"`
	Warned     int              `json:"warned"`
	Unknown    int              `json:"unknown"`
	Info       int              `json:"info"`
}

// Label returns a short Russian verdict for the total.
func (s Score) Label() string {
	switch {
	case s.Total >= 90:
		return "отлично"
	case s.Total >= 70:
		return "хорошо"
	case s.Total >= 40:
		return "требует внимания"
	default:
		return "критично"
	}
}

// ErrIncomplete is returned by Assess when the collector output was truncated
// (no `@@@ end` marker); findings are still evaluated on what arrived.
var ErrIncomplete = errors.New("security: collector output is incomplete")

// Markers printed by Script.
const (
	markNoSudo  = "__NOSUDO__"
	markMissing = "__MISSING__"
	markFailed  = "__FAILED__"
)

// adviceNeedRoot is used as Detail for every unknown caused by missing root.
const adviceNeedRoot = "Для этой проверки нужны права администратора: войдите под root или пользователем с sudo без пароля."

// now is overridable in tests (EOL table comparisons).
var now = time.Now

// Sections splits collector output into `@@@ name` sections. Text before the
// first marker is ignored. Section bodies are trimmed of surrounding blank lines.
func Sections(raw string) map[string]string {
	out := map[string]string{}
	name := ""
	var buf []string
	flush := func() {
		if name != "" {
			out[name] = strings.Trim(strings.Join(buf, "\n"), "\n")
		}
		buf = buf[:0]
	}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "@@@ ") {
			flush()
			name = strings.TrimSpace(strings.TrimPrefix(line, "@@@ "))
			continue
		}
		if name != "" {
			buf = append(buf, line)
		}
	}
	flush()
	return out
}

// Evaluate runs every check in the catalogue against raw collector output.
// env and route are optional hints (env may be nil): env supplies fallbacks
// such as the SSH port and Docker presence; route drives the GR-3 Tor rule.
func Evaluate(raw string, env *inventory.Environment, route inventory.Route) ([]Finding, Score) {
	f := newFacts(Sections(raw), env)
	findings := make([]Finding, 0, len(Checks)+1)
	for _, c := range Checks {
		eval, ok := rules[c.ID]
		fd := Finding{Check: c, Status: StatusUnknown, Evidence: "нет правила оценки"}
		if ok {
			fd = eval(f)
			fd.Check = c
		}
		if fd.Status == StatusUnknown && fd.Detail == "" && f.noSudo {
			fd.Detail = adviceNeedRoot
		}
		findings = append(findings, fd)
	}
	// GR-3: through Tor the server sees a shared exit IP; fail2ban may ban it.
	if route.UsesTor() && f.fail2banActive() {
		fd := Finding{
			Check:    TorExitRisk,
			Status:   StatusWarn,
			Evidence: "fail2ban активен, маршрут через Tor",
			Detail:   "Адрес, с которого вы приходите через Tor, общий для многих людей и часто уже заблокирован из-за чужих попыток подбора паролей. Добавлять его в исключения Bastion Terminal не будет: это открыло бы сервер для всех пользователей Tor.",
		}
		if ip := f.clientIP(); ip != "" {
			fd.Evidence += ", текущий адрес " + ip
		}
		findings = append(findings, fd)
	}
	SortFindings(findings)
	return findings, Rate(findings)
}

// Rate computes the Score for a set of findings: start at 100, subtract Weight
// for every fail and half for every warn; clamp to 0..100. The same per category.
func Rate(findings []Finding) Score {
	s := Score{Total: 100, ByCategory: map[Category]int{}}
	for _, c := range Categories {
		s.ByCategory[c] = 100
	}
	for _, f := range findings {
		switch f.Status {
		case StatusPass:
			s.Passed++
		case StatusFail:
			s.Failed++
		case StatusWarn:
			s.Warned++
		case StatusUnknown:
			s.Unknown++
		case StatusInfo:
			s.Info++
		}
		d := f.Deduction()
		s.Total -= d
		if _, ok := s.ByCategory[f.Check.Category]; !ok {
			s.ByCategory[f.Check.Category] = 100
		}
		s.ByCategory[f.Check.Category] -= d
	}
	s.Total = clamp(s.Total)
	for c, v := range s.ByCategory {
		s.ByCategory[c] = clamp(v)
	}
	return s
}

func clamp(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// SortFindings orders fail (by severity desc) → warn → unknown → pass → info;
// within equal status and severity by category order, then by ID.
func SortFindings(fs []Finding) {
	catIdx := map[Category]int{}
	for i, c := range Categories {
		catIdx[c] = i
	}
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if a.Status.rank() != b.Status.rank() {
			return a.Status.rank() < b.Status.rank()
		}
		if a.Check.Severity.Rank() != b.Check.Severity.Rank() {
			return a.Check.Severity.Rank() > b.Check.Severity.Rank()
		}
		if catIdx[a.Check.Category] != catIdx[b.Check.Category] {
			return catIdx[a.Check.Category] < catIdx[b.Check.Category]
		}
		return a.Check.ID < b.Check.ID
	})
}

// Prioritized returns the top-5 "do this first" list: failing checks ordered
// by weight, topped up with scoring warnings when fewer than five fail.
func Prioritized(fs []Finding) []Finding {
	const topN = 5
	var out []Finding
	for _, f := range fs {
		if f.Status == StatusFail && f.Check.Weight > 0 {
			out = append(out, f)
		}
	}
	for _, f := range fs {
		if f.Status == StatusWarn && f.Check.Weight > 0 {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Deduction() != out[j].Deduction() {
			return out[i].Deduction() > out[j].Deduction()
		}
		return out[i].Check.ID < out[j].Check.ID
	})
	if len(out) > topN {
		out = out[:topN]
	}
	return out
}

// Assess runs Script on the server and evaluates it. It returns ErrIncomplete
// (together with the partial findings) when the output has no end marker.
func Assess(ctx context.Context, r remote.Runner, env *inventory.Environment, route inventory.Route) ([]Finding, Score, error) {
	res, err := r.RunInput(ctx, "sh -s", []byte(Script))
	if err != nil {
		return nil, Score{}, fmt.Errorf("security: run collector: %w", err)
	}
	if !strings.Contains(res.Stdout, "@@@ ") {
		return nil, Score{}, fmt.Errorf("security: collector produced no output (exit %d): %s", res.Code, firstLine(res.Stderr))
	}
	findings, score := Evaluate(res.Stdout, env, route)
	if _, ok := Sections(res.Stdout)["end"]; !ok {
		return findings, score, ErrIncomplete
	}
	return findings, score, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
