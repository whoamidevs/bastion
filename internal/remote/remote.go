// Package remote defines the minimal interface every server-side collector and
// playbook engine needs, so they can be unit-tested with fakes.
package remote

import (
	"context"

	"bastion/internal/sshx"
)

// Runner executes shell commands on the target. *sshx.Client implements it.
type Runner interface {
	// Run executes cmd with /bin/sh semantics on the server.
	Run(ctx context.Context, cmd string) (sshx.Result, error)
	// RunInput is Run with data on stdin (used to upload small files via `cat > file`).
	RunInput(ctx context.Context, cmd string, stdin []byte) (sshx.Result, error)
	// Sudo wraps cmd so it runs as root (no-op when already root).
	Sudo(cmd string) string
}

// Fake is an in-memory Runner for tests: maps exact command → result, with a
// fallback function for anything else.
type Fake struct {
	Responses map[string]sshx.Result
	Fallback  func(cmd string, stdin []byte) sshx.Result
	Calls     []string
	Inputs    map[string][]byte
	Root      bool
}

func (f *Fake) Run(ctx context.Context, cmd string) (sshx.Result, error) {
	return f.RunInput(ctx, cmd, nil)
}

func (f *Fake) RunInput(_ context.Context, cmd string, stdin []byte) (sshx.Result, error) {
	f.Calls = append(f.Calls, cmd)
	if stdin != nil {
		if f.Inputs == nil {
			f.Inputs = map[string][]byte{}
		}
		f.Inputs[cmd] = stdin
	}
	if r, ok := f.Responses[cmd]; ok {
		return r, nil
	}
	if f.Fallback != nil {
		return f.Fallback(cmd, stdin), nil
	}
	return sshx.Result{Code: 127, Stderr: "fake: no response for: " + cmd}, nil
}

func (f *Fake) Sudo(cmd string) string {
	if f.Root {
		return cmd
	}
	return "sudo -n sh -c " + sshx.ShellQuote(cmd)
}
