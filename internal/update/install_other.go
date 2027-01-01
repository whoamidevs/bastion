//go:build !windows && !darwin

package update

import "errors"

// Check reports why this copy of Bastion cannot be replaced, if so.
func Check() error { return errors.ErrUnsupported }

// Install is only there for Windows and macOS.
func Install(file, version string) error { return errors.ErrUnsupported }
