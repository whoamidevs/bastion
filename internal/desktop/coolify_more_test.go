package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestCoolifyCatalog(t *testing.T) {
	out := "some docker warning\n" + `BASTION_CATALOG=[{"key":"n8n","slogan":"Automation","category":"automation","docs":"https://docs.n8n.io"},{"key":"evil","slogan":"","category":"","docs":"javascript:alert(1)"}]` + "\n"
	list := parseCoolifyCatalog(out)
	if len(list) != 2 || list[0].Key != "evil" || list[1].Key != "n8n" || list[1].Slogan != "Automation" {
		t.Fatalf("catalog: %+v", list)
	}
	if list[0].Docs != "" || list[1].Docs != "https://docs.n8n.io" {
		t.Errorf("only https links may stay: %+v", list)
	}
	for _, bad := range []string{"", "BASTION_NO_COOLIFY", "BASTION_CATALOG={broken", "PHP Fatal error: x"} {
		if got := parseCoolifyCatalog(bad); len(got) != 0 {
			t.Errorf("%q gave %+v", bad, got)
		}
	}
}

// The script is run by a real shell with a stand-in for docker, so quoting
// mistakes in it show up here and not on somebody's server.
func TestCoolifyCatalogScript(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	shim := "#!/bin/sh\n[ \"$1\" = inspect ] && exit 0\n[ \"$1 $2 $3 $4\" = 'exec coolify php -r' ] || exit 9\nprintf '%s' \"$5\" > \"$OUT\"\necho 'BASTION_CATALOG=[{\"key\":\"n8n\"}]'\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	php := filepath.Join(dir, "code.php")
	cmd := exec.Command(sh, "-s")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "OUT="+php)
	cmd.Stdin = strings.NewReader(coolifyCatalogScript)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("sh cannot run the script here: %v %s", err, out)
	}
	if list := parseCoolifyCatalog(string(out)); len(list) != 1 || list[0].Key != "n8n" {
		t.Fatalf("script output %q", out)
	}
	code, _ := os.ReadFile(php)
	for _, want := range []string{`$p = "/var/www/html/templates/" . $f;`, `"BASTION_CATALOG=" . json_encode($out) . PHP_EOL`} {
		if !strings.Contains(string(code), want) {
			t.Errorf("php code lost %q:\n%s", want, code)
		}
	}
}

func TestCoolifyNewKeyPair(t *testing.T) {
	private, public, err := newCoolifyKey("coolify")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey([]byte(private))
	if err != nil {
		t.Fatalf("private key does not parse: %v", err)
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(public))
	if err != nil {
		t.Fatalf("public key does not parse: %v", err)
	}
	if string(pub.Marshal()) != string(signer.PublicKey().Marshal()) {
		t.Error("the halves do not match")
	}
	if comment != "coolify" || strings.Contains(public, "\n") {
		t.Errorf("public line %q", public)
	}
	if !strings.HasPrefix(private, "-----BEGIN OPENSSH PRIVATE KEY-----\n") || !strings.HasSuffix(private, "-----END OPENSSH PRIVATE KEY-----\n") {
		t.Error("private key is not in the form Coolify takes")
	}
}

func TestCoolifyNewKeyName(t *testing.T) {
	for _, bad := range []string{"", "  ", "a\nb", strings.Repeat("x", 101)} {
		if _, err := (&App{}).CoolifyNewKey("none", bad); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
}

func TestCoolifyWhatMore(t *testing.T) {
	cases := []struct{ method, path, want string }{
		{"POST", "/applications/a1/storages", "добавлено: том или файл"},
		{"DELETE", "/databases/d1/storages/s1", "удалено: том или файл"},
		{"POST", "/applications/a1/storages/s1/backups/b1/run", "запущена копия тома"},
		{"POST", "/services/s1/scheduled-tasks/t1/execute", "запущена задача"},
		{"POST", "/applications/a1/rollback", "возврат к прежней версии"},
		{"POST", "/databases/d1/imports", "восстановление базы из копии"},
		{"DELETE", "/databases/d1/backups/b1/executions/e1", "удалена резервная копия"},
		{"DELETE", "/databases/d1/backups/b1", "удалено расписание резервных копий"},
		{"POST", "/servers", "добавлено: сервер"},
		{"DELETE", "/servers/s1", "удалено: сервер"},
		{"POST", "/servers/s1/validate", "проверка связи с сервером"},
		{"PUT", "/servers/s1/proxy/configuration", "изменены настройки прокси"},
		{"POST", "/servers/s1/proxy/restart", "перезапуск прокси"},
		{"POST", "/servers/s1/docker-cleanup/run", "очистка Docker"},
		{"DELETE", "/servers/s1/registries/ghcr.io", "удалено: вход в реестр образов"},
		{"POST", "/team/envs", "добавлено: общая переменная команды"},
		{"PATCH", "/projects/p1/environments/e1/envs/5", "изменено: общая переменная окружения"},
		{"POST", "/security/keys", "добавлено: SSH-ключ в Coolify"},
		{"PATCH", "/notifications/telegram", "изменены уведомления"},
		{"POST", "/deploy", "деплой по метке"},
	}
	for _, c := range cases {
		if got := coolifyWhat(c.method, c.path); !strings.Contains(got, c.want) {
			t.Errorf("%s %s: %q, want %q", c.method, c.path, got, c.want)
		}
	}
}
