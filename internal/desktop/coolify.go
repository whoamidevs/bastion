package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"bastion/internal/journal"
	"bastion/internal/sshx"
	"bastion/internal/vault"
)

// The Coolify tab talks to Coolify's own HTTP API. Requests are made on the
// server itself (curl to 127.0.0.1 over the SSH session), so the panel does
// not have to be reachable from this computer and nothing leaves the route.
// The API token is the user's: kept in the OS keychain, sent to curl on its
// standard input, never in a command line.

// CoolifyResource is one application, database or service.
type CoolifyResource struct {
	Kind   string `json:"kind"` // application | database | service
	UUID   string `json:"uuid"`
	Name   string `json:"name"`
	State  string `json:"state"`            // running | stopped | starting | degraded | unknown
	Health string `json:"health,omitempty"` // healthy | unhealthy
	Status string `json:"status,omitempty"` // as Coolify reports it
	URL    string `json:"url,omitempty"`
	Detail string `json:"detail,omitempty"` // repository and branch, image, database engine
}

// CoolifyDeployment is a deploy that is queued or running right now.
type CoolifyDeployment struct {
	UUID    string `json:"uuid"`
	App     string `json:"app"`
	Status  string `json:"status"`
	Commit  string `json:"commit,omitempty"`
	Started string `json:"started,omitempty"`
}

// CoolifyView is everything the Coolify tab shows.
type CoolifyView struct {
	Installed   bool                `json:"installed"`
	HasToken    bool                `json:"has_token"`
	OK          bool                `json:"ok"`                // the API answered with this token
	Problem     string              `json:"problem,omitempty"` // token | disabled | forbidden | down | curl
	Error       string              `json:"error,omitempty"`   // what Coolify said
	Version     string              `json:"version,omitempty"`
	Resources   []CoolifyResource   `json:"resources"`
	Deployments []CoolifyDeployment `json:"deployments"`
	At          time.Time           `json:"at"`
}

// CoolifyDeployLog is the progress of one deploy.
type CoolifyDeployLog struct {
	Status string `json:"status"`
	Log    string `json:"log"`
}

const coolifyTokenPrompt = "coolify-token"

var (
	coolifyTokenRe = regexp.MustCompile(`^[A-Za-z0-9|._~+/=-]{8,512}$`)
	coolifyIDRe    = regexp.MustCompile(`^[A-Za-z0-9-]{4,64}$`)
)

func coolifyToken(id string) (string, bool) {
	t, ok, err := vault.Get(secretKey(id, coolifyTokenPrompt))
	return t, err == nil && ok && t != ""
}

// CoolifySetToken remembers the API token for this server in the OS keychain.
func (a *App) CoolifySetToken(id, token string) error {
	token = strings.TrimSpace(token)
	if !coolifyTokenRe.MatchString(token) {
		return errors.New("это не похоже на токен Coolify: скопируйте его целиком, без пробелов")
	}
	if err := vault.Set(secretKey(id, coolifyTokenPrompt), token); err != nil {
		return &sshx.UserError{Msg: "Не удалось сохранить токен " + vault.In() + ".", Raw: err.Error(), Err: err}
	}
	return nil
}

// CoolifyForgetToken removes the remembered API token.
func (a *App) CoolifyForgetToken(id string) error {
	return vault.Delete(secretKey(id, coolifyTokenPrompt))
}

// coolifyCalls builds the script that asks the API for each path. Every answer
// is printed as "@@@ <name>", the body, then "@@@code <http status>".
func coolifyCalls(token string, calls [][2]string) string {
	var b strings.Builder
	b.WriteString(`export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
docker inspect --type container coolify >/dev/null 2>&1 || [ -e /data/coolify/source/docker-compose.yml ] || { echo '@@@ missing'; exit 0; }
command -v curl >/dev/null 2>&1 || { echo '@@@ nocurl'; exit 0; }
port=$(docker port coolify 8080/tcp 2>/dev/null | sed -n '1s/.*://p')
[ -n "$port" ] || port=8000
base="http://127.0.0.1:$port/api/v1"
get() {
printf '@@@ %s\n' "$1"
curl -sS -m 30 -K - -X "${3:-GET}" -H 'Accept: application/json' -w '\n@@@code %{http_code}\n' "$base$2" 2>&1 <<'BASTION_K'
header = "Authorization: Bearer ` + token + `"
BASTION_K
}
`)
	for _, c := range calls {
		// "POST /path" sends a command; a bare path only reads.
		method, path := "GET", c[1]
		if rest, ok := strings.CutPrefix(path, "POST "); ok {
			method, path = "POST", rest
		}
		b.WriteString("get " + sshx.ShellQuote(c[0]) + " " + sshx.ShellQuote(path) + " " + method + "\n")
	}
	return b.String()
}

type coolifyAnswer struct {
	code int
	body string
}

func parseCoolifyAnswers(out string) (map[string]coolifyAnswer, string) {
	res := map[string]coolifyAnswer{}
	cur := ""
	var buf []string
	for _, ln := range strings.Split(out, "\n") {
		switch {
		case ln == "@@@ missing" || ln == "@@@ nocurl":
			return res, strings.TrimPrefix(ln, "@@@ ")
		case strings.HasPrefix(ln, "@@@code "):
			code, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(ln, "@@@code ")))
			res[cur] = coolifyAnswer{code, strings.TrimSpace(strings.Join(buf, "\n"))}
			cur, buf = "", nil
		case strings.HasPrefix(ln, "@@@ "):
			cur, buf = strings.TrimPrefix(ln, "@@@ "), nil
		default:
			buf = append(buf, ln)
		}
	}
	return res, ""
}

func (a *App) coolifyAsk(ctx context.Context, id string, calls [][2]string) (map[string]coolifyAnswer, string, error) {
	c, err := a.client(id)
	if err != nil {
		return nil, "", err
	}
	token, _ := coolifyToken(id)
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(coolifyCalls(token, calls)))
	if err != nil {
		return nil, "", err
	}
	res, flag := parseCoolifyAnswers(r.Stdout)
	return res, flag, nil
}

// coolifyMessage pulls Coolify's own words out of an error answer.
func coolifyMessage(body string) string {
	var m map[string]any
	if json.Unmarshal([]byte(body), &m) == nil {
		for _, k := range []string{"message", "error"} {
			if s, ok := m[k].(string); ok && s != "" {
				return s
			}
		}
	}
	if len(body) > 300 {
		body = body[:300] + "…"
	}
	return body
}

// coolifyProblem names why an answer is not usable ("" when it is).
func coolifyProblem(ans coolifyAnswer) string {
	msg := strings.ToLower(ans.body)
	switch {
	case ans.code >= 200 && ans.code < 300:
		return ""
	case ans.code == 401:
		return "token"
	case ans.code == 403 && strings.Contains(msg, "not allowed to access the api"):
		return "disabled"
	case ans.code == 403:
		return "forbidden"
	default:
		return "down"
	}
}

func coolifyStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	return ""
}

// coolifyState splits Coolify's "running:healthy" into a state the UI knows
// and the health part.
func coolifyState(status string) (state, health string) {
	s, h, _ := strings.Cut(strings.ToLower(strings.TrimSpace(status)), ":")
	switch {
	case strings.HasPrefix(s, "running"):
		state = "running"
	case strings.HasPrefix(s, "exited"), strings.HasPrefix(s, "stopped"):
		state = "stopped"
	case strings.HasPrefix(s, "starting"), strings.HasPrefix(s, "restarting"), strings.HasPrefix(s, "in_progress"):
		state = "starting"
	case strings.HasPrefix(s, "degraded"):
		state = "degraded"
	default:
		state = "unknown"
	}
	if h == "healthy" || h == "unhealthy" {
		health = h
	}
	return
}

func coolifyList(body string) []map[string]any {
	var list []map[string]any
	if json.Unmarshal([]byte(body), &list) == nil {
		return list
	}
	// Some versions wrap the list: {"data": [...]} or {"deployments": [...]}.
	var wrap map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &wrap) == nil {
		for _, k := range []string{"data", "deployments"} {
			if json.Unmarshal(wrap[k], &list) == nil && list != nil {
				return list
			}
		}
	}
	return nil
}

func firstURL(s string) string {
	s = strings.TrimSpace(strings.Split(s, ",")[0])
	if s == "" || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s
	}
	return ""
}

func parseCoolifyResources(kind, body string) []CoolifyResource {
	var out []CoolifyResource
	for _, m := range coolifyList(body) {
		r := CoolifyResource{Kind: kind, UUID: coolifyStr(m, "uuid"), Name: coolifyStr(m, "name"), Status: coolifyStr(m, "status")}
		if r.UUID == "" {
			continue
		}
		switch kind {
		case "application":
			r.URL = firstURL(coolifyStr(m, "fqdn"))
			if repo := coolifyStr(m, "git_repository"); repo != "" {
				r.Detail = repo
				if br := coolifyStr(m, "git_branch"); br != "" {
					r.Detail += " · " + br
				}
			} else {
				r.Detail = coolifyStr(m, "docker_registry_image_name", "build_pack")
			}
		case "database":
			r.Detail = coolifyStr(m, "image", "database_type", "type")
		case "service":
			r.Detail = coolifyStr(m, "service_type", "description")
			// A service is several containers: without its own status, it is
			// as healthy as its worst part.
			var parts []string
			for _, k := range []string{"applications", "databases"} {
				if subs, ok := m[k].([]any); ok {
					for _, s := range subs {
						if sm, ok := s.(map[string]any); ok {
							parts = append(parts, coolifyStr(sm, "status"))
							if r.URL == "" {
								r.URL = firstURL(coolifyStr(sm, "fqdn"))
							}
						}
					}
				}
			}
			if r.Status == "" && len(parts) > 0 {
				run, stop := 0, 0
				for _, p := range parts {
					switch st, _ := coolifyState(p); st {
					case "running":
						run++
					case "stopped":
						stop++
					}
				}
				switch {
				case run == len(parts):
					r.Status = "running"
				case stop == len(parts):
					r.Status = "exited"
				default:
					r.Status = "degraded"
				}
			}
		}
		r.State, r.Health = coolifyState(r.Status)
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func parseCoolifyDeployments(body string) []CoolifyDeployment {
	out := []CoolifyDeployment{}
	for _, m := range coolifyList(body) {
		d := CoolifyDeployment{
			UUID:    coolifyStr(m, "deployment_uuid", "uuid"),
			App:     coolifyStr(m, "application_name", "application_id"),
			Status:  coolifyStr(m, "status"),
			Commit:  coolifyStr(m, "commit_message", "commit"),
			Started: coolifyStr(m, "created_at"),
		}
		if d.UUID != "" {
			out = append(out, d)
		}
	}
	return out
}

// Coolify lists what Coolify runs on this server and the deploys in progress.
func (a *App) Coolify(id string) (CoolifyView, error) {
	v := CoolifyView{Resources: []CoolifyResource{}, Deployments: []CoolifyDeployment{}, At: time.Now()}
	_, v.HasToken = coolifyToken(id)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	calls := [][2]string{{"version", "/version"}}
	if v.HasToken {
		calls = append(calls, [2]string{"applications", "/applications"}, [2]string{"databases", "/databases"},
			[2]string{"services", "/services"}, [2]string{"deployments", "/deployments"})
	}
	res, flag, err := a.coolifyAsk(ctx, id, calls)
	if err != nil {
		return v, err
	}
	switch flag {
	case "missing":
		return v, nil
	case "nocurl":
		v.Installed, v.Problem = true, "curl"
		return v, nil
	}
	v.Installed = true
	if !v.HasToken {
		return v, nil
	}
	ver := res["version"]
	if v.Problem = coolifyProblem(ver); v.Problem != "" {
		v.Error = coolifyMessage(ver.body)
		return v, nil
	}
	v.Version = strings.Trim(ver.body, "\" \n")
	for _, k := range []string{"applications", "databases", "services"} {
		ans := res[k]
		if p := coolifyProblem(ans); p != "" {
			v.Problem, v.Error = p, coolifyMessage(ans.body)
			return v, nil
		}
		v.Resources = append(v.Resources, parseCoolifyResources(strings.TrimSuffix(k, "s"), ans.body)...)
	}
	// Deploys in progress are a bonus: a token without that right still
	// shows the list.
	if d := res["deployments"]; coolifyProblem(d) == "" {
		v.Deployments = parseCoolifyDeployments(d.body)
	}
	v.OK = true
	return v, nil
}

func coolifyKindPath(kind string) (string, bool) {
	switch kind {
	case "application":
		return "/applications/", true
	case "database":
		return "/databases/", true
	case "service":
		return "/services/", true
	}
	return "", false
}

// coolifyFail turns a refused request into an error in plain words.
func coolifyFail(ans coolifyAnswer) error {
	e := &sshx.UserError{Msg: "Coolify не выполнил команду.", Raw: fmt.Sprintf("HTTP %d: %s", ans.code, coolifyMessage(ans.body))}
	switch coolifyProblem(ans) {
	case "token":
		e.Msg, e.Hint = "Coolify не принял токен.", "Он отозван или введён с ошибкой: задайте новый во вкладке Coolify."
	case "disabled":
		e.Msg, e.Hint = "В Coolify выключен доступ по API.", "Включите «API Access» в настройках Coolify."
	case "forbidden":
		e.Msg, e.Hint = "У токена не хватает прав на это действие.", "Создайте в Coolify токен с правами на запись и деплой."
	}
	if ans.code == 0 {
		e.Msg, e.Hint = "Coolify не ответил.", "Проверьте, что контейнер coolify запущен."
	}
	return e
}

// CoolifyAction starts, stops, restarts or deploys one resource. For deploy
// it returns the uuid of the new deployment when Coolify names it.
func (a *App) CoolifyAction(id, kind, uuid, action string) (string, error) {
	base, ok := coolifyKindPath(kind)
	if !ok || !coolifyIDRe.MatchString(uuid) {
		return "", errors.New("некорректный ресурс Coolify")
	}
	var path string
	switch action {
	case "start", "stop", "restart":
		path = base + uuid + "/" + action
	case "deploy", "rebuild":
		if kind != "application" {
			return "", errors.New("деплой есть только у приложений")
		}
		path = "/deploy?uuid=" + uuid
		if action == "rebuild" {
			path += "&force=true"
		}
	default:
		return "", fmt.Errorf("неизвестное действие %q", action)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Current Coolify takes commands only as POST; older releases only as GET.
	res, _, err := a.coolifyAsk(ctx, id, [][2]string{{"act", "POST " + path}})
	if err == nil && (res["act"].code == 405 || res["act"].code == 404) {
		res, _, err = a.coolifyAsk(ctx, id, [][2]string{{"act", path}})
	}
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	server := ""
	if s := a.sess(id); s != nil {
		server = s.server.Name
	}
	a.mu.Unlock()
	ans := res["act"]
	if coolifyProblem(ans) != "" {
		_ = a.journal.Append(journal.Entry{Server: server, ServerID: id, Event: "coolify", Detail: action + " " + uuid + ": ошибка: " + coolifyMessage(ans.body)})
		return "", coolifyFail(ans)
	}
	_ = a.journal.Append(journal.Entry{Server: server, ServerID: id, Event: "coolify", Detail: action + " " + kind + " " + uuid})
	var reply struct {
		Deployments []struct {
			UUID string `json:"deployment_uuid"`
		} `json:"deployments"`
		UUID string `json:"deployment_uuid"`
	}
	_ = json.Unmarshal([]byte(ans.body), &reply)
	if len(reply.Deployments) > 0 {
		return reply.Deployments[0].UUID, nil
	}
	return reply.UUID, nil
}

// CoolifyLogs returns the last lines an application printed.
func (a *App) CoolifyLogs(id, uuid string, lines int) (string, error) {
	if !coolifyIDRe.MatchString(uuid) {
		return "", errors.New("некорректный ресурс Coolify")
	}
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, _, err := a.coolifyAsk(ctx, id, [][2]string{{"logs", "/applications/" + uuid + "/logs?lines=" + strconv.Itoa(lines)}})
	if err != nil {
		return "", err
	}
	ans := res["logs"]
	if coolifyProblem(ans) != "" {
		return "", coolifyFail(ans)
	}
	var m struct {
		Logs string `json:"logs"`
	}
	if json.Unmarshal([]byte(ans.body), &m) != nil {
		return ans.body, nil
	}
	return m.Logs, nil
}

// parseCoolifyDeployLog reads a deployment: its status and what the build
// printed. Coolify keeps the log as a JSON list inside a string field.
func parseCoolifyDeployLog(body string) CoolifyDeployLog {
	var m map[string]any
	if json.Unmarshal([]byte(body), &m) != nil {
		return CoolifyDeployLog{Log: body}
	}
	out := CoolifyDeployLog{Status: coolifyStr(m, "status")}
	var entries []map[string]any
	switch l := m["logs"].(type) {
	case string:
		if json.Unmarshal([]byte(l), &entries) != nil {
			out.Log = l
		}
	case []any:
		for _, e := range l {
			if em, ok := e.(map[string]any); ok {
				entries = append(entries, em)
			}
		}
	}
	var b strings.Builder
	for _, e := range entries {
		if hidden, _ := e["hidden"].(bool); hidden {
			continue
		}
		if s := coolifyStr(e, "output"); s != "" {
			b.WriteString(strings.TrimRight(s, "\n"))
			b.WriteByte('\n')
		}
	}
	if b.Len() > 0 {
		out.Log = b.String()
	}
	return out
}

// CoolifyDeployLog returns how one deploy is going.
func (a *App) CoolifyDeployLog(id, uuid string) (CoolifyDeployLog, error) {
	if !coolifyIDRe.MatchString(uuid) {
		return CoolifyDeployLog{}, errors.New("некорректный деплой Coolify")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, _, err := a.coolifyAsk(ctx, id, [][2]string{{"dep", "/deployments/" + uuid}})
	if err != nil {
		return CoolifyDeployLog{}, err
	}
	ans := res["dep"]
	if coolifyProblem(ans) != "" {
		return CoolifyDeployLog{}, coolifyFail(ans)
	}
	return parseCoolifyDeployLog(ans.body), nil
}

// coolifyMintScript asks Coolify itself (its own PHP console inside the
// coolify container) to issue an API token for the first administrator, the
// same way the "Keys & Tokens" page does, and switches the API on. The token
// is printed once on standard output and goes straight to the keychain.
const coolifyMintScript = `export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
docker inspect --type container coolify >/dev/null 2>&1 || { echo 'BASTION_NO_COOLIFY'; exit 0; }
code=$(cat <<'BASTION_PHP'
$u = \App\Models\User::orderBy("id")->first();
$team = $u->teams()->orderBy("id")->first();
session(["currentTeam" => $team]);
try { $s = \App\Models\InstanceSettings::query()->first(); if ($s && ! $s->is_api_enabled) { $s->is_api_enabled = true; $s->save(); } } catch (\Throwable $e) { echo "BASTION_API_NOTE=" . $e->getMessage() . PHP_EOL; }
$t = $u->createToken("Bastion", ["read", "write", "deploy"]);
echo "BASTION_TOKEN=" . $t->plainTextToken . PHP_EOL;
BASTION_PHP
)
docker exec coolify php artisan tinker --execute="$code" 2>&1
`

var coolifyMinted = regexp.MustCompile(`(?m)^BASTION_TOKEN=(\S+)\s*$`)

// maskCoolifyToken keeps a freshly made token out of error texts and logs.
func maskCoolifyToken(s string) string {
	return coolifyMinted.ReplaceAllString(s, "BASTION_TOKEN=••••••")
}

// CoolifyCreateToken makes an API token on the server and remembers it in the
// keychain; nobody has to copy it by hand. It also turns on Coolify's API.
func (a *App) CoolifyCreateToken(id string) error {
	c, err := a.client(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(coolifyMintScript))
	if err != nil {
		return err
	}
	a.mu.Lock()
	server := ""
	if s := a.sess(id); s != nil {
		server = s.server.Name
	}
	a.mu.Unlock()
	if strings.Contains(r.Stdout, "BASTION_NO_COOLIFY") {
		return errors.New("контейнер coolify на сервере не найден")
	}
	m := coolifyMinted.FindStringSubmatch(r.Stdout)
	if m == nil || !coolifyTokenRe.MatchString(m[1]) {
		out := strings.TrimSpace(maskCoolifyToken(r.Stdout + r.Stderr))
		if len(out) > 1500 {
			out = out[len(out)-1500:]
		}
		_ = a.journal.Append(journal.Entry{Server: server, ServerID: id, Event: "coolify", Detail: "создание токена: ошибка"})
		return &sshx.UserError{Msg: "Coolify не создал токен.", Hint: "Создайте его вручную в панели Coolify и вставьте в поле ниже.", Raw: out}
	}
	if err := vault.Set(secretKey(id, coolifyTokenPrompt), m[1]); err != nil {
		return &sshx.UserError{Msg: "Токен создан, но сохранить его " + vault.In() + " не удалось.", Hint: "Удалите токен «Bastion» в панели Coolify и попробуйте снова.", Raw: err.Error(), Err: err}
	}
	_ = a.journal.Append(journal.Entry{Server: server, ServerID: id, Event: "coolify", Detail: "создан токен «Bastion» (чтение, запись, деплой), доступ по API включён"})
	return nil
}
