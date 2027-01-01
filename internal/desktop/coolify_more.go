package desktop

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// CoolifyTemplate is one ready-made service Coolify can install by name.
type CoolifyTemplate struct {
	Key      string `json:"key"`
	Slogan   string `json:"slogan,omitempty"`
	Category string `json:"category,omitempty"`
	Docs     string `json:"docs,omitempty"`
}

// The API can create a ready-made service but cannot list them; the catalog
// is a file inside the coolify container, so it always matches the version
// installed on this server.
const coolifyCatalogScript = `export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
docker inspect --type container coolify >/dev/null 2>&1 || { echo 'BASTION_NO_COOLIFY'; exit 0; }
code=$(cat <<'BASTION_PHP'
foreach (["service-templates-latest.json", "service-templates.json"] as $f) {
  $p = "/var/www/html/templates/" . $f;
  if (! is_file($p)) continue;
  $all = json_decode(file_get_contents($p), true);
  if (! is_array($all)) continue;
  $out = [];
  foreach ($all as $k => $t) {
    $out[] = ["key" => (string) $k, "slogan" => (string) ($t["slogan"] ?? ""), "category" => (string) ($t["category"] ?? ""), "docs" => (string) ($t["documentation"] ?? "")];
  }
  echo "BASTION_CATALOG=" . json_encode($out) . PHP_EOL;
  break;
}
BASTION_PHP
)
docker exec coolify php -r "$code" 2>&1
`

func parseCoolifyCatalog(out string) []CoolifyTemplate {
	for _, ln := range strings.Split(out, "\n") {
		js, ok := strings.CutPrefix(strings.TrimSpace(ln), "BASTION_CATALOG=")
		if !ok {
			continue
		}
		var list []CoolifyTemplate
		if json.Unmarshal([]byte(js), &list) != nil {
			return nil
		}
		for i := range list {
			// Only links a browser may open.
			if !strings.HasPrefix(list[i].Docs, "https://") {
				list[i].Docs = ""
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
		return list
	}
	return nil
}

// CoolifyCatalog lists the ready-made services this Coolify can install.
func (a *App) CoolifyCatalog(id string) ([]CoolifyTemplate, error) {
	c, err := a.client(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(coolifyCatalogScript))
	if err != nil {
		return nil, err
	}
	list := parseCoolifyCatalog(r.Stdout)
	if len(list) == 0 {
		raw := strings.TrimSpace(r.Stdout + r.Stderr)
		if len(raw) > 800 {
			raw = raw[:800]
		}
		return nil, &sshx.UserError{Msg: "Не удалось прочитать каталог готовых сервисов.", Hint: "Название сервиса можно ввести вручную.", Raw: raw}
	}
	return list, nil
}

// CoolifyKey is a key made for Coolify; the private half is never returned.
type CoolifyKey struct {
	UUID   string `json:"uuid"`
	Public string `json:"public"`
}

func newCoolifyKey(comment string) (private, public string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return "", "", err
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(block)), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))) + " " + comment, nil
}

// CoolifyNewKey makes an SSH key and gives it to Coolify. The private half goes
// straight there and is kept nowhere else; the public half is returned so the
// user can add it to a server or a repository.
func (a *App) CoolifyNewKey(id, name string) (CoolifyKey, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\n\r") {
		return CoolifyKey{}, errors.New("введите название ключа")
	}
	private, public, err := newCoolifyKey("coolify")
	if err != nil {
		return CoolifyKey{}, err
	}
	body, _ := json.Marshal(map[string]string{"name": name, "description": "Создан в Bastion Terminal", "private_key": private})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, flag, err := a.coolifyAsk(ctx, id, []coolifyCall{{name: "key", method: "POST", path: "/security/keys", body: string(body)}})
	if err != nil {
		return CoolifyKey{}, err
	}
	if flag != "" {
		return CoolifyKey{}, errors.New("Coolify на сервере недоступен")
	}
	ans := res["key"]
	if coolifyProblem(ans) != "" {
		return CoolifyKey{}, coolifyFail(ans)
	}
	var made struct {
		UUID string `json:"uuid"`
	}
	_ = json.Unmarshal([]byte(ans.body), &made)
	a.mu.Lock()
	server := ""
	if s := a.sess(id); s != nil {
		server = s.server.Name
	}
	a.mu.Unlock()
	_ = a.journal.Append(journal.Entry{Server: server, ServerID: id, Event: "coolify", Detail: "создан SSH-ключ для Coolify «" + name + "»"})
	return CoolifyKey{UUID: made.UUID, Public: public}, nil
}

// coolifyWhatMore names the changing requests of the newer screens; "" when
// the request is not one of them. p is the path split by "/".
func coolifyWhatMore(method string, p []string) string {
	at := func(i int) string {
		if i < len(p) {
			return p[i]
		}
		return ""
	}
	last := at(len(p) - 1)
	made := func(one string) string {
		switch method {
		case "POST", "PUT":
			return "добавлено: " + one
		case "DELETE":
			return "удалено: " + one
		}
		return "изменено: " + one
	}
	shared := func(where string) string { return made("общая переменная " + where) }
	switch at(0) {
	case "applications", "databases", "services":
		switch at(2) {
		case "storages":
			switch {
			case at(4) == "backups" && last == "run":
				return "запущена копия тома"
			case at(4) == "backups" && method == "DELETE":
				return "удалено расписание копий тома"
			case at(4) == "backups":
				return "задано расписание копий тома"
			}
			return made("том или файл")
		case "scheduled-tasks":
			if last == "execute" {
				return "запущена задача"
			}
			return made("задача по расписанию")
		case "tags":
			return made("метка ресурса")
		case "move":
			return "ресурс перенесён в другое окружение"
		case "clone":
			return "создана копия ресурса"
		case "rollback":
			return "возврат к прежней версии"
		case "destinations":
			return made("дополнительный сервер приложения")
		case "previews":
			return made("предпросмотр")
		case "imports":
			return "восстановление базы из копии"
		case "backups":
			if at(4) == "executions" && method == "DELETE" {
				return "удалена резервная копия"
			}
		case "applications", "databases":
			if len(p) == 4 && method == "PATCH" {
				return "изменены настройки части сервиса"
			}
			if at(4) == "imports" {
				return "восстановление базы из копии"
			}
		}
	case "servers":
		switch at(2) {
		case "":
			return made("сервер")
		case "proxy":
			if last == "restart" {
				return "перезапуск прокси"
			}
			return "изменены настройки прокси"
		case "docker-cleanup":
			if last == "run" {
				return "очистка Docker"
			}
			return "изменены настройки очистки Docker"
		case "sentinel":
			return "изменены настройки наблюдения за сервером"
		case "log-drains":
			return "изменена отправка логов"
		case "cloudflare-tunnel":
			return "изменены настройки Cloudflare Tunnel"
		case "registries":
			if last == "check" {
				return "проверка входа в реестр образов"
			}
			return made("вход в реестр образов")
		case "destinations":
			return made("сеть Docker")
		case "host-key":
			return "сброшен запомненный ключ сервера"
		case "envs":
			return shared("сервера")
		}
	case "projects":
		if at(2) == "envs" {
			return shared("проекта")
		}
		if at(2) == "environments" && at(4) == "envs" {
			return shared("окружения")
		}
	case "team":
		if at(1) == "envs" {
			return shared("команды")
		}
		return "изменены настройки команды"
	case "destinations":
		return made("сеть Docker")
	case "security":
		if at(1) == "keys" {
			return made("SSH-ключ в Coolify")
		}
	case "s3-storages":
		if last == "validate" {
			return "проверка хранилища копий"
		}
		return made("хранилище копий")
	case "github-apps":
		return made("подключение GitHub")
	case "gitlab-apps":
		return made("подключение GitLab")
	case "notifications":
		return "изменены уведомления"
	case "tags":
		return made("метка")
	case "deploy":
		return "деплой по метке"
	}
	return ""
}
