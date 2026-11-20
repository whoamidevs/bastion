//go:build !windows

package sshx

import (
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

// WatchTerminalSize sends the local terminal size to resize whenever it
// changes (SIGWINCH). The returned func stops watching.
func WatchTerminalSize(fd int, resize chan<- [2]int) (stop func()) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGWINCH)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-sig:
				if w, h, err := term.GetSize(fd); err == nil {
					select {
					case resize <- [2]int{w, h}:
					default:
					}
				}
			}
		}
	}()
	return func() { signal.Stop(sig); close(done) }
}

// EnableConsoleVT is a no-op outside Windows: terminals speak ANSI already.
func EnableConsoleVT() (restore func()) { return func() {} }
