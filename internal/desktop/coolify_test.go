package desktop

import (
	"strings"
	"testing"
)

func TestCoolifyAnswers(t *testing.T) {
	out := "@@@ version\n\"4.0.0-beta.420\"\n@@@code 200\n" +
		"@@@ applications\n" + `[{"uuid":"rz8wycsq17","name":"family-helper","fqdn":"https://fh.example.com,https://www.fh.example.com","status":"running:healthy","git_repository":"me/fh","git_branch":"main"},` +
		`{"uuid":"q1b2uvzj9c","name":"Darkgpt","status":"exited:unhealthy","build_pack":"dockercompose"}]` + "\n@@@code 200\n" +
		"@@@ services\n" + `[{"uuid":"svc1svc1","name":"plausible","applications":[{"status":"running:healthy","fqdn":"https://p.example.com"}],"databases":[{"status":"exited"}]}]` + "\n@@@code 200\n" +
		"@@@ deployments\n" + `[{"deployment_uuid":"dep12345","application_name":"family-helper","status":"in_progress","commit_message":"fix"}]` + "\n@@@code 200\n"
	res, flag := parseCoolifyAnswers(out)
	if flag != "" || len(res) != 4 || res["version"].code != 200 || res["version"].body != `"4.0.0-beta.420"` {
		t.Fatalf("answers: %q %+v", flag, res)
	}
	apps := parseCoolifyResources("application", res["applications"].body)
	if len(apps) != 2 || apps[0].Name != "Darkgpt" || apps[0].State != "stopped" || apps[0].Detail != "dockercompose" {
		t.Fatalf("apps: %+v", apps)
	}
	if a := apps[1]; a.State != "running" || a.Health != "healthy" || a.URL != "https://fh.example.com" || a.Detail != "me/fh · main" {
		t.Fatalf("app: %+v", a)
	}
	// A service with one part down is degraded and borrows a part's address.
	if s := parseCoolifyResources("service", res["services"].body); len(s) != 1 || s[0].State != "degraded" || s[0].URL != "https://p.example.com" {
		t.Fatalf("service: %+v", s)
	}
	if d := parseCoolifyDeployments(res["deployments"].body); len(d) != 1 || d[0].UUID != "dep12345" || d[0].App != "family-helper" {
		t.Fatalf("deployments: %+v", d)
	}
	if _, flag := parseCoolifyAnswers("@@@ missing\n"); flag != "missing" {
		t.Fatalf("missing: %q", flag)
	}

	for want, ans := range map[string]coolifyAnswer{
		"":          {200, "[]"},
		"token":     {401, `{"message":"Unauthenticated."}`},
		"disabled":  {403, `{"message":"You are not allowed to access the API."}`},
		"forbidden": {403, `{"message":"Missing required permissions: write"}`},
		"down":      {0, "curl: (7) Failed to connect"},
	} {
		if got := coolifyProblem(ans); got != want {
			t.Fatalf("problem(%+v) = %q, want %q", ans, got, want)
		}
	}
}

func TestCoolifyScriptAndLog(t *testing.T) {
	// The token travels on curl's standard input, never as an argument.
	s := coolifyCalls("3|secrettoken", [][2]string{{"act", "/deploy?uuid=abc123&force=true"}})
	for _, ln := range strings.Split(s, "\n") {
		if strings.Contains(ln, "secrettoken") && !strings.HasPrefix(ln, "header = ") {
			t.Fatalf("token outside the curl config: %q", ln)
		}
	}
	if !strings.Contains(coolifyCalls("t", [][2]string{{"act", "POST /applications/abc123/start"}}), "get 'act' '/applications/abc123/start' POST\n") {
		t.Fatal("a command is not sent as POST")
	}
	if !strings.Contains(s, "get 'act' '/deploy?uuid=abc123&force=true' GET\n") {
		t.Fatalf("call not quoted:\n%s", s)
	}
	if !coolifyTokenRe.MatchString("12|AbCdEf0123456789") || coolifyTokenRe.MatchString("a\"\nb c d e f g") {
		t.Fatal("token check is wrong")
	}

	l := parseCoolifyDeployLog(`{"status":"finished","logs":"[{\"output\":\"Building\",\"hidden\":false},{\"output\":\"secret step\",\"hidden\":true},{\"output\":\"Done\\n\"}]"}`)
	if l.Status != "finished" || l.Log != "Building\nDone\n" {
		t.Fatalf("deploy log: %+v", l)
	}
}

func TestCoolifyMintedToken(t *testing.T) {
	out := "Psy Shell noise\nBASTION_TOKEN=12|AbCdEf0123456789AbCdEf0123456789AbCdEf01deadbeef\n"
	m := coolifyMinted.FindStringSubmatch(out)
	if m == nil || m[1] != "12|AbCdEf0123456789AbCdEf0123456789AbCdEf01deadbeef" || !coolifyTokenRe.MatchString(m[1]) {
		t.Fatalf("token not found: %v", m)
	}
	if masked := maskCoolifyToken(out); strings.Contains(masked, "AbCdEf") {
		t.Fatalf("token leaked: %q", masked)
	}
	if coolifyMinted.MatchString("Error: Attempt to read property \"id\" on null") {
		t.Fatal("an error was taken for a token")
	}
}
