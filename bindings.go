//go:build bindings

package main

import (
	"os"
	"path/filepath"
)

// While building, Wails runs the app once (with this tag) to list its methods.
// That run must not touch the files of a Bastion Terminal on this computer, nor
// bring the old ones along before the app is really used.
func init() {
	_ = os.Setenv("BASTION_HOME", filepath.Join(os.TempDir(), "bastion-terminal-bindings"))
}
