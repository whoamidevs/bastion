package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"bastion/internal/sshx"
)

// cliPrompter talks to the user on the terminal (stdin/stderr).
type cliPrompter struct {
	yes   bool // --yes: auto-accept confirmations that are safe to auto-accept (never TOFU)
	quiet bool
}

func (p *cliPrompter) Secret(ctx context.Context, prompt string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", sshx.ErrNonInteractive
	}
	fmt.Fprintf(os.Stderr, "%s: ", prompt)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (p *cliPrompter) Confirm(ctx context.Context, title, body string) (bool, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false, sshx.ErrNonInteractive
	}
	fmt.Fprintf(os.Stderr, "\n%s\n%s\n[y/N] ", title, body)
	r := bufio.NewReader(os.Stdin)
	line, err := r.ReadString('\n')
	if err != nil {
		return false, err
	}
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes" || line == "д" || line == "да", nil
}

func (p *cliPrompter) Challenge(ctx context.Context, name, instruction string, questions []string, echos []bool) ([]string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, sshx.ErrNonInteractive
	}
	if instruction != "" {
		fmt.Fprintln(os.Stderr, instruction)
	}
	out := make([]string, len(questions))
	r := bufio.NewReader(os.Stdin)
	for i, q := range questions {
		fmt.Fprint(os.Stderr, q)
		if i < len(echos) && !echos[i] {
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return nil, err
			}
			out[i] = string(b)
			continue
		}
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		out[i] = strings.TrimSpace(line)
	}
	return out, nil
}

func (p *cliPrompter) Info(msg string) {
	if !p.quiet {
		fmt.Fprintln(os.Stderr, dim("· "+msg))
	}
}

// askYesNo is for Bastion's own confirmations (not SSH ones).
func (p *cliPrompter) askYesNo(question string) bool {
	if p.yes {
		return true
	}
	ok, err := p.Confirm(context.Background(), question, "")
	return err == nil && ok
}

func dim(s string) string    { return "\x1b[2m" + s + "\x1b[0m" }
func bold(s string) string   { return "\x1b[1m" + s + "\x1b[0m" }
func red(s string) string    { return "\x1b[31m" + s + "\x1b[0m" }
func green(s string) string  { return "\x1b[32m" + s + "\x1b[0m" }
func yellow(s string) string { return "\x1b[33m" + s + "\x1b[0m" }
