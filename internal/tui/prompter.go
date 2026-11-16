package tui

import (
	"context"
	"errors"

	tea "github.com/charmbracelet/bubbletea"

	"bastion/internal/sshx"
)

// promptKind enumerates modal requests coming from blocking SSH code.
type promptKind int

const (
	promptSecret promptKind = iota
	promptConfirm
	promptChallenge
)

// promptMsg asks the TUI to show a modal; the SSH goroutine blocks on reply.
type promptMsg struct {
	kind      promptKind
	title     string
	body      string
	questions []string
	echos     []bool
	danger    bool
	reply     chan promptReply
}

type promptReply struct {
	text    string
	ok      bool
	answers []string
	err     error
}

// infoMsg is a transient status line from the SSH layer.
type infoMsg struct{ text string }

// tuiPrompter implements sshx.Prompter by round-tripping through the program.
type tuiPrompter struct {
	send func(tea.Msg)
}

var _ sshx.Prompter = (*tuiPrompter)(nil)

func (p *tuiPrompter) ask(ctx context.Context, m promptMsg) (promptReply, error) {
	m.reply = make(chan promptReply, 1)
	p.send(m)
	select {
	case <-ctx.Done():
		return promptReply{}, ctx.Err()
	case r := <-m.reply:
		if r.err != nil {
			return r, r.err
		}
		return r, nil
	}
}

func (p *tuiPrompter) Secret(ctx context.Context, prompt string) (string, error) {
	r, err := p.ask(ctx, promptMsg{kind: promptSecret, title: prompt})
	if err != nil {
		return "", err
	}
	if !r.ok {
		return "", sshx.ErrCancelled
	}
	return r.text, nil
}

func (p *tuiPrompter) Confirm(ctx context.Context, title, body string) (bool, error) {
	r, err := p.ask(ctx, promptMsg{kind: promptConfirm, title: title, body: body})
	if err != nil {
		return false, err
	}
	return r.ok, nil
}

func (p *tuiPrompter) Challenge(ctx context.Context, name, instruction string, questions []string, echos []bool) ([]string, error) {
	if len(questions) == 0 {
		return nil, nil
	}
	r, err := p.ask(ctx, promptMsg{kind: promptChallenge, title: firstNonEmpty(name, "Аутентификация"), body: instruction, questions: questions, echos: echos})
	if err != nil {
		return nil, err
	}
	if !r.ok {
		return nil, sshx.ErrCancelled
	}
	if len(r.answers) != len(questions) {
		return nil, errors.New("challenge: answer count mismatch")
	}
	return r.answers, nil
}

func (p *tuiPrompter) Info(msg string) { p.send(infoMsg{text: msg}) }

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
