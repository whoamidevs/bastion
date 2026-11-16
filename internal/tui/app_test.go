package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"bastion/internal/config"
	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/playbook"
	"bastion/internal/security"
	"bastion/internal/sshx"
	"bastion/internal/stats"
	"bastion/playbooks"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "sshtest", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BASTION_HOME", dir)
	paths, err := config.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	store, err := inventory.Open(paths.Inventory)
	if err != nil {
		t.Fatal(err)
	}
	hk, _ := sshx.NewHostKeyStore(paths.KnownHosts)
	cat, err := playbook.NewCatalog(playbooks.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	sv, _ := store.Upsert(inventory.Server{Name: "web-1", Host: "10.0.0.1", Port: 22, User: "root", Group: "prod", UseAgent: true, LastScore: 42, Tags: []string{"web"}})
	_, _ = store.Upsert(inventory.Server{Name: "tor-box", Host: "abc.onion", Port: 22, User: "root", Route: "tor", Group: "lab", AskPassword: true})
	jr := journal.Open(paths.Journal)
	_ = jr.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "connect", Detail: "auth=key"})
	_ = jr.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: "sysctl", Event: "apply", Detail: "start"})
	a := New(Deps{Paths: paths, Settings: config.Default(), Store: store, HostKeys: hk, Journal: jr, Catalog: cat, Version: "test"})
	a.SetSender(func(tea.Msg) {})

	// Populate a live-looking session without a network.
	s := a.sess(sv.ID)
	env := stats.ParseEnv(fixture(t, "env-ubuntu.txt"))
	env.CheckedAt = time.Now()
	s.env = &env
	prev, err := stats.Parse(fixture(t, "stats-ubuntu.txt"), nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := stats.Parse(fixture(t, "stats-ubuntu.txt"), prev)
	if err != nil {
		t.Fatal(err)
	}
	s.snap = snap
	s.state = "online"
	s.findings, s.score = security.Evaluate(fixture(t, "security-fresh.txt"), &env, inventory.Direct)
	s.assessed = time.Now()
	s.logs = "2026-11-17T10:00:01+0000 web-1 sshd[1]: Accepted publickey for root\n2026-11-17T10:00:02+0000 web-1 sshd[2]: Failed password for invalid user admin"
	return a
}

func press(a *App, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEscape}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		a.Update(msg)
	}
}

func dump(t *testing.T, name, view string) {
	t.Helper()
	dir := os.Getenv("BASTION_RENDER_DIR")
	if dir == "" {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, name+".txt"), []byte(stripANSI(view)), 0o644)
}

func TestRenderEveryScreen(t *testing.T) {
	a := newTestApp(t)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 42})

	list := a.View()
	dump(t, "01-list", list)
	for _, want := range []string{"BASTION", "web-1", "tor-box", "via Tor", "direct", "PROD", "LAB", "Security score"} {
		if !strings.Contains(stripANSI(list), want) {
			t.Errorf("list view lacks %q", want)
		}
	}

	// Open card of the cursor row (favourites first then name: tor-box, web-1 → move down to web-1).
	press(a, "down", "enter")
	if a.screen != screenCard {
		t.Fatalf("expected card screen, got %v", a.screen)
	}
	s := a.cardSession()
	if s == nil || s.server.Name != "web-1" {
		t.Fatalf("card session %+v", s)
	}
	// Overview
	ov := stripANSI(a.View())
	dump(t, "02-overview", a.View())
	for _, want := range []string{"vps-paris-01", "CPU", "RAM", "Security score", "Последние входы"} {
		if !strings.Contains(ov, want) {
			t.Errorf("overview lacks %q", want)
		}
	}
	// Walk tabs
	names := []string{"03-stats", "04-security", "05-services", "06-logs", "07-playbooks", "08-journal"}
	wants := [][]string{
		{"Процессы по CPU", "Диски", "Сеть"},
		{"Сделать первым", "Вход только по ключам", "/100"},
		{"Слушающие порты", "failed", "fail2ban"},
		{"Accepted publickey", "journalctl"},
		{"SSH — только по ключам", "Фаервол", "dry-run"},
		{"connect", "sysctl"},
	}
	for i, n := range names {
		press(a, "right")
		v := stripANSI(a.View())
		dump(t, n, a.View())
		for _, w := range wants[i] {
			if !strings.Contains(v, w) {
				t.Errorf("%s lacks %q", n, w)
			}
		}
	}
	// Security tab: cursor movement + fix jumps to playbooks
	press(a, "3", "down", "down", "f")
	if a.card.tab != tabPlaybooks && !strings.Contains(a.status, "плейбук") {
		t.Errorf("fix should open playbooks tab or explain, tab=%d status=%q", a.card.tab, a.status)
	}
	// Playbook list selection renders details for the selected playbook
	press(a, "6")
	pbv := stripANSI(a.View())
	dump(t, "09-playbook-detail", a.View())
	if !strings.Contains(pbv, "Шаги") || !strings.Contains(pbv, "Переменные") {
		t.Errorf("playbook detail missing sections")
	}
	// Narrow layout
	a.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	press(a, "1")
	dump(t, "10-overview-narrow", a.View())
	if !strings.Contains(stripANSI(a.View()), "vps-paris-01") {
		t.Error("narrow overview broken")
	}
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 42})
	// Back to list, open wizard
	press(a, "esc", "a")
	if a.screen != screenWizard {
		t.Fatal("wizard not opened")
	}
	press(a, "n", "e", "w", "tab", "1", ".", "2", ".", "3", ".", "4")
	wz := stripANSI(a.View())
	dump(t, "11-wizard", a.View())
	for _, want := range []string{"Новый сервер", "Аутентификация", "Маршрут", "Проверить соединение", "new", "1.2.3.4"} {
		if !strings.Contains(wz, want) {
			t.Errorf("wizard lacks %q", want)
		}
	}
	press(a, "esc")
	// Dialog overlay from the SSH layer (TOFU)
	reply := make(chan promptReply, 1)
	a.Update(promptMsg{kind: promptConfirm, title: "Новый сервер: 10.0.0.1", body: "Отпечаток ключа хоста (ssh-ed25519):\n\n  SHA256:abcdef\n\nДоверять и запомнить?", reply: reply})
	dv := a.View()
	dump(t, "12-dialog-tofu", dv)
	if !strings.Contains(stripANSI(dv), "SHA256:abcdef") || !strings.Contains(stripANSI(dv), "Доверять") {
		t.Error("dialog not rendered")
	}
	press(a, "y")
	select {
	case r := <-reply:
		if !r.ok {
			t.Error("expected ok reply")
		}
	default:
		t.Error("dialog did not reply")
	}
	// Secret prompt
	reply2 := make(chan promptReply, 1)
	a.Update(promptMsg{kind: promptSecret, title: "Пароль root@10.0.0.1", reply: reply2})
	press(a, "s", "3", "c", "r", "e", "t", "enter")
	select {
	case r := <-reply2:
		if r.text != "s3cret" {
			t.Errorf("secret %q", r.text)
		}
	default:
		t.Error("secret dialog did not reply")
	}
	dump(t, "13-list-after", a.View())
}

func TestOverlayKeepsWidth(t *testing.T) {
	base := strings.Repeat(strings.Repeat("x", 100)+"\n", 30)
	dlg := "┏━━━━┓\n┃ hi ┃\n┗━━━━┛"
	out := overlay(base, dlg, 100, 30)
	lines := strings.Split(out, "\n")
	if len(lines) < 30 {
		t.Fatalf("lines %d", len(lines))
	}
	if !strings.Contains(out, "┃ hi ┃") {
		t.Fatal("dialog missing")
	}
}
