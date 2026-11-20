package desktop

import (
	"context"
	"errors"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshx"
	"bastion/internal/vault"
)

// PromptEvent is emitted as "prompt"; the UI answers with AnswerPrompt.
type PromptEvent struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"` // secret | confirm | challenge
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	Questions []string `json:"questions,omitempty"`
	Echos     []bool   `json:"echos,omitempty"`
	// CanRemember offers "remember on this computer" for a secret; the answer
	// then lands in the OS keychain and is used on the next connect.
	CanRemember bool `json:"can_remember,omitempty"`
}

type promptAnswer struct {
	ok       bool
	text     string
	answers  []string
	remember bool
}

// prompter bridges blocking SSH prompts to UI modals through events. One
// prompter serves one connect attempt, so it knows whether a remembered secret
// was already tried (and rejected) in this attempt.
type prompter struct {
	app      *App
	serverID string
	tried    map[string]bool
}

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

// secretKey names a remembered secret: per server and per prompt, so a server
// password, a key passphrase and a jump-host password live apart.
func secretKey(serverID, prompt string) string { return serverID + "|" + prompt }

func (p *prompter) Secret(ctx context.Context, prompt string) (string, error) {
	key := secretKey(p.serverID, prompt)
	remembered := p.serverID != "" && p.serverID != "probe"
	if remembered && !p.tried[key] {
		if p.tried == nil {
			p.tried = map[string]bool{}
		}
		p.tried[key] = true
		if s, ok, err := vault.Get(key); err == nil && ok {
			return s, nil
		}
	}
	a, err := p.ask(ctx, PromptEvent{Kind: "secret", Title: prompt, CanRemember: remembered})
	if err != nil {
		return "", err
	}
	if !a.ok {
		return "", sshx.ErrCancelled
	}
	if remembered {
		// Asked again after a remembered secret was tried: the old one is wrong.
		// Replace it when the user wants it remembered, drop it otherwise.
		if a.remember {
			if err := vault.Set(key, a.text); err != nil {
				p.app.emit("info", "Не удалось сохранить пароль "+vault.In()+": "+err.Error())
			} else {
				p.app.noteSecret(p.serverID, prompt, true)
			}
		} else {
			_ = vault.Delete(key)
			p.app.noteSecret(p.serverID, prompt, false)
		}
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

// AnswerPrompt delivers the user's reply to a pending prompt; remember asks to
// keep a secret in the OS keychain for the next connect.
func (a *App) AnswerPrompt(id string, ok bool, text string, answers []string, remember bool) {
	a.mu.Lock()
	ch, found := a.prompts[id]
	delete(a.prompts, id)
	a.mu.Unlock()
	if found {
		ch <- promptAnswer{ok: ok, text: text, answers: answers, remember: remember}
	}
}

// noteSecret records on the profile which prompts have a remembered answer,
// so the UI can show it and ForgetPasswords knows what to delete.
func (a *App) noteSecret(serverID, prompt string, saved bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	sv, err := a.store.Server(serverID)
	if err != nil {
		return
	}
	var keep []string
	for _, p := range sv.SavedSecrets {
		if p != prompt {
			keep = append(keep, p)
		}
	}
	if saved {
		keep = append(keep, prompt)
	}
	sv.SavedSecrets = keep
	if _, err := a.store.Upsert(sv); err == nil {
		if s, ok := a.sessions[serverID]; ok {
			s.server.SavedSecrets = keep
		}
	}
	go a.emitServers()
}

// ForgetPasswords deletes every remembered secret of a server from the keychain.
func (a *App) ForgetPasswords(id string) error {
	sv, err := a.store.Server(id)
	if err != nil {
		return err
	}
	return a.forgetSecrets(sv)
}

func (a *App) forgetSecrets(sv inventory.Server) error {
	var firstErr error
	for _, p := range sv.SavedSecrets {
		if err := vault.Delete(secretKey(sv.ID, p)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return &sshx.UserError{Msg: "Не удалось удалить пароль " + vault.From() + ".", Raw: firstErr.Error(), Err: firstErr}
	}
	if len(sv.SavedSecrets) > 0 {
		sv.SavedSecrets = nil
		a.mu.Lock()
		_, _ = a.store.Upsert(sv)
		if s, ok := a.sessions[sv.ID]; ok {
			s.server.SavedSecrets = nil
		}
		a.mu.Unlock()
		_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "password-forget"})
		a.emitServers()
	}
	return nil
}
