package sshx

import (
	"errors"
	"strings"

	"bastion/internal/transport"
)

// UserError is an error with a plain-language explanation for the UI.
// Error() renders "Msg Hint\nТехнически: Raw" so a frontend can show the first
// line prominently and the raw text as a small detail.
type UserError struct {
	Msg  string
	Hint string
	Raw  string
	Err  error // the original error, kept for errors.Is / errors.As
}

// Unwrap keeps HostKeyChangedError, ErrCancelled etc. reachable through errors.As/Is.
func (e *UserError) Unwrap() error { return e.Err }

func (e *UserError) Error() string {
	var b strings.Builder
	b.WriteString(e.Msg)
	if e.Hint != "" {
		b.WriteString(" ")
		b.WriteString(e.Hint)
	}
	if e.Raw != "" {
		b.WriteString("\nТехнически: ")
		b.WriteString(e.Raw)
	}
	return b.String()
}

// Humanize wraps a connection error in a UserError with an explanation of what
// happened and what to do. Already-humanized and host-key errors pass through.
func Humanize(err error, viaTor bool) error {
	if err == nil {
		return nil
	}
	var ue *UserError
	if errors.As(err, &ue) {
		return err
	}
	var hk *HostKeyChangedError
	if errors.As(err, &hk) {
		return &UserError{
			Msg:  "Ключ сервера " + hk.Host + " изменился, подключение остановлено.",
			Hint: "Если вы сами переустанавливали систему на сервере, удалите старый ключ и подключитесь заново. Если нет, кто-то может перехватывать соединение.",
			Raw:  err.Error(),
			Err:  err,
		}
	}
	if errors.Is(err, ErrCancelled) {
		return &UserError{Msg: "Подключение отменено.", Raw: err.Error(), Err: err}
	}
	if errors.Is(err, ErrNoAuth) {
		return &UserError{Msg: "Нечем войти на сервер.", Hint: "Укажите файл ключа, запустите ssh-agent с ключом или включите вход по паролю в настройках сервера.", Raw: err.Error(), Err: err}
	}
	raw := err.Error()
	low := normalizeOSErr(strings.ToLower(raw))
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(low, x) {
				return true
			}
		}
		return false
	}
	route := "напрямую"
	if viaTor {
		route = "через Tor"
	}
	switch {
	case has("unable to authenticate", "no supported methods remain"):
		hint := "Проверьте, что публичный ключ добавлен в ~/.ssh/authorized_keys на сервере, или выберите вход по паролю."
		if has("[none]") {
			hint = "Сервер не предложил ни одного способа входа для этого пользователя."
		}
		return &UserError{Msg: "Сервер не принял ключ или пароль.", Hint: hint, Raw: raw, Err: err}
	case has("tor не запущен"), viaTor && has("connection refused") && has("127.0.0.1:9050", "127.0.0.1:9150", "socks"):
		return &UserError{Msg: "Tor не запущен.", Hint: transport.TorStartHint(), Raw: raw, Err: err}
	case has("general socks server failure"):
		hint := "Через Tor такое бывает: подождите минуту и попробуйте снова."
		if has(".onion") {
			hint = "Для .onion это значит, что адрес неверный, сервис выключен или ещё не опубликовал себя в сети Tor."
		}
		return &UserError{Msg: "Tor не смог достучаться до сервера.", Hint: hint, Raw: raw, Err: err}
	case has("host unreachable", "ttl expired"):
		return &UserError{Msg: "Сервер недоступен из сети Tor.", Hint: "Возможно, сервер или его сеть блокирует адреса Tor. Попробуйте другой маршрут.", Raw: raw, Err: err}
	case has("i/o timeout", "deadline exceeded", "timed out"):
		hint := "Проверьте адрес и порт, а также фаервол на сервере."
		if viaTor {
			hint = "Соединение через Tor бывает медленным: попробуйте ещё раз или увеличьте таймаут подключения в настройках."
		}
		return &UserError{Msg: "Сервер не ответил вовремя (подключение " + route + ").", Hint: hint, Raw: raw, Err: err}
	case has("connection refused"):
		return &UserError{Msg: "Сервер отклонил соединение.", Hint: "На этом порту никто не слушает: проверьте порт SSH и фаервол.", Raw: raw, Err: err}
	case has("connection reset", "broken pipe", "eof"):
		return &UserError{Msg: "Сервер оборвал соединение.", Hint: "Так бывает при бане адреса (fail2ban) или при перезапуске sshd. Подождите и попробуйте снова.", Raw: raw, Err: err}
	case has("no such host", "server misbehaving", "lookup "):
		return &UserError{Msg: "Не удалось найти адрес сервера по имени.", Hint: "Проверьте написание. Через Tor и прокси имена резолвит сама сеть Tor, через прямое подключение — ваш DNS.", Raw: raw, Err: err}
	case has("no route to host", "network is unreachable"):
		return &UserError{Msg: "Нет сетевого пути к серверу.", Hint: "Проверьте интернет и адрес сервера.", Raw: raw, Err: err}
	case has("passphrase", "cannot decode encrypted private key"):
		return &UserError{Msg: "Не удалось расшифровать ключ.", Hint: "Проверьте пароль от файла ключа.", Raw: raw, Err: err}
	case has("no such file", "permission denied") && has("key", "ключ"):
		return &UserError{Msg: "Не удалось прочитать файл ключа.", Hint: "Проверьте путь к ключу в настройках сервера.", Raw: raw, Err: err}
	case has("handshake failed"):
		return &UserError{Msg: "Не удалось установить SSH-соединение.", Hint: "Сервер ответил, но рукопожатие не состоялось: возможно, на порту не SSH или не совпали алгоритмы.", Raw: raw, Err: err}
	}
	return &UserError{Msg: "Не удалось подключиться (" + route + ").", Raw: raw, Err: err}
}

// windowsPhrases maps Winsock / Win32 error texts to the POSIX wording the
// rules above look for, so the same explanation shows on Windows.
var windowsPhrases = [][2]string{
	{"actively refused", "connection refused"},
	{"forcibly closed by the remote host", "connection reset"},
	{"established connection was aborted", "connection reset"},
	{"did not properly respond after a period of time", "i/o timeout"},
	{"attempted to an unreachable network", "network is unreachable"},
	{"attempted to an unreachable host", "no route to host"},
	{"the system cannot find the file specified", "no such file"},
	{"the system cannot find the path specified", "no such file"},
	{"access is denied", "permission denied"},
	{"no such host is known", "no such host"},
}

func normalizeOSErr(low string) string {
	for _, p := range windowsPhrases {
		if strings.Contains(low, p[0]) {
			low += " " + p[1]
		}
	}
	return low
}
