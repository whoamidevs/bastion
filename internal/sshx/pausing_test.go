package sshx

import (
	"context"
	"net"
	"testing"
	"time"
)

type recPrompter struct {
	NopPrompter
	during func()
}

func (r recPrompter) Confirm(ctx context.Context, title, body string) (bool, error) {
	r.during()
	return true, nil
}

// A read that would hit the handshake deadline must not fail while a prompt is open,
// and the deadline must be re-armed once the prompt returns.
func TestPausingPrompterSuspendsDeadline(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	_ = a.SetDeadline(time.Now().Add(50 * time.Millisecond))

	var readErr error
	done := make(chan struct{})
	pp := &pausingPrompter{timeout: 50 * time.Millisecond}
	pp.Prompter = recPrompter{during: func() {
		// Deadline is cleared: a read blocks instead of timing out; feed it after 120ms.
		go func() {
			buf := make([]byte, 1)
			_, readErr = a.Read(buf)
			close(done)
		}()
		time.Sleep(120 * time.Millisecond)
		_, _ = b.Write([]byte{1})
		<-done
	}}
	pp.attach(a)
	if ok, err := pp.Confirm(context.Background(), "t", "b"); !ok || err != nil {
		t.Fatalf("confirm: %v %v", ok, err)
	}
	if readErr != nil {
		t.Fatalf("read during prompt failed: %v", readErr)
	}
	// Re-armed: now a read must time out within ~50ms.
	buf := make([]byte, 1)
	if _, err := a.Read(buf); err == nil {
		t.Fatal("expected timeout after prompt returned")
	}
}

// A dead link must notify the owner even when the owner's handler closes the
// client again (that used to deadlock inside sync.Once).
func TestMarkDeadNotifiesOnceAndSurvivesCloseInHandler(t *testing.T) {
	c := &Client{closed: make(chan struct{})}
	calls := 0
	c.OnDead = func(err error) {
		calls++
		_ = c.closeForTest()
	}
	done := make(chan struct{})
	go func() { c.markDead(context.Canceled); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("markDead deadlocked")
	}
	c.markDead(context.Canceled)
	if calls != 1 {
		t.Fatalf("OnDead called %d times, want 1", calls)
	}
}

func (c *Client) closeForTest() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}
