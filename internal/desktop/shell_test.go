package desktop

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestEmitWriterGathersBursts(t *testing.T) {
	ch := make(chan []byte, 10000)
	w := &emitWriter{send: func(s string) {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Error(err)
		}
		ch <- b
	}}
	// The first bytes go out without waiting: that is a keystroke's echo.
	_, _ = w.Write([]byte("a"))
	if len(ch) != 1 {
		t.Fatalf("first write must be sent at once, events: %d", len(ch))
	}
	want := bytes.NewBufferString("a")
	const n = 2000
	for i := 0; i < n; i++ {
		line := []byte(strings.Repeat(string(rune('a'+i%26)), 100) + "\n")
		want.Write(line)
		_, _ = w.Write(line)
	}
	w.Flush()
	events := len(ch)
	var got bytes.Buffer
	for len(ch) > 0 {
		got.Write(<-ch)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("output lost or reordered")
	}
	if events > n/4 {
		t.Errorf("burst of %d writes became %d events", n, events)
	}

	// A tail is sent by the timer, with no further writes.
	_, _ = w.Write([]byte("x"))
	_, _ = w.Write([]byte("tail"))
	deadline := time.After(2 * time.Second)
	var tail string
	for !strings.HasSuffix(tail, "tail") {
		select {
		case b := <-ch:
			tail += string(b)
		case <-deadline:
			t.Fatalf("the tail never arrived, got %q", tail)
		}
	}
}
