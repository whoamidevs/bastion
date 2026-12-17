package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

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

// emitWriter forwards PTY output to the frontend as base64 chunks. Every event
// is a script run on the window's main thread, so a burst ("cat" of a big file)
// is gathered and sent once per frame; a lone keystroke echo goes out at once.
type emitWriter struct {
	send func(b64 string)

	mu    sync.Mutex
	buf   []byte
	last  time.Time
	timer *time.Timer
}

const (
	shellFrame    = 8 * time.Millisecond
	shellMaxChunk = 128 << 10
)

func (w *emitWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	switch {
	case len(w.buf) >= shellMaxChunk || (w.timer == nil && time.Since(w.last) >= shellFrame):
		w.flushLocked()
	case w.timer == nil:
		w.timer = time.AfterFunc(shellFrame, w.Flush)
	}
	return len(p), nil
}

// Flush sends whatever is still waiting.
func (w *emitWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
}

// flushLocked sends under the lock: chunks must arrive in order, and a window
// that cannot keep up slows the reader down instead of piling output up.
func (w *emitWriter) flushLocked() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if len(w.buf) == 0 {
		return
	}
	w.send(base64.StdEncoding.EncodeToString(w.buf))
	w.buf = w.buf[:0]
	w.last = time.Now()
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
	out := &emitWriter{send: func(b64 string) { a.emit("shell:data:"+id, b64) }}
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
		out.Flush()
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

// maxTerminalText caps what SaveTerminalText writes: the scrollback is a few
// megabytes at most, anything larger is not a terminal's output.
const maxTerminalText = 32 << 20

// SaveTerminalText asks where to save and writes what a terminal tab has
// printed. It returns the chosen path, or "" when the user cancelled.
func (a *App) SaveTerminalText(serverID, text string) (string, error) {
	if len(text) > maxTerminalText {
		return "", &sshx.UserError{Msg: "Вывод слишком большой, чтобы сохранить его целиком.", Hint: "Очистите терминал или скопируйте нужную часть."}
	}
	name := "server"
	a.mu.Lock()
	if s := a.sess(serverID); s != nil {
		name = s.server.Name
	}
	a.mu.Unlock()
	def := fmt.Sprintf("%s-terminal-%s.txt", safeName(name), time.Now().Format("20060102-1504"))
	local, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Сохранить вывод терминала", DefaultFilename: def})
	if err != nil || local == "" {
		return "", err
	}
	// The output may hold secrets typed or printed in the session.
	if err := os.WriteFile(local, []byte(text), 0o600); err != nil {
		return "", &sshx.UserError{Msg: "Не удалось записать файл.", Raw: err.Error(), Err: err}
	}
	return local, nil
}
