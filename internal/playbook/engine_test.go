package playbook

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/remote"
	"bastion/internal/sshx"
	"bastion/playbooks"
)

// localRunner executes commands on this machine with /bin/sh (no sudo).
type localRunner struct{ calls []string }

func (l *localRunner) Run(ctx context.Context, cmd string) (sshx.Result, error) {
	return l.RunInput(ctx, cmd, nil)
}
func (l *localRunner) RunInput(ctx context.Context, cmd string, stdin []byte) (sshx.Result, error) {
	l.calls = append(l.calls, cmd)
	c := exec.CommandContext(ctx, "/bin/sh", "-c", cmd)
	if stdin != nil {
		c.Stdin = strings.NewReader(string(stdin))
	}
	var out, errb strings.Builder
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	res := sshx.Result{Stdout: out.String(), Stderr: errb.String()}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.Code = ee.ExitCode()
			return res, nil
		}
		return res, err
	}
	return res, nil
}
func (l *localRunner) Sudo(cmd string) string { return cmd }

type okProber struct{ fail bool }

func (p okProber) KeyLogin(ctx context.Context) (remote.Runner, func(), error) {
	if p.fail {
		return nil, nil, context.DeadlineExceeded
	}
	return &localRunner{}, func() {}, nil
}

func testPlaybook(t *testing.T, root string) *Playbook {
	t.Helper()
	cfg := filepath.Join(root, "etc", "app.conf")
	yaml := `
id: test-pb
title: Test
version: "1"
category: ssh
danger: true
requires: [key_login]
files: [` + cfg + `]
verify: ["test -f ` + cfg + `"]
rollback: ["echo rolled >> ` + root + `/rollback.marker"]
vars: {mode: strict}
steps:
  - id: write
    name: write config
    stage: true
    check: grep -q '^mode={{.vars.mode}}' {{file "` + cfg + `"}}
    apply: |
      f={{file "` + cfg + `" | quote}}
      mkdir -p "$(dirname "$f")"
      printf 'mode={{.vars.mode}}\nport={{.ssh_port}}\n' > "$f"
  - id: side
    name: side effect
    apply: echo applied >> ` + root + `/side.marker
after_confirm:
  - id: post
    name: post confirm
    apply: echo post >> ` + root + `/post.marker
`
	p, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newEngine(root string, rt inventory.Route) (*Engine, *localRunner) {
	lr := &localRunner{}
	return &Engine{
		Runner:        lr,
		Facts:         Facts{Env: inventory.Environment{Distro: "ubuntu", Init: "systemd", SSHPort: 2222}, Route: rt, ClientIP: "203.0.113.7", User: "root"},
		Prober:        okProber{},
		Watchdog:      time.Minute,
		BaseDir:       filepath.Join(root, "var"),
		ForceWatchdog: "nohup",
	}, lr
}

func TestDryRun_ShowsDiffWithoutTouchingFiles(t *testing.T) {
	root := t.TempDir()
	p := testPlaybook(t, root)
	cfg := filepath.Join(root, "etc", "app.conf")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("mode=relaxed\n"), 0o644)
	e, _ := newEngine(root, inventory.Direct)
	plan, err := e.DryRun(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.NoChanges || len(plan.Blockers) != 0 {
		t.Fatalf("plan: %+v", plan)
	}
	if plan.Steps[0].Status != StatusSimulate || plan.Steps[1].Status != StatusListed {
		t.Fatalf("statuses: %s %s", plan.Steps[0].Status, plan.Steps[1].Status)
	}
	if len(plan.Diffs) != 1 || !strings.Contains(plan.Diffs[0].Diff, "+mode=strict") || !strings.Contains(plan.Diffs[0].Diff, "-mode=relaxed") || !strings.Contains(plan.Diffs[0].Diff, "+port=2222") {
		t.Fatalf("diff: %+v", plan.Diffs)
	}
	b, _ := os.ReadFile(cfg)
	if string(b) != "mode=relaxed\n" {
		t.Fatalf("dry-run modified the real file: %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "side.marker")); err == nil {
		t.Fatal("dry-run executed a non-stage step")
	}
	if entries, _ := filepath.Glob(filepath.Join(root, "var", "stage-*")); len(entries) != 0 {
		t.Fatalf("stage dir not cleaned: %v", entries)
	}
	if plan.Watchdog != "nohup" || len(plan.Warnings) == 0 {
		t.Fatalf("watchdog %s warnings %v", plan.Watchdog, plan.Warnings)
	}
}

func TestDryRun_Idempotent(t *testing.T) {
	root := t.TempDir()
	p := testPlaybook(t, root)
	cfg := filepath.Join(root, "etc", "app.conf")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("mode=strict\nport=2222\n"), 0o644)
	e, _ := newEngine(root, inventory.Direct)
	plan, err := e.DryRun(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Steps[0].Status != StatusSkipped || plan.Steps[0].Reason != "уже выполнено" {
		t.Fatalf("expected skip, got %+v", plan.Steps[0])
	}
	if len(plan.Diffs) != 0 {
		t.Fatalf("unexpected diffs %+v", plan.Diffs)
	}
}

func TestApply_Watchdog_Confirm(t *testing.T) {
	root := t.TempDir()
	p := testPlaybook(t, root)
	e, _ := newEngine(root, inventory.Direct)
	var events []Event
	e.OnEvent = func(ev Event) { events = append(events, ev) }
	ctx := context.Background()
	run, err := e.Apply(ctx, p, nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	cfg := filepath.Join(root, "etc", "app.conf")
	if b, _ := os.ReadFile(cfg); string(b) != "mode=strict\nport=2222\n" {
		t.Fatalf("config not written: %q", b)
	}
	// backup recorded absence of the file; rollback script present; watchdog armed
	if _, err := os.Stat(filepath.Join(run.Dir, "backup", cfg+".ABSENT")); err != nil {
		t.Fatalf("absent marker missing: %v", err)
	}
	pidB, err := os.ReadFile(filepath.Join(run.Dir, "watchdog.pid"))
	if err != nil {
		t.Fatalf("watchdog pid: %v", err)
	}
	if run.Confirmed || run.Deadline.IsZero() {
		t.Fatalf("run should await confirmation: %+v", run)
	}
	if st, _ := os.ReadFile(filepath.Join(run.Dir, "status")); strings.TrimSpace(string(st)) != "pending" {
		t.Fatalf("status %q", st)
	}
	pending, err := e.ListPending(ctx)
	if err != nil || len(pending) != 1 || pending[0].Playbook != "test-pb" {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	// Confirm from a "new session"
	if err := e.Confirm(ctx, run, &localRunner{}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if st, _ := os.ReadFile(filepath.Join(run.Dir, "status")); strings.TrimSpace(string(st)) != "confirmed" {
		t.Fatalf("status %q", st)
	}
	if _, err := os.Stat(filepath.Join(root, "post.marker")); err != nil {
		t.Fatal("after_confirm step did not run")
	}
	if _, err := os.Stat(filepath.Join(run.Dir, "rollback.sh")); !os.IsNotExist(err) {
		t.Fatal("rollback.sh should be removed after confirm")
	}
	// watchdog process gone
	pid := strings.TrimSpace(string(pidB))
	if out, _ := exec.Command("/bin/sh", "-c", "kill -0 "+pid+" 2>/dev/null && echo alive").Output(); strings.Contains(string(out), "alive") {
		t.Fatalf("watchdog pid %s still alive", pid)
	}
	kinds := map[string]bool{}
	for _, ev := range events {
		kinds[ev.Kind] = true
	}
	if !kinds["watchdog"] || !kinds["step_done"] {
		t.Fatalf("events: %+v", events)
	}
}

func TestApply_RollbackScriptRestoresFiles(t *testing.T) {
	root := t.TempDir()
	p := testPlaybook(t, root)
	cfg := filepath.Join(root, "etc", "app.conf")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("mode=relaxed\n"), 0o644)
	e, _ := newEngine(root, inventory.Direct)
	ctx := context.Background()
	run, err := e.Apply(ctx, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the watchdog firing: run rollback.sh directly (client is "dead").
	_ = e.runOK(ctx, cancelWatchdogScript(run))
	out, err := exec.Command("/bin/sh", filepath.Join(run.Dir, "rollback.sh")).CombinedOutput()
	if err != nil {
		t.Fatalf("rollback.sh: %v %s", err, out)
	}
	if b, _ := os.ReadFile(cfg); string(b) != "mode=relaxed\n" {
		t.Fatalf("file not restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "rollback.marker")); err != nil {
		t.Fatal("rollback command did not run")
	}
	if st, _ := os.ReadFile(filepath.Join(run.Dir, "status")); strings.TrimSpace(string(st)) != "rolled_back" {
		t.Fatalf("status %q", st)
	}
	// Running rollback again after status=rolled_back is harmless; after confirmed it is a no-op.
	os.WriteFile(filepath.Join(run.Dir, "status"), []byte("confirmed\n"), 0o600)
	os.WriteFile(cfg, []byte("mode=strict\n"), 0o644)
	exec.Command("/bin/sh", filepath.Join(run.Dir, "rollback.sh")).Run()
	if b, _ := os.ReadFile(cfg); string(b) != "mode=strict\n" {
		t.Fatal("rollback ran despite confirmed status")
	}
}

func TestApply_StepFailureRollsBack(t *testing.T) {
	root := t.TempDir()
	p := testPlaybook(t, root)
	p.Steps[1].Apply = "echo boom >&2; exit 7"
	cfg := filepath.Join(root, "etc", "app.conf")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("mode=relaxed\n"), 0o644)
	e, _ := newEngine(root, inventory.Direct)
	run, err := e.Apply(context.Background(), p, nil)
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "откат") {
		t.Fatalf("expected failure with rollback, got %v", err)
	}
	if !run.RolledBack {
		t.Fatal("run not marked rolled back")
	}
	if b, _ := os.ReadFile(cfg); string(b) != "mode=relaxed\n" {
		t.Fatalf("file not restored after failed step: %q", b)
	}
}

func TestApply_GR1_RefusesWithoutKeyLogin(t *testing.T) {
	root := t.TempDir()
	p := testPlaybook(t, root)
	e, _ := newEngine(root, inventory.Direct)
	e.Prober = okProber{fail: true}
	_, err := e.Apply(context.Background(), p, nil)
	if err == nil || !strings.Contains(err.Error(), "GR-1") {
		t.Fatalf("expected GR-1 refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "etc", "app.conf")); !os.IsNotExist(err) {
		t.Fatal("file written despite GR-1 failure")
	}
}

func TestApply_GR4_RefusesWithoutWatchdog(t *testing.T) {
	root := t.TempDir()
	p := testPlaybook(t, root)
	e, _ := newEngine(root, inventory.Direct)
	e.ForceWatchdog = "none"
	_, err := e.Apply(context.Background(), p, nil)
	if err == nil || !strings.Contains(err.Error(), "GR-4") {
		t.Fatalf("expected GR-4 refusal, got %v", err)
	}
	plan, _ := e.DryRun(context.Background(), p, nil)
	if len(plan.Blockers) == 0 {
		t.Fatal("dry-run should list the watchdog blocker")
	}
}

func TestBuiltinPlaybooksRender(t *testing.T) {
	cat, err := NewCatalog(playbooks.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.List()) < 6 {
		t.Fatalf("expected ≥6 builtin playbooks, got %d", len(cat.List()))
	}
	routes := map[string]inventory.Route{"direct": inventory.Direct, "tor": inventory.ViaTor}
	for _, p := range cat.List() {
		for name, rt := range routes {
			e, _ := newEngine(t.TempDir(), rt)
			e.Facts.Env.Docker = name == "tor"
			vars := map[string]string{"username": "alice", "pubkey": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample alice", "allow_ports": "80/tcp"}
			out, err := e.RenderAll(p, vars)
			if err != nil {
				t.Fatalf("%s via %s: %v", p.ID, name, err)
			}
			if p.ID == "fail2ban" {
				jail := out["jail.apply"]
				if name == "tor" && (strings.Contains(jail, "203.0.113.7") || !strings.Contains(jail, "maxretry = 10")) {
					t.Fatalf("GR-3 violated via tor:\n%s", jail)
				}
				if name == "direct" && (!strings.Contains(jail, "203.0.113.7") || strings.Contains(jail, "maxretry = 10")) {
					t.Fatalf("direct route should whitelist client ip:\n%s", jail)
				}
			}
			if p.ID == "firewall-ufw" && !strings.Contains(out["ssh.apply"], "ufw limit 2222/tcp") {
				t.Fatalf("GR-2: ssh port not allowed: %s", out["ssh.apply"])
			}
		}
	}
}

func TestProxyPlugin(t *testing.T) {
	cat, err := NewCatalog(playbooks.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	p, ok := cat.Get("proxy")
	if !ok {
		t.Fatal("proxy plugin missing")
	}
	if _, ok := cat.Get("proxy-remove"); !ok {
		t.Fatal("proxy-remove missing")
	}
	for _, tc := range []struct {
		vars map[string]string
		bad  int
	}{
		{map[string]string{}, 0},
		{map[string]string{"protocol": "http", "port": "8080", "login": "alice", "password": "Secret-pass.1"}, 0},
		{map[string]string{"protocol": "ftp"}, 1},
		{map[string]string{"port": "80;rm"}, 1},
		{map[string]string{"login": "Root!"}, 1},
		{map[string]string{"login": ""}, 1},
		{map[string]string{"password": "short"}, 1},
		{map[string]string{"password": "it's'quoted'pw"}, 1},
	} {
		if got := p.CheckVars(tc.vars); len(got) != tc.bad {
			t.Errorf("CheckVars(%v) = %v, want %d problems", tc.vars, got, tc.bad)
		}
	}
	if got := p.Secrets(map[string]string{"password": "Secret-pass.1"}); len(got) != 1 || got[0] != "Secret-pass.1" {
		t.Errorf("Secrets = %v", got)
	}

	e, _ := newEngine(t.TempDir(), inventory.Direct)
	for _, proto := range []string{"socks5", "http"} {
		out, err := e.RenderAll(p, map[string]string{"protocol": proto})
		if err != nil {
			t.Fatalf("%s: %v", proto, err)
		}
		want := map[string]string{"socks5": "P=1080", "http": "P=3128"}[proto]
		if !strings.Contains(out["preflight.apply"], want) {
			t.Errorf("%s: default port not %s:\n%s", proto, want, out["preflight.apply"])
		}
		for k, script := range out {
			if !strings.HasSuffix(k, ".apply") && !strings.HasSuffix(k, ".check") && !strings.HasSuffix(k, ".verify") {
				continue
			}
			cmd := exec.Command("sh", "-n")
			cmd.Stdin = strings.NewReader(script)
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s %s: shell syntax: %v %s\n%s", proto, k, err, b, script)
			}
		}
	}
	if p.Vars["login"] == "proxy" {
		t.Error(`default login "proxy" clashes with the Debian/Ubuntu system user`)
	}
	out, _ := e.RenderAll(p, map[string]string{"protocol": "socks5"})
	// When Dante is installed (brew install dante), make sure it parses the config.
	if sockd, err := exec.LookPath("sockd"); err == nil {
		script := out["socks-conf.apply"]
		body := script[strings.Index(script, "<<EOF\n")+len("<<EOF\n") : strings.LastIndex(script, "\nEOF")]
		body = strings.NewReplacer("$P", "10800", "$EXT", "lo0", "logoutput: syslog", "logoutput: stderr").Replace(body)
		conf := filepath.Join(t.TempDir(), "danted.conf")
		if err := os.WriteFile(conf, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if b, err := exec.Command(sockd, "-V", "-f", conf).CombinedOutput(); err != nil {
			t.Errorf("Dante rejects the generated config: %v\n%s", err, b)
		}
	}
	if !strings.Contains(out["socks-conf.apply"], "Bastion: proxy") || !strings.Contains(out["socks-conf.apply"], "P=1080") || !strings.Contains(out["socks-conf.apply"], "port = $P") {
		t.Errorf("dante config:\n%s", out["socks-conf.apply"])
	}
}

// Every builtin playbook explains itself in plain words, and the templates in
// the explanation render with default variables (no leftover "{{").
func TestBuiltinPlaybooksExplained(t *testing.T) {
	cat, err := NewCatalog(playbooks.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cat.List() {
		e := p.Explain.Render(Facts{Vars: p.Vars})
		if e.What == "" || e.Changes == "" || e.Risk == "" {
			t.Errorf("%s: explain needs what, changes and risk: %+v", p.ID, e)
		}
		if p.Category != "plugin-remove" && e.Why == "" {
			t.Errorf("%s: explain.why is empty", p.ID)
		}
		for _, s := range []string{e.What, e.Why, e.Changes, e.Risk} {
			if strings.Contains(s, "{{") || strings.Contains(s, "<no value>") {
				t.Errorf("%s: unrendered template in %q", p.ID, s)
			}
		}
	}
}

func TestCheckVarsRefusesShellInFreeText(t *testing.T) {
	p := &Playbook{ID: "x", Title: "x", Vars: map[string]string{"port": "2222", "users": ""}}
	if bad := p.CheckVars(map[string]string{"port": "2222", "users": "alice bob"}); len(bad) != 0 {
		t.Fatalf("plain values refused: %v", bad)
	}
	for _, v := range []string{"2222'; rm -rf /; '", "$(id)", "a\nb", "x|y"} {
		if bad := p.CheckVars(map[string]string{"port": v}); len(bad) != 1 {
			t.Errorf("%q accepted: %v", v, bad)
		}
	}
}
