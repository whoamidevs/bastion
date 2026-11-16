package desktop

import (
	"context"
	"errors"

	"bastion/internal/sshx"
)

// PromptEvent is emitted as "prompt"; the UI answers with AnswerPrompt.
type PromptEvent struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"` // secret | confirm | challenge
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	Questions []string `json:"questions,omitempty"`
	Echos     []bool   `json:"echos,omitempty"`
}

type promptAnswer struct {
	ok      bool
	text    string
	answers []string
}

// prompter bridges blocking SSH prompts to UI modals through events.
type prompter struct{ app *App }

var _ sshx.Prompter = (*prompter)(nil)

func (p *prompter) ask(ctx context.Context, ev PromptEvent) (promptAnswer, error) {
	ch := make(chan promptAnswer, 1)
	p.app.mu.Lock()
	ev.ID = p.app.nextID("prompt")
	p.app.prompts[ev.ID] = ch
	p.app.mu.Unlock()
	p.app.emit("prompt", ev)
	select {
	case <-ctx.Done():
		p.app.mu.Lock()
		delete(p.app.prompts, ev.ID)
		p.app.mu.Unlock()
		p.app.emit("prompt:close", ev.ID)
		return promptAnswer{}, ctx.Err()
	case ans := <-ch:
		return ans, nil
	}
}

func (p *prompter) Secret(ctx context.Context, prompt string) (string, error) {
	a, err := p.ask(ctx, PromptEvent{Kind: "secret", Title: prompt})
	if err != nil {
		return "", err
	}
	if !a.ok {
		return "", sshx.ErrCancelled
	}
	return a.text, nil
}

func (p *prompter) Confirm(ctx context.Context, title, body string) (bool, error) {
	a, err := p.ask(ctx, PromptEvent{Kind: "confirm", Title: title, Body: body})
	if err != nil {
		return false, err
	}
	return a.ok, nil
}

func (p *prompter) Challenge(ctx context.Context, name, instruction string, questions []string, echos []bool) ([]string, error) {
	if len(questions) == 0 {
		return nil, nil
	}
	if name == "" {
		name = "Аутентификация"
	}
	a, err := p.ask(ctx, PromptEvent{Kind: "challenge", Title: name, Body: instruction, Questions: questions, Echos: echos})
	if err != nil {
		return nil, err
	}
	if !a.ok {
		return nil, sshx.ErrCancelled
	}
	if len(a.answers) != len(questions) {
		return nil, errors.New("challenge: answer count mismatch")
	}
	return a.answers, nil
}

func (p *prompter) Info(msg string) { p.app.emit("info", msg) }

// AnswerPrompt delivers the user's reply to a pending prompt.
func (a *App) AnswerPrompt(id string, ok bool, text string, answers []string) {
	a.mu.Lock()
	ch, found := a.prompts[id]
	delete(a.prompts, id)
	a.mu.Unlock()
	if found {
		ch <- promptAnswer{ok: ok, text: text, answers: answers}
	}
}
