package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// probeHeader starts every read-only probe script: predictable output and a
// PATH that finds admin tools when we are not root.
const probeHeader = `export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
sec() { printf '@@@ %s\n' "$1"; }
has() { command -v "$1" >/dev/null 2>&1; }
`

// probe runs a POSIX sh script with root rights when they are available
// (sudo -n), fed through stdin so nothing lands in the server's process list or
// history, and splits the `@@@ name` sections of its output.
func (a *App) probe(id, script string, timeout time.Duration) (map[string]string, error) {
	c, err := a.client(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(probeHeader+script+"\nsec end\n"))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("сервер слишком долго отвечал, сбор данных остановлен")
		}
		return nil, err
	}
	return sections(r.Stdout), nil
}

// sections splits "@@@ name" delimited output into name → body.
func sections(out string) map[string]string {
	secs := map[string]string{}
	cur := ""
	var buf strings.Builder
	flush := func() {
		if cur != "" && cur != "end" {
			secs[cur] += buf.String()
		}
		buf.Reset()
	}
	for _, ln := range strings.Split(out, "\n") {
		if strings.HasPrefix(ln, "@@@ ") {
			flush()
			cur = strings.TrimSpace(strings.TrimPrefix(ln, "@@@ "))
			continue
		}
		buf.WriteString(ln)
		buf.WriteByte('\n')
	}
	flush()
	return secs
}

// nonEmptyLines returns trimmed, non-empty lines.
func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// stateFile is a path under the Bastion config dir for local state kept per
// feature (own connections, baselines, score history). Created 0700.
func (a *App) stateFile(parts ...string) string {
	p := filepath.Join(append([]string{a.paths.Dir, "state"}, parts...)...)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	return p
}

// writeFileAtomic writes data with 0600 permissions via a temp file + rename.
func writeFileAtomic(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func ctxTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}
