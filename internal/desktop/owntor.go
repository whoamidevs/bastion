package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"bastion/internal/config"
	"bastion/internal/inventory"
	"bastion/internal/sshx"
	"bastion/internal/transport"
)

// torDataDir is where the Tor shipped with Bastion keeps its state. On Windows
// that is the local profile: a roaming one is copied over the network.
func torDataDir(configDir string) string {
	if goruntime.GOOS == "windows" && os.Getenv("BASTION_HOME") == "" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, config.AppName, "Tor")
		}
	}
	return filepath.Join(configDir, "tor")
}

// needsLocalTor reports whether the route uses "the Tor of this computer"
// rather than one at an address of its own.
func needsLocalTor(rt inventory.Route) bool {
	for _, h := range rt.Hops {
		if h.Kind == inventory.HopTor && h.Addr == "" {
			return true
		}
	}
	return false
}

// torWay names how Tor joins the network, for people.
func torWay(via string) string {
	switch via {
	case "":
		return "напрямую"
	case transport.BridgesCustom:
		return "через ваши мосты"
	case "obfs4+snowflake":
		return "через мосты obfs4 и Snowflake"
	case "snowflake":
		return "через мосты Snowflake"
	default:
		return "через мосты " + via
	}
}

// ensureTor starts the Tor shipped with Bastion if the settings leave the choice
// to Bastion and no other Tor is running. own says whether that Tor is in use.
func (a *App) ensureTor(ctx context.Context, progress func(transport.TorStatus)) (own bool, err error) {
	a.mu.Lock()
	socks, mode, lines := a.settings.TorSocks, a.settings.TorBridges, a.settings.TorBridgeLines
	a.mu.Unlock()
	if a.tor == nil || socks != transport.DefaultTorSocks {
		return false, nil
	}
	if mode == "" {
		mode = transport.BridgesAuto
	}
	// Bridges chosen here mean "never without them", so another Tor, which may
	// go directly, will not do.
	if mode == transport.BridgesAuto && transport.OwnTorSocks() == "" && transport.ExternalTor() {
		return false, nil
	}
	err = a.tor.Ensure(ctx, mode, lines, progress)
	if err == nil || ctx.Err() != nil {
		return true, err
	}
	hint := "Проверьте интернет и часы компьютера: если время неверное, Tor не подключится. Если провайдер блокирует Tor, возьмите мосты у бота @GetBridgesBot в Telegram или на bridges.torproject.org и вставьте их в «Настройки → Сеть Tor»."
	if strings.Contains(strings.ToLower(err.Error()), "clock") {
		hint = "Похоже, на компьютере неверное время. Исправьте часы и попробуйте снова."
	}
	return true, &sshx.UserError{Msg: "Не удалось подключиться к сети Tor.", Hint: hint, Raw: err.Error(), Err: err}
}

// TorCheck joins the Tor network with the current settings and says how.
// Progress arrives as "tor:progress" events.
func (a *App) TorCheck() (string, error) {
	var last transport.TorStatus
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer cancel()
	own, err := a.ensureTor(ctx, func(s transport.TorStatus) {
		last = s
		a.emit("tor:progress", map[string]any{"percent": s.Percent, "way": torWay(s.Via)})
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return "", &sshx.UserError{Msg: "Сеть Tor не ответила за 7 минут.", Raw: err.Error()}
	}
	if err != nil {
		return "", err
	}
	if !own {
		a.mu.Lock()
		socks := transport.ResolveTorSocks(a.settings.TorSocks)
		a.mu.Unlock()
		if err := checkTorSocks(socks); err != nil {
			return "", err
		}
		return fmt.Sprintf("Работает. Используется Tor, который уже запущен на этом компьютере (%s).", socks), nil
	}
	if st := a.tor.Status(); st.Percent == 100 {
		last = st
	}
	return "Работает. Встроенный Tor подключён " + torWay(last.Via) + ".", nil
}
