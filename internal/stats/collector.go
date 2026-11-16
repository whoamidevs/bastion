package stats

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"bastion/internal/remote"
)

// probeCmd is how the scripts are launched: the body goes on stdin so a
// multi-kilobyte script never becomes a command-line argument.
const probeCmd = "sh -s"

// History is the in-memory ring buffer exported for sparklines, oldest first.
// RxRate/TxRate are summed over all interfaces.
type History struct {
	CPU, Mem, RxRate, TxRate, Load1 []float64
	Times                           []time.Time
}

type point struct {
	t                       time.Time
	cpu, mem, rx, tx, load1 float64
}

// Collector runs the probe, keeps the previous snapshot for deltas and a
// bounded history. It is safe for concurrent use.
type Collector struct {
	mu    sync.Mutex
	prev  *Snapshot
	ring  []point
	head  int // index of the next write
	count int
}

// New returns a Collector keeping the last historyLen samples (minimum 1).
func New(historyLen int) *Collector {
	if historyLen < 1 {
		historyLen = 1
	}
	return &Collector{ring: make([]point, historyLen)}
}

// Collect runs Script on the server once, parses it against the previous
// snapshot, records the result and returns it.
func (c *Collector) Collect(ctx context.Context, r remote.Runner) (*Snapshot, error) {
	res, err := r.RunInput(ctx, probeCmd, []byte(Script))
	if err != nil {
		return nil, fmt.Errorf("stats: probe: %w", err)
	}
	c.mu.Lock()
	prev := c.prev
	c.mu.Unlock()

	snap, err := Parse(res.Stdout, prev)
	if err != nil {
		if msg := strings.TrimSpace(res.Stderr); msg != "" {
			return nil, fmt.Errorf("%w (exit %d: %s)", err, res.Code, firstLine(msg))
		}
		return nil, fmt.Errorf("%w (exit %d)", err, res.Code)
	}

	c.mu.Lock()
	c.prev = snap
	c.push(snap)
	c.mu.Unlock()
	return snap, nil
}

// push records snap in the ring; caller holds the lock.
func (c *Collector) push(s *Snapshot) {
	p := point{t: s.Time, cpu: s.CPU.Pct, mem: s.Mem.UsedPct, load1: s.Load[0]}
	for _, i := range s.Ifaces {
		p.rx += i.RxRate
		p.tx += i.TxRate
	}
	c.ring[c.head] = p
	c.head = (c.head + 1) % len(c.ring)
	if c.count < len(c.ring) {
		c.count++
	}
}

// Last returns the most recent snapshot or nil before the first Collect.
func (c *Collector) Last() *Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.prev
}

// History returns a copy of the ring buffer, oldest → newest.
func (c *Collector) History() History {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.count
	h := History{
		CPU: make([]float64, n), Mem: make([]float64, n),
		RxRate: make([]float64, n), TxRate: make([]float64, n),
		Load1: make([]float64, n), Times: make([]time.Time, n),
	}
	start := (c.head - n + len(c.ring)) % len(c.ring)
	for i := 0; i < n; i++ {
		p := c.ring[(start+i)%len(c.ring)]
		h.CPU[i], h.Mem[i], h.RxRate[i], h.TxRate[i], h.Load1[i], h.Times[i] = p.cpu, p.mem, p.rx, p.tx, p.load1, p.t
	}
	return h
}

// Reset forgets the previous snapshot and history (e.g. after reconnecting
// to a different server).
func (c *Collector) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prev = nil
	c.head, c.count = 0, 0
}
