package transport

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideWindow keeps tor, a console program, from opening a black window.
func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// plainPath gives tor an ASCII path to an existing folder. Tor opens files
// through the old 8-bit API, which loses letters outside the system's code page
// ("C:\Users\Иван" on an English Windows); the short 8.3 name has none.
func plainPath(p string) string {
	ascii := true
	for _, r := range p {
		ascii = ascii && r < 128
	}
	if ascii {
		return p
	}
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	if n, err := windows.GetShortPathName(in, &buf[0], uint32(len(buf))); err != nil || n == 0 || int(n) > len(buf) {
		return p
	}
	return windows.UTF16ToString(buf)
}
