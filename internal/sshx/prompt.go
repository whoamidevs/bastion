package sshx

import "context"

// Prompter is how the SSH layer talks to the user (TUI dialog or CLI terminal).
// Every method may return ErrCancelled.
type Prompter interface {
	// Secret asks for a password or passphrase; echo is off.
	Secret(ctx context.Context, prompt string) (string, error)
	// Confirm asks a yes/no question. Used for TOFU host keys.
	Confirm(ctx context.Context, title, body string) (bool, error)
	// Challenge answers keyboard-interactive prompts (e.g. TOTP codes).
	Challenge(ctx context.Context, name, instruction string, questions []string, echos []bool) ([]string, error)
	// Info shows a non-blocking status line ("connecting via Tor…").
	Info(msg string)
}

// NopPrompter refuses everything interactive (for scripts with --yes).
type NopPrompter struct{}

func (NopPrompter) Secret(context.Context, string) (string, error) { return "", ErrNonInteractive }
func (NopPrompter) Confirm(context.Context, string, string) (bool, error) {
	return false, ErrNonInteractive
}
func (NopPrompter) Challenge(context.Context, string, string, []string, []bool) ([]string, error) {
	return nil, ErrNonInteractive
}
func (NopPrompter) Info(string) {}
