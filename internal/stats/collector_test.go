package stats

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"bastion/internal/remote"
	"bastion/internal/sshx"
)

func TestCollector(t *testing.T) {
	outputs := []string{ubuntuFixture, ubuntuFixture2(), ubuntuFixture2()}
	n := 0
	f := &remote.Fake{Fallback: func(cmd string, stdin []byte) sshx.Result {
		if cmd != probeCmd || string(stdin) != Script {
			return sshx.Result{Code: 127, Stderr: "unexpected command"}
		}
		out := outputs[n%len(outputs)]
		n++
		return sshx.Result{Stdout: out}
	}}

	c := New(2)
	if c.Last() != nil {
		t.Error("Last before Collect should be nil")
	}
	s1, err := c.Collect(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if s1.Hostname != "vps-paris-01" || s1.CPU.Pct != 0 {
		t.Errorf("first snapshot = %q %.1f", s1.Hostname, s1.CPU.Pct)
	}
	if c.Last() != s1 {
		t.Error("Last should return the latest snapshot")
	}
	// The script must travel on stdin, never as an argument.
	if len(f.Calls) != 1 || f.Calls[0] != "sh -s" || strings.Contains(f.Calls[0], "@@@") {
		t.Errorf("calls = %v", f.Calls)
	}
	if string(f.Inputs["sh -s"]) != Script {
		t.Error("script not passed on stdin")
	}

	// Rates need time to pass between snapshots; the Windows clock is coarse.
	time.Sleep(20 * time.Millisecond)
	s2, err := c.Collect(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if !near(s2.CPU.Pct, 20) {
		t.Errorf("second snapshot cpu = %.2f (delta against prev not applied)", s2.CPU.Pct)
	}
	if s2.Ifaces[0].RxRate <= 0 {
		t.Errorf("rx rate not computed: %+v", s2.Ifaces[0])
	}
	s3, err := c.Collect(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}

	// Ring of 2 keeps the two newest, oldest first.
	h := c.History()
	if len(h.CPU) != 2 || len(h.Times) != 2 || len(h.Mem) != 2 || len(h.RxRate) != 2 || len(h.TxRate) != 2 || len(h.Load1) != 2 {
		t.Fatalf("history len = %+v", h)
	}
	if !h.Times[0].Equal(s2.Time) || !h.Times[1].Equal(s3.Time) {
		t.Errorf("history order wrong: %v vs %v %v", h.Times, s2.Time, s3.Time)
	}
	if !near(h.CPU[0], 20) || !near(h.Mem[0], s2.Mem.UsedPct) || h.Load1[0] != 0.42 {
		t.Errorf("history values = %+v", h)
	}
	if h.RxRate[0] != s2.Ifaces[0].RxRate+s2.Ifaces[1].RxRate {
		t.Errorf("rx history should sum interfaces: %v", h.RxRate)
	}

	c.Reset()
	if c.Last() != nil || len(c.History().CPU) != 0 {
		t.Error("Reset did not clear state")
	}
}

func TestCollectorErrors(t *testing.T) {
	c := New(0)
	bad := &remote.Fake{Fallback: func(string, []byte) sshx.Result { return sshx.Result{Code: 127, Stderr: "sh: sh: not found\n"} }}
	_, err := c.Collect(context.Background(), bad)
	if !errors.Is(err, ErrNoSections) || !strings.Contains(err.Error(), "exit 127") || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v", err)
	}
	if c.Last() != nil {
		t.Error("failed collect must not store a snapshot")
	}
}

// lockedRunner serialises a remote.Fake, whose call log is not goroutine-safe.
type lockedRunner struct {
	mu sync.Mutex
	remote.Runner
}

func (l *lockedRunner) Run(ctx context.Context, cmd string) (sshx.Result, error) {
	return l.RunInput(ctx, cmd, nil)
}

func (l *lockedRunner) RunInput(ctx context.Context, cmd string, stdin []byte) (sshx.Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Runner.RunInput(ctx, cmd, stdin)
}

func TestCollectorConcurrent(t *testing.T) {
	f := &lockedRunner{Runner: &remote.Fake{Fallback: func(string, []byte) sshx.Result { return sshx.Result{Stdout: ubuntuFixture} }}}
	c := New(5)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.Collect(context.Background(), f)
			_ = c.History()
			_ = c.Last()
		}()
	}
	wg.Wait()
	if h := c.History(); len(h.CPU) != 5 {
		t.Errorf("history len = %d", len(h.CPU))
	}
}
