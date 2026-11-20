package desktop

import (
	"bufio"
	"encoding/json"
	"os"
	"sort"
	"time"

	"bastion/internal/report"
	"bastion/internal/security"
)

// Score history (FR-9.4): every completed security check is appended to
// state/scores.jsonl with each check's status, so the UI can say not only
// "72 → 80" but which checks moved the score.

type scoreCheck struct {
	Title    string `json:"title"`
	Status   string `json:"status"`
	Evidence string `json:"evidence,omitempty"`
	Points   int    `json:"points"` // deduction at that time
}

type scoreRecord struct {
	ServerID string                `json:"server_id"`
	At       time.Time             `json:"at"`
	Total    int                   `json:"total"`
	Checks   map[string]scoreCheck `json:"checks"`
}

// ScoreChange is one check that moved between two assessments.
type ScoreChange struct {
	CheckID  string `json:"check_id"`
	Title    string `json:"title"`
	From     string `json:"from"`
	To       string `json:"to"`
	Points   int    `json:"points"` // + gained, − lost
	Evidence string `json:"evidence,omitempty"`
}

// ScorePoint is one assessment in the history.
type ScorePoint struct {
	At      time.Time     `json:"at"`
	Total   int           `json:"total"`
	Delta   int           `json:"delta"` // vs the previous point
	Changes []ScoreChange `json:"changes"`
}

func (a *App) scoresFile() string { return a.stateFile("scores.jsonl") }

// recordScore appends an assessment unless it repeats the previous one within
// ten minutes.
func (a *App) recordScore(id string, findings []security.Finding, score security.Score, at time.Time) {
	rec := scoreRecord{ServerID: id, At: at, Total: score.Total, Checks: map[string]scoreCheck{}}
	for _, f := range findings {
		rec.Checks[f.Check.ID] = scoreCheck{Title: f.Check.Title, Status: string(f.Status), Evidence: f.Evidence, Points: f.Deduction()}
	}
	hist := a.scoreRecords(id)
	if n := len(hist); n > 0 {
		last := hist[n-1]
		if last.Total == rec.Total && at.Sub(last.At) < 10*time.Minute && len(diffChecks(last, rec)) == 0 {
			return
		}
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	a.baseMu.Lock()
	defer a.baseMu.Unlock()
	f, err := os.OpenFile(a.scoresFile(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func (a *App) scoreRecords(id string) []scoreRecord {
	f, err := os.Open(a.scoresFile())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []scoreRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var r scoreRecord
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.ServerID == id {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

func diffChecks(prev, cur scoreRecord) []ScoreChange {
	var out []ScoreChange
	for id, c := range cur.Checks {
		p, ok := prev.Checks[id]
		if !ok {
			if c.Points > 0 {
				out = append(out, ScoreChange{CheckID: id, Title: c.Title, From: "", To: c.Status, Points: -c.Points, Evidence: c.Evidence})
			}
			continue
		}
		if p.Status != c.Status || p.Points != c.Points {
			out = append(out, ScoreChange{CheckID: id, Title: c.Title, From: p.Status, To: c.Status, Points: p.Points - c.Points, Evidence: c.Evidence})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if abs(out[i].Points) != abs(out[j].Points) {
			return abs(out[i].Points) > abs(out[j].Points)
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// ScoreHistory returns the assessments of a server, oldest first, each with
// the checks that changed since the previous one.
func (a *App) ScoreHistory(id string) []ScorePoint {
	recs := a.scoreRecords(id)
	out := make([]ScorePoint, 0, len(recs))
	for i, r := range recs {
		p := ScorePoint{At: r.At, Total: r.Total, Changes: []ScoreChange{}}
		if i > 0 {
			p.Delta = r.Total - recs[i-1].Total
			p.Changes = diffChecks(recs[i-1], r)
			if p.Changes == nil {
				p.Changes = []ScoreChange{}
			}
		}
		out = append(out, p)
	}
	return out
}

// reportHistory is the score history in the report package's shape.
func (a *App) reportHistory(id string) []report.ScorePoint {
	var out []report.ScorePoint
	for _, r := range a.scoreRecords(id) {
		out = append(out, report.ScorePoint{At: r.At, Total: r.Total})
	}
	return out
}
