package main

import (
	"context"
	"os"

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
	defer sshx.WatchTerminalSize(fd, resize)()
	defer sshx.EnableConsoleVT()()
	return c.Shell(context.Background(), os.Stdin, os.Stdout, os.Stderr, w, h, resize)
}
