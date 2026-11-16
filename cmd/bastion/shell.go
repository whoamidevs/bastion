package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"

	"bastion/internal/sshx"
)

// runShell attaches the local terminal to a remote PTY.
func runShell(c *sshx.Client) error {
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
	return c.Shell(context.Background(), os.Stdin, os.Stdout, os.Stderr, w, h, resize)
}
