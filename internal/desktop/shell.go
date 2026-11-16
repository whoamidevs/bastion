package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"sync"

	"bastion/internal/sshx"
)

func readFile(p string) ([]byte, error) { return os.ReadFile(p) }

// shell is one interactive PTY bridged to xterm.js through events.
type shell struct {
	id     string
	stdin  io.WriteCloser
	resize chan [2]int
	cancel context.CancelFunc
	once   sync.Once
}

func (s *shell) close() {
	s.once.Do(func() {
		s.cancel()
		s.stdin.Close()
	})
}

// emitWriter forwards PTY output to the frontend as base64 chunks.
type emitWriter struct {
	app *App
	id  string
}

func (w *emitWriter) Write(p []byte) (int, error) {
	w.app.emit("shell:data:"+w.id, base64.StdEncoding.EncodeToString(p))
	return len(p), nil
}

// OpenShell starts a remote PTY; output arrives on "shell:data:<id>",
// exit on "shell:exit:<id>".
func (a *App) OpenShell(serverID string, cols, rows int) (string, error) {
	c, err := a.client(serverID)
	if err != nil {
		return "", err
	}
	if cols <= 0 {
		cols = 100
	}
	if rows <= 0 {
		rows = 30
	}
	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	id := a.nextID("shell")
	sh := &shell{id: id, stdin: pw, resize: make(chan [2]int, 4), cancel: cancel}
	a.shells[id] = sh
	a.mu.Unlock()
	out := &emitWriter{app: a, id: id}
	go func() {
		err := c.Shell(ctx, pr, out, out, cols, rows, sh.resize)
		msg := ""
		if err != nil && !errors.Is(err, context.Canceled) {
			msg = err.Error()
		}
		a.mu.Lock()
		delete(a.shells, id)
		a.mu.Unlock()
		sh.close()
		a.emit("shell:exit:"+id, msg)
	}()
	return id, nil
}

// ShellInput writes keystrokes (base64) to the PTY.
func (a *App) ShellInput(id, dataB64 string) error {
	a.mu.Lock()
	sh, ok := a.shells[id]
	a.mu.Unlock()
	if !ok {
		return errors.New("терминал закрыт")
	}
	b, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return err
	}
	_, err = sh.stdin.Write(b)
	return err
}

// ShellResize updates the PTY size.
func (a *App) ShellResize(id string, cols, rows int) {
	a.mu.Lock()
	sh, ok := a.shells[id]
	a.mu.Unlock()
	if ok {
		select {
		case sh.resize <- [2]int{cols, rows}:
		default:
		}
	}
}

// CloseShell ends the PTY session.
func (a *App) CloseShell(id string) {
	a.mu.Lock()
	sh, ok := a.shells[id]
	delete(a.shells, id)
	a.mu.Unlock()
	if ok {
		sh.close()
	}
}

var _ = sshx.ShellQuote
