package desktop

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestCompromiseLive runs the real script on this machine (BASTION_LIVE=1, as
// root) and prints what the check would show. An empty BASTION_WANT expects no
// findings above "info"; otherwise it lists keys that must be found.
func TestCompromiseLive(t *testing.T) {
	if os.Getenv("BASTION_LIVE") == "" {
		t.Skip("set BASTION_LIVE=1 to look at this machine")
	}
	// Each part says when it began, so a slow one shows.
	timed := "sec() { printf '@@@ %s\\n' \"$1\"; echo \"$(date +%T) $1\" >&2; }\n"
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(probeHeader + timed + compromiseScript + "\nsec end\n")
	cmd.Stderr = os.Stderr
	t0 := time.Now()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s, %d bytes", time.Since(t0).Round(time.Millisecond), len(out))
	secs := sections(string(out))
	if len(secs) < 40 {
		t.Errorf("only %d sections came back", len(secs))
	}
	v := buildCompromise(secs, map[string]string{}, compBaseline{Known: map[string]bool{}}, true, time.Now())
	keys := ""
	for _, s := range v.Sections {
		t.Logf("== %s [%s] %s %s", s.Title, s.Level, s.Summary, s.Note)
		for _, f := range s.Findings {
			t.Logf("   %-6s %s | %s", f.Level, f.Title, f.Detail)
			keys += strings.ReplaceAll(f.Key, "\x00", "|") + "\n"
			if os.Getenv("BASTION_WANT") == "" && f.Level != "info" {
				t.Errorf("false alarm: %s", f.Title)
			}
		}
	}
	for _, k := range strings.Fields(os.Getenv("BASTION_WANT")) {
		if !strings.Contains(keys, k) {
			t.Errorf("not found: %s", k)
		}
	}
}
