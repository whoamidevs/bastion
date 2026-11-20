package desktop

import (
	"io/fs"
	"os"
	"runtime"
)

// uploadMode is the permission an uploaded file gets on the server. On macOS
// and Linux the local mode is kept (an executable script stays executable).
// Windows has no Unix modes — Go reports 0666 for every writable file — so
// copying it would leave world-writable files on the server; there the server's
// default (0644 minus umask) is kept instead.
func uploadMode(local string) (fs.FileMode, bool) {
	if runtime.GOOS == "windows" {
		return 0, false
	}
	fi, err := os.Stat(local)
	if err != nil {
		return 0, false
	}
	return fi.Mode().Perm(), true
}
