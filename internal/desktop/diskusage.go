package desktop

import (
	"errors"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"bastion/internal/sshx"
)

// "What takes the space?" for the Stats tab (ТЗ FR-6.4: largest folders on
// request). One `du` over a single folder level, so it stays affordable over
// Tor; the UI drills down one level per click.

// DirUsage is one folder (or file) and the disk space it takes.
type DirUsage struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// DiskUsage lists the largest entries directly inside a folder.
type DiskUsage struct {
	Path    string     `json:"path"`
	Total   int64      `json:"total"`   // the folder itself, everything inside
	Entries []DirUsage `json:"entries"` // largest first
	Partial bool       `json:"partial"` // some folders could not be read (no rights)
}

const maxDiskUsageEntries = 15

// DiskUsage runs du one level deep in dir, staying on the same disk (-x), so
// "/" does not wander into /proc or other mounts.
func (a *App) DiskUsage(id, dir string) (DiskUsage, error) {
	dir = cleanRemote(dir)
	if dir == "" {
		dir = "/"
	}
	// -d 1 is understood by GNU and BSD du alike; errors (no rights) go to a
	// marker line so a partial result can still be shown.
	cmd := "du -xk -d 1 " + sshx.ShellQuote(dir) + " 2>/dev/null; echo \"@@@ $?\""
	r, err := a.runOp(id, cmd, 3*time.Minute)
	if err != nil {
		return DiskUsage{}, err
	}
	out := parseDu(dir, r.Stdout)
	if out.Total == 0 && len(out.Entries) == 0 {
		return out, errors.New("не получилось посчитать: папки нет или к ней нет доступа")
	}
	return out, nil
}

// parseDu reads `du -k` lines ("<kb><TAB><path>") plus the "@@@ <exit code>" marker.
func parseDu(dir, stdout string) DiskUsage {
	out := DiskUsage{Path: dir, Entries: []DirUsage{}}
	for _, line := range strings.Split(stdout, "\n") {
		if code, ok := strings.CutPrefix(line, "@@@ "); ok {
			out.Partial = strings.TrimSpace(code) != "0"
			continue
		}
		kb, p, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(kb), 10, 64)
		if err != nil {
			continue
		}
		p = path.Clean(p)
		if p == dir {
			out.Total = n * 1024
			continue
		}
		out.Entries = append(out.Entries, DirUsage{Path: p, Bytes: n * 1024})
	}
	sort.SliceStable(out.Entries, func(i, j int) bool { return out.Entries[i].Bytes > out.Entries[j].Bytes })
	if len(out.Entries) > maxDiskUsageEntries {
		out.Entries = out.Entries[:maxDiskUsageEntries]
	}
	return out
}
