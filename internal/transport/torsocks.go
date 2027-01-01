package transport

import (
	"net"
	"runtime"
	"sync"
	"time"
)

// Default Tor SOCKS ports: the tor daemon (brew/apt/Expert Bundle) listens on
// 9050, Tor Browser on 9150. On Windows Tor Browser is by far the usual way to
// have Tor, so the default endpoint falls back to it.
const (
	DefaultTorSocks    = "127.0.0.1:9050"
	TorBrowserSocks    = "127.0.0.1:9150"
	torResolveCacheTTL = 20 * time.Second
)

var torResolve struct {
	sync.Mutex
	at  time.Time
	got string
}

// ResolveTorSocks returns addr, except that the default 127.0.0.1:9050 is
// swapped for Tor Browser's 127.0.0.1:9150 when only the latter is listening.
// Bastion's own Tor, once it runs, comes before both.
// The answer is cached for a few seconds so a burst of dials probes once.
func ResolveTorSocks(addr string) string {
	if addr != DefaultTorSocks {
		return addr
	}
	if own := OwnTorSocks(); own != "" {
		return own
	}
	torResolve.Lock()
	defer torResolve.Unlock()
	if torResolve.got != "" && time.Since(torResolve.at) < torResolveCacheTTL {
		return torResolve.got
	}
	got := addr
	if !listening(addr) && listening(TorBrowserSocks) {
		got = TorBrowserSocks
	}
	torResolve.got, torResolve.at = got, time.Now()
	return got
}

// ExternalTor reports whether a Tor that Bastion did not start is running at
// one of the default addresses.
func ExternalTor() bool { return listening(DefaultTorSocks) || listening(TorBrowserSocks) }

func listening(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 700*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// TorStartHint tells the user how to start Tor on this OS.
func TorStartHint() string {
	switch runtime.GOOS {
	case "windows":
		return "Запустите Tor Browser (Bastion Terminal сам найдёт его на порту 9150) или Tor Expert Bundle, либо укажите адрес Tor SOCKS в настройках."
	case "darwin":
		return "Запустите Tor (brew services start tor) или Tor Browser, либо укажите адрес Tor SOCKS в настройках."
	default:
		return "Запустите Tor (sudo systemctl start tor) или Tor Browser, либо укажите адрес Tor SOCKS в настройках."
	}
}
