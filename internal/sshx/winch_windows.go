//go:build windows

package sshx

import (
	"os"
	"time"

	"golang.org/x/sys/windows"

	"golang.org/x/term"
)

// WatchTerminalSize polls the console size (Windows has no SIGWINCH) and sends
// it to resize when it changes. The returned func stops watching.
func WatchTerminalSize(fd int, resize chan<- [2]int) (stop func()) {
	done := make(chan struct{})
	go func() {
		lw, lh, _ := term.GetSize(fd)
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				w, h, err := term.GetSize(fd)
				if err != nil || (w == lw && h == lh) {
					continue
				}
				lw, lh = w, h
				select {
				case resize <- [2]int{w, h}:
				default:
				}
			}
		}
	}()
	return func() { close(done) }
}

// EnableConsoleVT turns on ANSI escape processing for stdout so the remote
// shell's colours and cursor moves render in conhost (Windows Terminal has it
// on already). The returned func restores the previous mode.
func EnableConsoleVT() (restore func()) {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return func() {}
	}
	if err := windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN); err != nil {
		return func() {}
	}
	return func() { _ = windows.SetConsoleMode(h, mode) }
}
