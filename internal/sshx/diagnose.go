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
	opt := transport.Options{TorSocks: cfg.TorSocks, ConnectTimeout: cfg.Timeout, IsolationKey: sv.ID}
	steps := transport.Probe(ctx, cfg.Route.Hops, sv.Address(), opt)
	for _, s := range steps {
		if s.Err != nil {
			return steps
		}
	}
	t0 := time.Now()
	c, err := Connect(ctx, sv, cfg)
	st := transport.Step{Name: "SSH handshake + аутентификация", Took: time.Since(t0)}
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
	st.Detail = fmt.Sprintf("метод: %s, отпечаток %s", c.AuthMethod, c.Fingerprint)
	steps = append(steps, st)

	t0 = time.Now()
	r, err := c.Run(ctx, "uname -sr && id -un")
	st = transport.Step{Name: "выполнение команды", Took: time.Since(t0)}
	if err != nil || r.Code != 0 {
		st.Err = fmt.Errorf("uname: %v %s", err, r.Stderr)
	} else {
		st.OK = true
		st.Detail = oneLine(r.Stdout)
	}
	return append(steps, st)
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
