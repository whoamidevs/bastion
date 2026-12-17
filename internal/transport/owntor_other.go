//go:build !windows

package transport

import "os/exec"

func hideWindow(*exec.Cmd) {}

func plainPath(p string) string { return p }
