package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/security"
)

// sample builds a report from the real catalogue with a mix of statuses.
func sample() Report {
	var fs []security.Finding
	for i, c := range security.Checks {
		st := security.StatusPass
		ev := "всё в порядке"
		switch {
		case c.ID == "ssh.password_auth":
			st, ev = security.StatusFail, "PasswordAuthentication yes (sshd -T)"
		case c.ID == "fw.enabled":
			st, ev = security.StatusFail, "фаервол не установлен | nft пуст"
		case c.ID == "usr.sudo_nopasswd":
			st, ev = security.StatusWarn, "NOPASSWD: ALL у deploy"
		case c.ID == "usr.empty_password":
			st, ev = security.StatusUnknown, "/etc/shadow доступен только root"
		case c.Severity == security.SevInfo:
			st, ev = security.StatusInfo, "сведения\nв две строки"
		case i%7 == 0:
			st, ev = security.StatusFail, "не так"
		}
		fs = append(fs, security.Finding{Check: c, Status: st, Evidence: ev})
	}
	fs = append(fs, security.Finding{Check: security.TorExitRisk, Status: security.StatusWarn, Evidence: "fail2ban активен, маршрут через Tor", Detail: "подробности"})
	security.SortFindings(fs)
	return Report{
		GeneratedAt:      time.Date(2026, 11, 17, 10, 30, 15, 0, time.UTC),
		Server:           inventory.Server{ID: "ab12", Name: "web prod/01", Host: "203.0.113.10", Port: 2222, User: "admin", Route: "tor", Tags: []string{"prod"}, KeyFile: "/home/me/.ssh/id_ed25519", HostKey: "SHA256:xyz"},
		Env:              &inventory.Environment{Distro: "ubuntu", Version: "24.04", PrettyName: "Ubuntu 24.04.1 LTS", Kernel: "6.8.0-45-generic", PkgManager: "apt", Init: "systemd", Firewall: "none", SSHPort: 2222, Sudo: true},
		Route:            "socks5(127.0.0.1:1080) → tor",
		Findings:         fs,
		Score:            security.Rate(fs),
		PlaybookVersions: map[string]string{"ssh-hardening": "1.2.0", "firewall": "1.0.3", "fail2ban": "0.9.1"},
		BastionVersion:   "0.1.0-test",
	}
}

func TestMarkdown(t *testing.T) {
	r := sample()
	md := Markdown(r)
	must := []string{
		"# Отчёт по безопасности: web prod/01",
		"| Хост | admin@203.0.113.10:2222 |",
		"| Маршрут | socks5(127.0.0.1:1080) → tor |",
		"| ОС | Ubuntu 24.04.1 LTS (ядро 6.8.0-45-generic) |",
		"| Дата | 2026-11-17 10:30 UTC |",
		"| Bastion Terminal | 0.1.0-test |",
		"## Оценка",
		"## Сделать первым",
		"## Все проверки",
		"### Провалено (",
		"### Предупреждения (",
		"### Не удалось проверить (",
		"### Пройдено (",
		"### Информация (",
		"## Версии плейбуков",
		"| `fail2ban` | 0.9.1 |",
		"| `firewall` | 1.0.3 |",
		"| `ssh-hardening` | 1.2.0 |",
		"Плейбук: `ssh-hardening`.",
	}
	for _, m := range must {
		if !strings.Contains(md, m) {
			t.Errorf("markdown lacks %q", m)
		}
	}
	// Score line with bar.
	want := bar(r.Score.Total) + " " + itoa(r.Score.Total) + "/100"
	if !strings.Contains(md, want) {
		t.Errorf("markdown lacks score line %q", want)
	}
	// Every finding title and every category appear.
	for _, f := range r.Findings {
		if !strings.Contains(md, f.Check.Title) {
			t.Errorf("markdown lacks finding title %q", f.Check.Title)
		}
	}
	for _, c := range security.Categories {
		if !strings.Contains(md, "| "+c.Title()+" |") {
			t.Errorf("markdown lacks category row %q", c.Title())
		}
	}
	// Table-cell escaping: pipes and newlines inside evidence must not break rows.
	if !strings.Contains(md, `фаервол не установлен \| nft пуст`) || strings.Contains(md, "сведения\nв две строки") {
		t.Error("evidence not escaped for tables")
	}
	// Secrets / private paths never reach the report.
	for _, bad := range []string{"id_ed25519", "SHA256:xyz", "@@@"} {
		if strings.Contains(md, bad) {
			t.Errorf("markdown leaks %q", bad)
		}
	}
	// Priorities: top-5 fails, numbered.
	if !strings.Contains(md, "1. **Вход только по ключам**") {
		t.Error("first priority should be the critical password-auth finding")
	}
}

func TestMarkdownMinimal(t *testing.T) {
	md := Markdown(Report{Server: inventory.Server{Host: "10.0.0.1"}})
	if !strings.Contains(md, "# Отчёт по безопасности: 10.0.0.1") || !strings.Contains(md, "Критичных проблем не найдено") {
		t.Errorf("minimal report:\n%s", md)
	}
	if strings.Contains(md, "## Версии плейбуков") {
		t.Error("empty playbook table should be omitted")
	}
}

func TestJSONRoundTrip(t *testing.T) {
	r := sample()
	b, err := JSON(r)
	if err != nil {
		t.Fatal(err)
	}
	// snake_case keys, no CamelCase leaks, no secrets.
	s := string(b)
	for _, k := range []string{`"schema_version": 1`, `"generated_at"`, `"bastion_version"`, `"by_category"`, `"playbook_versions"`, `"pretty_name"`, `"priority"`, `"findings"`, `"check"`, `"evidence"`} {
		if !strings.Contains(s, k) {
			t.Errorf("json lacks %s", k)
		}
	}
	for _, bad := range []string{"GeneratedAt", "ByCategory", "KeyFile", "HostKey", "id_ed25519", "SHA256:xyz"} {
		if strings.Contains(s, bad) {
			t.Errorf("json contains %q", bad)
		}
	}
	// Stable: two renders are byte-identical.
	b2, _ := JSON(r)
	if string(b) != string(b2) {
		t.Error("json output not stable")
	}
	// Generic structure check.
	var generic map[string]any
	if err := json.Unmarshal(b, &generic); err != nil {
		t.Fatal(err)
	}
	if generic["score"].(map[string]any)["total"].(float64) != float64(r.Score.Total) {
		t.Error("score.total mismatch")
	}
	if pr := generic["priority"].([]any); len(pr) != 5 || pr[0] != "ssh.password_auth" {
		t.Errorf("priority: %v", pr)
	}

	back, err := ParseJSON(b)
	if err != nil {
		t.Fatal(err)
	}
	if !back.GeneratedAt.Equal(r.GeneratedAt) {
		t.Errorf("time: %v vs %v", back.GeneratedAt, r.GeneratedAt)
	}
	back.GeneratedAt = r.GeneratedAt
	if !reflect.DeepEqual(back.Findings, r.Findings) {
		t.Error("findings differ after round trip")
	}
	if !reflect.DeepEqual(back.Score, r.Score) || !reflect.DeepEqual(back.PlaybookVersions, r.PlaybookVersions) || !reflect.DeepEqual(back.Env, r.Env) {
		t.Error("score/env/playbooks differ after round trip")
	}
	if back.Server.Name != r.Server.Name || back.Server.Host != r.Server.Host || back.Server.Port != r.Server.Port || back.Server.KeyFile != "" {
		t.Errorf("server: %+v", back.Server)
	}
	if Markdown(back) != Markdown(r) {
		t.Error("markdown differs after round trip")
	}
	if _, err := ParseJSON([]byte(`{"schema_version": 99}`)); err == nil {
		t.Error("newer schema must be rejected")
	}
	if _, err := ParseJSON([]byte(`not json`)); err == nil {
		t.Error("garbage must be rejected")
	}
}

// Windows has no Unix modes: files there are guarded by the user profile's ACL.
var unixModes = runtime.GOOS != "windows"

func TestSave(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "reports", "nested")
	r := sample()
	md, js, err := Save(dir, r)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(md) != "web_prod_01-20261117-103015.md" || filepath.Base(js) != "web_prod_01-20261117-103015.json" {
		t.Errorf("names: %s %s", md, js)
	}
	for _, p := range []string{md, js} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if unixModes && st.Mode().Perm() != 0o600 {
			t.Errorf("%s perm %o", p, st.Mode().Perm())
		}
		if st.Size() == 0 {
			t.Errorf("%s empty", p)
		}
	}
	b, _ := os.ReadFile(js)
	if _, err := ParseJSON(b); err != nil {
		t.Error(err)
	}
	mdb, _ := os.ReadFile(md)
	if string(mdb) != Markdown(r) {
		t.Error("saved markdown differs")
	}

	// Zero time → now; empty name → host; empty dir → error.
	r2 := Report{Server: inventory.Server{Host: "203.0.113.5"}}
	md2, _, err := Save(dir, r2)
	if err != nil || !strings.HasPrefix(filepath.Base(md2), "203.0.113.5-") {
		t.Errorf("fallback name: %s %v", md2, err)
	}
	if _, _, err := Save("", r); err == nil {
		t.Error("empty dir must fail")
	}
}

func TestBar(t *testing.T) {
	cases := map[int]string{0: "░░░░░░░░░░", 100: "██████████", 82: "████████░░", 45: "█████░░░░░", -5: "░░░░░░░░░░"}
	for v, want := range cases {
		if got := bar(v); got != want {
			t.Errorf("bar(%d) = %s, want %s", v, got, want)
		}
	}
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}
