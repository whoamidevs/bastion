package sshx

import (
	"errors"
	"strings"
	"testing"
)

// Winsock error texts must get the same plain-language explanation as POSIX ones.
func TestHumanizeWindowsErrors(t *testing.T) {
	cases := map[string]string{
		"dial tcp 10.0.0.1:22: connectex: No connection could be made because the target machine actively refused it.":                               "Сервер отклонил соединение.",
		"read tcp 10.0.0.2:5000->10.0.0.1:22: wsarecv: An existing connection was forcibly closed by the remote host.":                               "Сервер оборвал соединение.",
		"dial tcp 10.0.0.1:22: connectex: A socket operation was attempted to an unreachable network.":                                               "Нет сетевого пути к серверу.",
		"tor 127.0.0.1:9050 → x:22: dial tcp 127.0.0.1:9050: connectex: No connection could be made because the target machine actively refused it.": "Tor не запущен.",
	}
	for raw, want := range cases {
		got := Humanize(errors.New(raw), strings.Contains(raw, "tor "))
		if !strings.HasPrefix(got.Error(), want) {
			t.Errorf("%q\n got %q\nwant prefix %q", raw, got.Error(), want)
		}
	}
}
