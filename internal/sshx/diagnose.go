package sshx

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/transport"
)

// Diagnose runs the step-by-step route test from TЗ FR-2.8:
// proxy reachable → Tor up → TCP to host → SSH handshake → auth → remote facts.
func Diagnose(ctx context.Context, sv inventory.Server, cfg Config) []transport.Step {
	if err := transport.CheckRoute(cfg.Route, cfg.TorOnly); err != nil {
		return []transport.Step{{Name: "Маршрут", Err: err, Detail: "соединение не начато"}}
	}
	opt := transport.Options{TorSocks: cfg.TorSocks, ConnectTimeout: cfg.Timeout, IsolationKey: sv.ID, TorOnly: cfg.TorOnly}
	steps := transport.Probe(ctx, cfg.Route.Hops, sv.Address(), opt)
	for _, s := range steps {
		if s.Err != nil {
			return steps
		}
	}
	t0 := time.Now()
	c, err := Connect(ctx, sv, cfg)
	st := transport.Step{Name: "SSH-соединение и вход", Took: time.Since(t0)}
	if err != nil {
		st.Err = err
		var hk *HostKeyChangedError
		switch {
		case errors.As(err, &hk):
			st.Detail = "Ключ сервера изменился. Если вы переустанавливали ОС — обновите отпечаток вручную. Иначе это может быть MITM."
		case errors.Is(err, ErrNoAuth):
			st.Detail = "Нет ни ключа, ни агента, ни разрешения спрашивать пароль. Укажите key_file или включите ask_password."
		}
		return append(steps, st)
	}
	defer c.Close()
	st.OK = true
	st.Detail = fmt.Sprintf("вход: %s · ключ сервера %s", authLabel(c.AuthMethod), c.Fingerprint)
	steps = append(steps, st)

	t0 = time.Now()
	r, err := c.Run(ctx, "uname -sr && id -un")
	st = transport.Step{Name: "Пробная команда на сервере", Took: time.Since(t0)}
	if err != nil || r.Code != 0 {
		st.Err = fmt.Errorf("uname: %v %s", err, r.Stderr)
	} else {
		st.OK = true
		st.Detail = oneLine(r.Stdout)
	}
	return append(steps, st)
}

// authLabel is the human name of an auth method.
func authLabel(m string) string {
	switch m {
	case "key":
		return "по ключу"
	case "agent":
		return "по ключу из ssh-agent"
	case "password":
		return "по паролю"
	case "keyboard-interactive":
		return "по паролю/коду"
	}
	return m
}

func oneLine(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '\n' {
			r = ' '
		}
		out = append(out, r)
	}
	for len(out) > 0 && out[len(out)-1] == ' ' {
		out = out[:len(out)-1]
	}
	return string(out)
}
