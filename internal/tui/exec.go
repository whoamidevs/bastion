package tui

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"bastion/internal/sshx"
)

// shellCmd runs an interactive remote shell while Bubble Tea releases the terminal.
type shellCmd struct {
	client *sshx.Client
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

func (s *shellCmd) SetStdin(r io.Reader)  { s.stdin = r }
func (s *shellCmd) SetStdout(w io.Writer) { s.stdout = w }
func (s *shellCmd) SetStderr(w io.Writer) { s.stderr = w }

func (s *shellCmd) Run() error {
	fd := int(os.Stdin.Fd())
	w, h := 80, 24
	if term.IsTerminal(fd) {
		if cw, ch, err := term.GetSize(fd); err == nil {
			w, h = cw, ch
		}
		st, err := term.MakeRaw(fd)
		if err == nil {
			defer term.Restore(fd, st)
		}
	}
	resize := make(chan [2]int, 1)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGWINCH)
	defer signal.Stop(sig)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for range sig {
			if cw, ch, err := term.GetSize(fd); err == nil {
				select {
				case resize <- [2]int{cw, ch}:
				default:
				}
			}
		}
	}()
	return s.client.Shell(ctx, s.stdin, s.stdout, s.stderr, w, h, resize)
}

func (a *App) openShell(s *session) tea.Cmd {
	if s.client == nil {
		a.setStatus("Сначала подключитесь (c)")
		return nil
	}
	id := s.server.ID
	return tea.Exec(&shellCmd{client: s.client}, func(err error) tea.Msg { return shellDoneMsg{id: id, err: err} })
}
