package playbook

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"bastion/internal/remote"
	"bastion/internal/sshx"
)

// DefaultBaseDir is where backups, rollback scripts and run state live on the server.
const DefaultBaseDir = "/var/backups/bastion"

// StepStatus is the outcome of one step in a plan or run.
type StepStatus string

const (
	StatusPending  StepStatus = "pending" // would be applied
	StatusSkipped  StepStatus = "skipped" // already satisfied (idempotent) or condition false
	StatusApplied  StepStatus = "applied"
	StatusFailed   StepStatus = "failed"
	StatusListed   StepStatus = "listed" // dry-run: shown but not simulated (install/restart)
	StatusSimulate StepStatus = "simulated"
)

// StepResult describes a step after planning or applying.
type StepResult struct {
	Step    Step
	Status  StepStatus
	Command string // rendered apply
	Output  string
	Err     error
	Reason  string
	Took    time.Duration
}

// FileDiff is a unified diff for one touched file.
type FileDiff struct {
	Path    string
	Diff    string
	Created bool
	Changed bool
}

// Plan is the dry-run result.
type Plan struct {
	Playbook   *Playbook
	Steps      []StepResult
	Diffs      []FileDiff
	Warnings   []string
	Blockers   []string // unmet requirements; apply is refused while non-empty
	Watchdog   string   // mechanism that would be used: systemd-run | at | nohup | none
	NoChanges  bool
	RenderedAt time.Time
}

// Event streams progress to the UI.
type Event struct {
	Kind   string // step_start, step_done, step_skip, info, warn, watchdog, rollback
	Step   string
	Text   string
	Status StepStatus
}

// Prober lets the engine open an independent key-only session (GR-1).
type Prober interface {
	// KeyLogin opens a new SSH session using public-key auth only and returns a
	// runner on it (caller closes). It must fail if key auth does not work.
	KeyLogin(ctx context.Context) (remote.Runner, func(), error)
}

// Engine applies playbooks on one server.
type Engine struct {
	Runner   remote.Runner
	Facts    Facts
	Prober   Prober
	Watchdog time.Duration
	OnEvent  func(Event)
	// Now is injectable for tests.
	Now func() time.Time
	// BaseDir overrides DefaultBaseDir (tests).
	BaseDir string
	// ForceWatchdog overrides mechanism detection (tests).
	ForceWatchdog string
}

func (e *Engine) baseDir() string {
	if e.BaseDir != "" {
		return e.BaseDir
	}
	return DefaultBaseDir
}

func (e *Engine) emit(ev Event) {
	if e.OnEvent != nil {
		e.OnEvent(ev)
	}
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// run executes a rendered command as root and returns the result.
func (e *Engine) run(ctx context.Context, cmd string) (sshx.Result, error) {
	return e.Runner.Run(ctx, e.Runner.Sudo(cmd))
}

func (e *Engine) runOK(ctx context.Context, cmd string) error {
	r, err := e.run(ctx, cmd)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return fmt.Errorf("exit %d: %s", r.Code, strings.TrimSpace(firstNonEmpty(r.Stderr, r.Stdout)))
	}
	return nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// newRunID gives a sortable, unique id like 20261117-183012-a1b2c3.
func (e *Engine) newRunID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return e.now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

// ---------------------------------------------------------------------------
// Requirements (guard rails)

func (e *Engine) checkRequirements(ctx context.Context, p *Playbook) []string {
	var blockers []string
	for _, r := range p.Requires {
		switch r {
		case "root":
			res, err := e.run(ctx, "id -u")
			if err != nil || strings.TrimSpace(res.Stdout) != "0" {
				blockers = append(blockers, "Нужны права root: войдите root или настройте sudo без пароля (NOPASSWD) для этого пользователя.")
			}
		case "systemd":
			if e.Facts.Env.Init != "systemd" {
				blockers = append(blockers, "Плейбук рассчитан на systemd, на сервере init = "+firstNonEmpty(e.Facts.Env.Init, "неизвестен")+".")
			}
		case "firewall_known":
			if fw := strings.TrimSuffix(e.Facts.Env.Firewall, ":inactive"); fw == "" || fw == "none" {
				blockers = append(blockers, "Фаервол не обнаружен (ufw/firewalld/nftables). Установите один из них или выберите плейбук установки фаервола.")
			}
		case "client_ip":
			if e.Facts.ClientIP == "" {
				blockers = append(blockers, "Не удалось определить IP клиента ($SSH_CONNECTION пуст).")
			}
		case "key_login":
			// Verified at apply time (needs a live session). In plan we only warn.
		}
	}
	return blockers
}

// verifyKeyLogin implements GR-1: a brand-new key-only session must succeed.
func (e *Engine) verifyKeyLogin(ctx context.Context) error {
	if e.Prober == nil {
		return errors.New("GR-1: нет возможности открыть проверочную сессию по ключу (Prober не задан)")
	}
	e.emit(Event{Kind: "info", Text: "GR-1: открываю новую сессию только по ключу…"})
	r, closeFn, err := e.Prober.KeyLogin(ctx)
	if err != nil {
		return fmt.Errorf("GR-1: вход по ключу НЕ работает, парольный вход не будет отключён: %w", err)
	}
	defer closeFn()
	res, err := r.Run(ctx, "echo bastion-key-ok")
	if err != nil || !strings.Contains(res.Stdout, "bastion-key-ok") {
		return fmt.Errorf("GR-1: проверочная сессия открылась, но команда не выполнилась: %v", err)
	}
	e.emit(Event{Kind: "info", Text: "GR-1: вход по ключу подтверждён"})
	return nil
}

// ---------------------------------------------------------------------------
// Dry-run

// DryRun renders the plan, simulates staged steps on copies and diffs files.
func (e *Engine) DryRun(ctx context.Context, p *Playbook, vars map[string]string) (*Plan, error) {
	facts := e.withVars(p, vars)
	plan := &Plan{Playbook: p, RenderedAt: e.now()}
	plan.Blockers = e.checkRequirements(ctx, p)
	if bad := p.CheckVars(vars); len(bad) > 0 {
		// Wrong settings: say so before touching the server at all.
		plan.Blockers = append(plan.Blockers, bad...)
		return plan, nil
	}
	if !p.AppliesTo(facts.Env.Distro) && facts.Env.Distro != "" {
		plan.Blockers = append(plan.Blockers, fmt.Sprintf("Плейбук не рассчитан на дистрибутив %s (поддерживаются: %s).", facts.Env.Distro, strings.Join(p.Distros, ", ")))
	}
	plan.Watchdog = e.watchdogMechanism(ctx)
	if p.Danger && plan.Watchdog == "none" {
		plan.Blockers = append(plan.Blockers, "На сервере нет systemd-run, at и nohup: сторожевой таймер поставить нечем, опасный плейбук применять нельзя (GR-4).")
	}
	if p.Danger && facts.Route.UsesTor() && p.Category == "bruteforce" {
		plan.Warnings = append(plan.Warnings, "Маршрут через Tor: exit-IP не будет добавлен в whitelist, fail2ban включится в мягком режиме до подтверждения (GR-3).")
	}
	for _, r := range p.Requires {
		if r == "key_login" {
			plan.Warnings = append(plan.Warnings, "Перед применением будет открыта отдельная сессия только по ключу (GR-1); без неё парольный вход не отключится.")
		}
	}

	stageDir := path.Join(e.baseDir(), "stage-"+e.newRunID())
	real := newRenderer(facts, nil)
	staged := newRenderer(facts, func(f string) string { return path.Join(stageDir, f) })

	ok, err := real.Cond("when", p.When)
	if err != nil {
		return nil, err
	}
	if !ok {
		plan.NoChanges = true
		plan.Warnings = append(plan.Warnings, "Условие плейбука не выполнено — применять нечего.")
		return plan, nil
	}

	// Stage copies of all files.
	if len(p.Files) > 0 {
		if err := e.runOK(ctx, stageCopyScript(stageDir, p.Files)); err != nil {
			plan.Warnings = append(plan.Warnings, "Не удалось подготовить копии файлов для diff: "+err.Error())
		} else {
			defer func() { _ = e.runOK(context.Background(), "rm -rf "+sshx.ShellQuote(stageDir)) }()
		}
	}

	anyChange := false
	for _, s := range p.Steps {
		s.Name = real.renderName(s)
		sr := StepResult{Step: s}
		cond, err := staged.Cond(s.ID+".when", s.When)
		if err != nil {
			return nil, err
		}
		if !cond {
			sr.Status, sr.Reason = StatusSkipped, "условие не выполнено"
			plan.Steps = append(plan.Steps, sr)
			continue
		}
		if s.Apply != "" {
			cmd, err := real.Render(s.ID+".apply", s.Apply)
			if err != nil {
				return nil, err
			}
			sr.Command = cmd
		}
		if s.Check != "" {
			chk, err := staged.Render(s.ID+".check", s.Check)
			if err != nil {
				return nil, err
			}
			if r, err := e.run(ctx, chk); err == nil && r.Code == 0 {
				sr.Status, sr.Reason = StatusSkipped, "уже выполнено"
				plan.Steps = append(plan.Steps, sr)
				continue
			}
		}
		anyChange = true
		switch {
		case s.Stage && s.Apply != "":
			cmd, err := staged.Render(s.ID+".apply.staged", s.Apply)
			if err != nil {
				return nil, err
			}
			r, err := e.run(ctx, cmd)
			if err != nil || r.Code != 0 {
				sr.Status, sr.Err = StatusFailed, fmt.Errorf("симуляция шага не удалась: %v %s", err, strings.TrimSpace(r.Stderr))
			} else {
				sr.Status = StatusSimulate
			}
		default:
			sr.Status = StatusListed
			if s.Restart != "" && s.Apply == "" {
				sr.Command = "systemctl restart " + s.Restart
			}
		}
		plan.Steps = append(plan.Steps, sr)
	}
	plan.NoChanges = !anyChange

	// Diffs
	for _, f := range p.Files {
		d, err := e.diffFile(ctx, f, path.Join(stageDir, f))
		if err != nil {
			plan.Warnings = append(plan.Warnings, "diff "+f+": "+err.Error())
			continue
		}
		if d.Changed || d.Created {
			plan.Diffs = append(plan.Diffs, d)
		}
	}
	return plan, nil
}

func (e *Engine) withVars(p *Playbook, vars map[string]string) Facts {
	f := e.Facts
	merged := map[string]string{}
	for k, v := range p.Vars {
		merged[k] = v
	}
	for k, v := range f.Vars {
		merged[k] = v
	}
	for k, v := range vars {
		merged[k] = v
	}
	f.Vars = merged
	return f
}

// stageCopyScript copies files into stageDir preserving their paths.
func stageCopyScript(stageDir string, files []string) string {
	var b strings.Builder
	b.WriteString("set -e; umask 077; mkdir -p " + sshx.ShellQuote(stageDir) + "\n")
	for _, f := range files {
		dst := path.Join(stageDir, f)
		b.WriteString("mkdir -p " + sshx.ShellQuote(path.Dir(dst)) + "\n")
		b.WriteString("if [ -e " + sshx.ShellQuote(f) + " ]; then cp -p " + sshx.ShellQuote(f) + " " + sshx.ShellQuote(dst) + "; fi\n")
	}
	return b.String()
}

func (e *Engine) diffFile(ctx context.Context, real, staged string) (FileDiff, error) {
	d := FileDiff{Path: real}
	script := fmt.Sprintf(`if [ ! -e %[2]s ]; then exit 3; fi; if [ ! -e %[1]s ]; then echo __CREATED__; cat %[2]s; exit 4; fi; diff -u --label %[1]s --label %[1]s.new %[1]s %[2]s`,
		sshx.ShellQuote(real), sshx.ShellQuote(staged))
	r, err := e.run(ctx, script)
	if err != nil {
		return d, err
	}
	switch r.Code {
	case 0:
		return d, nil
	case 1:
		d.Changed, d.Diff = true, r.Stdout
	case 3:
		return d, nil // staged copy absent: file untouched and never existed
	case 4:
		d.Created, d.Diff = true, strings.TrimPrefix(r.Stdout, "__CREATED__\n")
	default:
		return d, fmt.Errorf("diff exit %d: %s", r.Code, strings.TrimSpace(r.Stderr))
	}
	return d, nil
}

// ---------------------------------------------------------------------------
// Watchdog

func (e *Engine) watchdogMechanism(ctx context.Context) string {
	if e.ForceWatchdog != "" {
		return e.ForceWatchdog
	}
	r, err := e.run(ctx, `if command -v systemd-run >/dev/null 2>&1 && [ -d /run/systemd/system ]; then echo systemd-run; elif command -v at >/dev/null 2>&1; then echo at; elif command -v nohup >/dev/null 2>&1; then echo nohup; else echo none; fi`)
	if err != nil {
		return "none"
	}
	return strings.TrimSpace(r.Stdout)
}

// Run is the state of an applied playbook awaiting confirmation.
type Run struct {
	ID         string
	Playbook   *Playbook
	Dir        string
	Watchdog   string
	Deadline   time.Time
	Steps      []StepResult
	Diffs      []FileDiff
	Confirmed  bool
	RolledBack bool
	StartedAt  time.Time
	Vars       map[string]string
}

// UnitName is the transient systemd unit used for rollback.
func (r *Run) UnitName() string { return "bastion-rollback-" + r.ID }

// rollbackScript builds rollback.sh for a run.
func rollbackScript(p *Playbook, runDir string, facts Facts) string {
	unit := "bastion-rollback-" + path.Base(runDir)
	var b strings.Builder
	q := sshx.ShellQuote
	b.WriteString("#!/bin/sh\n# Bastion rollback for " + p.ID + " — generated, idempotent.\n")
	// Resolve the run directory from the script location so the script stays valid
	// if the backup root is relocated (bind mounts, test harnesses).
	b.WriteString("RUN=\"$(cd \"$(dirname \"$0\")\" && pwd)\"\n")
	b.WriteString("[ -d \"$RUN\" ] || RUN=" + q(runDir) + "\n")
	b.WriteString("LOG=\"$RUN/rollback.log\"\n")
	b.WriteString("echo \"[$(date -u +%FT%TZ)] rollback start\" >> \"$LOG\"\n")
	b.WriteString("if [ -f \"$RUN/status\" ] && grep -q confirmed \"$RUN/status\"; then echo 'already confirmed, nothing to do' >> \"$LOG\"; exit 0; fi\n")
	for _, f := range p.Files {
		bk := "\"$RUN\"/backup" + q(f)
		b.WriteString(fmt.Sprintf("if [ -e %s ]; then cp -p %s %s && echo 'restored %s' >> \"$LOG\"; elif [ -e %s.ABSENT ]; then rm -f %s && echo 'removed %s' >> \"$LOG\"; fi\n",
			bk, bk, q(f), f, bk, q(f), f))
	}
	r := newRenderer(facts, nil)
	for _, cmd := range p.Rollback {
		if rendered, err := r.Render("rollback", cmd); err == nil {
			b.WriteString("( " + rendered + " ) >> \"$LOG\" 2>&1 || echo 'rollback cmd failed: " + strings.ReplaceAll(rendered, "'", "") + "' >> \"$LOG\"\n")
		}
	}
	for _, v := range p.Verify {
		if rendered, err := r.Render("verify", v); err == nil {
			b.WriteString("( " + rendered + " ) >> \"$LOG\" 2>&1 || echo 'VERIFY FAILED after rollback: " + strings.ReplaceAll(rendered, "'", "") + "' >> \"$LOG\"\n")
		}
	}
	for _, s := range p.Services {
		b.WriteString(fmt.Sprintf("(systemctl restart %s 2>/dev/null || service %s restart 2>/dev/null || rc-service %s restart 2>/dev/null) >> \"$LOG\" 2>&1\n", s, s, s))
	}
	b.WriteString("echo rolled_back > \"$RUN/status\"\n")
	// Whatever started us (timer, manual rollback, confirm), leave no armed timer behind.
	b.WriteString("systemctl stop " + unit + ".timer >/dev/null 2>&1; true\n")
	b.WriteString("echo \"[$(date -u +%FT%TZ)] rollback done\" >> \"$LOG\"\n")
	return b.String()
}

// scheduleWatchdog arms the server-side rollback and verifies it is armed.
func (e *Engine) scheduleWatchdog(ctx context.Context, run *Run) error {
	q := sshx.ShellQuote
	script := path.Join(run.Dir, "rollback.sh")
	mins := int(e.Watchdog.Minutes())
	if mins < 1 {
		mins = 1
	}
	switch run.Watchdog {
	case "systemd-run":
		cmd := fmt.Sprintf("systemd-run --quiet --on-active=%dm --unit=%s --description='Bastion rollback %s' /bin/sh %s && systemctl list-timers --all --no-legend %s.timer | grep -q %s",
			mins, run.UnitName(), run.Playbook.ID, q(script), run.UnitName(), run.UnitName())
		if err := e.runOK(ctx, cmd); err != nil {
			return fmt.Errorf("systemd-run: %w", err)
		}
	case "at":
		cmd := fmt.Sprintf("echo '/bin/sh %s' | at now + %d minutes 2>&1 | awk '/^job/ {print $2}' > %s && test -s %s && atq | grep -q \"^$(cat %s)\\b\"",
			script, mins, q(path.Join(run.Dir, "at.job")), q(path.Join(run.Dir, "at.job")), q(path.Join(run.Dir, "at.job")))
		if err := e.runOK(ctx, cmd); err != nil {
			return fmt.Errorf("at: %w", err)
		}
	case "nohup":
		cmd := fmt.Sprintf("nohup sh -c 'sleep %d; /bin/sh %s' >/dev/null 2>&1 & echo $! > %s && kill -0 \"$(cat %s)\"",
			mins*60, script, q(path.Join(run.Dir, "watchdog.pid")), q(path.Join(run.Dir, "watchdog.pid")))
		if err := e.runOK(ctx, cmd); err != nil {
			return fmt.Errorf("nohup: %w", err)
		}
	default:
		return errors.New("no watchdog mechanism available")
	}
	run.Deadline = e.now().Add(time.Duration(mins) * time.Minute)
	e.emit(Event{Kind: "watchdog", Text: fmt.Sprintf("Сторожевой таймер поставлен (%s): откат через %d мин, если не подтвердить новой сессией", run.Watchdog, mins)})
	return nil
}

// cancelWatchdog disarms the timer; used by Confirm and by immediate rollback.
func cancelWatchdogScript(run *Run) string {
	q := sshx.ShellQuote
	switch run.Watchdog {
	case "systemd-run":
		return fmt.Sprintf("systemctl stop %s.timer 2>/dev/null; systemctl stop %s.service 2>/dev/null; true", run.UnitName(), run.UnitName())
	case "at":
		return fmt.Sprintf("j=$(cat %s 2>/dev/null); [ -n \"$j\" ] && atrm \"$j\" 2>/dev/null; true", q(path.Join(run.Dir, "at.job")))
	case "nohup":
		return fmt.Sprintf("p=$(cat %s 2>/dev/null); [ -n \"$p\" ] && kill \"$p\" 2>/dev/null; true", q(path.Join(run.Dir, "watchdog.pid")))
	}
	return "true"
}

// ---------------------------------------------------------------------------
// Apply

// Apply executes the playbook. For Danger playbooks the server-side watchdog is
// armed before the first change; the returned Run must then be confirmed with
// Confirm() from a NEW session, or rollback happens automatically.
func (e *Engine) Apply(ctx context.Context, p *Playbook, vars map[string]string) (*Run, error) {
	facts := e.withVars(p, vars)
	if bad := p.CheckVars(vars); len(bad) > 0 {
		return nil, errors.New(strings.Join(bad, " "))
	}
	if b := e.checkRequirements(ctx, p); len(b) > 0 {
		return nil, fmt.Errorf("требования не выполнены: %s", strings.Join(b, " "))
	}
	for _, r := range p.Requires {
		if r == "key_login" {
			if err := e.verifyKeyLogin(ctx); err != nil {
				return nil, err
			}
		}
	}
	run := &Run{ID: e.newRunID(), Playbook: p, StartedAt: e.now(), Vars: facts.Vars}
	run.Dir = path.Join(e.baseDir(), run.ID)
	run.Watchdog = e.watchdogMechanism(ctx)
	if p.Danger && run.Watchdog == "none" {
		return nil, errors.New("GR-4: нет механизма сторожевого таймера (systemd-run/at/nohup) — опасный плейбук не применяется")
	}
	real := newRenderer(facts, nil)

	// 1. Backup + manifest + rollback script.
	e.emit(Event{Kind: "info", Text: "Бэкап файлов в " + run.Dir})
	if err := e.runOK(ctx, backupScript(run.Dir, p.Files)); err != nil {
		return nil, fmt.Errorf("бэкап не удался: %w", err)
	}
	manifest := fmt.Sprintf("playbook=%s\nversion=%s\nstarted=%s\nuser=%s\nroute=%s\nclient_ip=%s\n",
		p.ID, p.Version, run.StartedAt.UTC().Format(time.RFC3339), facts.User, facts.Route.String(), facts.ClientIP)
	if _, err := e.Runner.RunInput(ctx, e.Runner.Sudo("cat > "+sshx.ShellQuote(path.Join(run.Dir, "manifest"))), []byte(manifest)); err != nil {
		return nil, err
	}
	rb := rollbackScript(p, run.Dir, facts)
	if _, err := e.Runner.RunInput(ctx, e.Runner.Sudo("cat > "+sshx.ShellQuote(path.Join(run.Dir, "rollback.sh"))+" && chmod 700 "+sshx.ShellQuote(path.Join(run.Dir, "rollback.sh"))+" && echo pending > "+sshx.ShellQuote(path.Join(run.Dir, "status"))), []byte(rb)); err != nil {
		return nil, err
	}

	// 2. Arm the watchdog BEFORE touching anything (GR-4).
	if p.Danger {
		if err := e.scheduleWatchdog(ctx, run); err != nil {
			return nil, fmt.Errorf("GR-4: не удалось поставить сторожевой таймер, изменения не применены: %w", err)
		}
	}

	// 3. Steps.
	fail := func(sr StepResult, cause error) (*Run, error) {
		sr.Status, sr.Err = StatusFailed, cause
		run.Steps = append(run.Steps, sr)
		e.emit(Event{Kind: "step_done", Step: sr.Step.ID, Status: StatusFailed, Text: cause.Error()})
		e.rollbackNow(ctx, run)
		return run, fmt.Errorf("шаг %s: %w (выполнен откат)", sr.Step.ID, cause)
	}
	for _, s := range p.Steps {
		s.Name = real.renderName(s)
		sr := StepResult{Step: s}
		cond, err := real.Cond(s.ID+".when", s.When)
		if err != nil {
			return fail(sr, err)
		}
		if !cond {
			sr.Status, sr.Reason = StatusSkipped, "условие не выполнено"
			run.Steps = append(run.Steps, sr)
			e.emit(Event{Kind: "step_skip", Step: s.ID, Status: StatusSkipped, Text: s.Name + " — " + sr.Reason})
			continue
		}
		if s.Check != "" {
			chk, err := real.Render(s.ID+".check", s.Check)
			if err != nil {
				return fail(sr, err)
			}
			if r, err := e.run(ctx, chk); err == nil && r.Code == 0 {
				sr.Status, sr.Reason = StatusSkipped, "уже выполнено"
				run.Steps = append(run.Steps, sr)
				e.emit(Event{Kind: "step_skip", Step: s.ID, Status: StatusSkipped, Text: s.Name + " — " + sr.Reason})
				continue
			}
		}
		e.emit(Event{Kind: "step_start", Step: s.ID, Text: s.Name})
		t0 := e.now()
		if s.Apply != "" {
			cmd, err := real.Render(s.ID+".apply", s.Apply)
			if err != nil {
				return fail(sr, err)
			}
			sr.Command = cmd
			r, err := e.run(ctx, cmd)
			sr.Output = strings.TrimSpace(r.Stdout + r.Stderr)
			if err != nil {
				return fail(sr, err)
			}
			if r.Code != 0 {
				return fail(sr, fmt.Errorf("exit %d: %s", r.Code, strings.TrimSpace(firstNonEmpty(r.Stderr, r.Stdout))))
			}
			if s.Show && sr.Output != "" {
				e.emit(Event{Kind: "output", Step: s.ID, Text: sr.Output})
			}
		}
		if s.Verify != "" {
			v, err := real.Render(s.ID+".verify", s.Verify)
			if err != nil {
				return fail(sr, err)
			}
			if err := e.runOK(ctx, v); err != nil {
				return fail(sr, fmt.Errorf("проверка не прошла: %w", err))
			}
		}
		if s.Restart != "" {
			if err := e.runOK(ctx, restartCmd(s.Restart)); err != nil {
				return fail(sr, fmt.Errorf("перезапуск %s: %w", s.Restart, err))
			}
		}
		sr.Status, sr.Took = StatusApplied, e.now().Sub(t0)
		run.Steps = append(run.Steps, sr)
		e.emit(Event{Kind: "step_done", Step: s.ID, Status: StatusApplied, Text: s.Name})
	}

	// 4. Global verification.
	for _, v := range p.Verify {
		cmd, err := real.Render("verify", v)
		if err != nil {
			return fail(StepResult{Step: Step{ID: "verify", Name: v}}, err)
		}
		if err := e.runOK(ctx, cmd); err != nil {
			return fail(StepResult{Step: Step{ID: "verify", Name: v}}, err)
		}
	}
	if !p.Danger {
		_ = e.runOK(ctx, "echo confirmed > "+sshx.ShellQuote(path.Join(run.Dir, "status")))
		run.Confirmed = true
		if err := e.runSteps(ctx, run, p.AfterConfirm, real); err != nil {
			return run, err
		}
	}
	return run, nil
}

func restartCmd(svc string) string {
	return fmt.Sprintf("systemctl restart %s 2>/dev/null || service %s restart 2>/dev/null || rc-service %s restart", svc, svc, svc)
}

// runSteps executes a plain step list (used for after_confirm).
func (e *Engine) runSteps(ctx context.Context, run *Run, steps []Step, r *renderer) error {
	for _, s := range steps {
		s.Name = r.renderName(s)
		cond, err := r.Cond(s.ID+".when", s.When)
		if err != nil {
			return err
		}
		if !cond {
			continue
		}
		if s.Check != "" {
			chk, err := r.Render(s.ID+".check", s.Check)
			if err != nil {
				return err
			}
			if res, err := e.run(ctx, chk); err == nil && res.Code == 0 {
				continue
			}
		}
		e.emit(Event{Kind: "step_start", Step: s.ID, Text: s.Name})
		sr := StepResult{Step: s}
		if s.Apply != "" {
			cmd, err := r.Render(s.ID+".apply", s.Apply)
			if err != nil {
				return err
			}
			sr.Command = cmd
			if err := e.runOK(ctx, cmd); err != nil {
				sr.Status, sr.Err = StatusFailed, err
				run.Steps = append(run.Steps, sr)
				e.emit(Event{Kind: "step_done", Step: s.ID, Status: StatusFailed, Text: err.Error()})
				return fmt.Errorf("after_confirm %s: %w", s.ID, err)
			}
		}
		if s.Restart != "" {
			if err := e.runOK(ctx, restartCmd(s.Restart)); err != nil {
				return fmt.Errorf("after_confirm %s restart: %w", s.ID, err)
			}
		}
		sr.Status = StatusApplied
		run.Steps = append(run.Steps, sr)
		e.emit(Event{Kind: "step_done", Step: s.ID, Status: StatusApplied, Text: s.Name})
	}
	return nil
}

// backupScript copies files (or records their absence) into runDir/backup.
func backupScript(runDir string, files []string) string {
	q := sshx.ShellQuote
	var b strings.Builder
	b.WriteString("set -e; umask 077; mkdir -p " + q(path.Join(runDir, "backup")) + "\n")
	for _, f := range files {
		dst := path.Join(runDir, "backup", f)
		b.WriteString("mkdir -p " + q(path.Dir(dst)) + "\n")
		b.WriteString("if [ -e " + q(f) + " ]; then cp -p " + q(f) + " " + q(dst) + "; else : > " + q(dst+".ABSENT") + "; fi\n")
	}
	return b.String()
}

// rollbackNow runs rollback.sh immediately and disarms the timer.
func (e *Engine) rollbackNow(ctx context.Context, run *Run) {
	e.emit(Event{Kind: "rollback", Text: "Откатываю изменения…"})
	_ = e.runOK(ctx, cancelWatchdogScript(run))
	if err := e.runOK(ctx, "/bin/sh "+sshx.ShellQuote(path.Join(run.Dir, "rollback.sh"))); err != nil {
		e.emit(Event{Kind: "warn", Text: "Откат завершился с ошибкой: " + err.Error()})
	}
	run.RolledBack = true
}

// RenderAll renders every template of a playbook against the engine facts
// without executing anything; used by tests and `bastion playbook show`.
func (e *Engine) RenderAll(p *Playbook, vars map[string]string) (map[string]string, error) {
	r := newRenderer(e.withVars(p, vars), nil)
	out := map[string]string{}
	add := func(name, text string) error {
		if text == "" {
			return nil
		}
		s, err := r.Render(name, text)
		if err != nil {
			return err
		}
		out[name] = s
		return nil
	}
	if err := add("when", p.When); err != nil {
		return nil, err
	}
	for _, list := range [][]Step{p.Steps, p.AfterConfirm} {
		for _, s := range list {
			for k, v := range map[string]string{"when": s.When, "check": s.Check, "apply": s.Apply, "verify": s.Verify, "name": s.Name} {
				if err := add(s.ID+"."+k, v); err != nil {
					return nil, err
				}
			}
		}
	}
	for i, v := range p.Verify {
		if err := add(fmt.Sprintf("verify.%d", i), v); err != nil {
			return nil, err
		}
	}
	for i, v := range p.Rollback {
		if err := add(fmt.Sprintf("rollback.%d", i), v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Confirm must be called with a runner on a NEW session (GR-4): it disarms the
// watchdog, marks the run confirmed and executes after_confirm steps.
func (e *Engine) Confirm(ctx context.Context, run *Run, fresh remote.Runner) error {
	if fresh == nil {
		return errors.New("GR-4: подтверждение принимается только из новой сессии")
	}
	r, err := fresh.Run(ctx, "echo bastion-new-session-ok")
	if err != nil || !strings.Contains(r.Stdout, "bastion-new-session-ok") {
		return fmt.Errorf("новая сессия не работает: %v", err)
	}
	// Disarm using the fresh session's privileges.
	res, err := fresh.Run(ctx, fresh.Sudo(cancelWatchdogScript(run)+" && echo confirmed > "+sshx.ShellQuote(path.Join(run.Dir, "status"))))
	if err != nil || res.Code != 0 {
		return fmt.Errorf("не удалось снять сторожевой таймер: %v %s", err, res.Stderr)
	}
	run.Confirmed = true
	e.emit(Event{Kind: "watchdog", Text: "Подтверждено новой сессией, сторожевой таймер снят"})
	// after_confirm steps run on the original engine runner (same privileges).
	facts := e.withVars(run.Playbook, run.Vars)
	if err := e.runSteps(ctx, run, run.Playbook.AfterConfirm, newRenderer(facts, nil)); err != nil {
		return err
	}
	_ = e.runOK(ctx, "rm -f "+sshx.ShellQuote(path.Join(run.Dir, "rollback.sh")))
	return nil
}

// RollbackRun forces rollback of a run (user clicked "откатить").
func (e *Engine) RollbackRun(ctx context.Context, run *Run) {
	e.rollbackNow(ctx, run)
}

// PendingRun describes a run left on the server (e.g. client died, server rebooted).
type PendingRun struct {
	ID       string
	Dir      string
	Playbook string
	Started  string
	Status   string
}

// ListPending scans BaseDir for runs that are neither confirmed nor rolled back.
func (e *Engine) ListPending(ctx context.Context) ([]PendingRun, error) {
	r, err := e.run(ctx, `for d in `+e.baseDir()+`/*/; do [ -f "$d/status" ] || continue; printf '%s\t%s\t%s\t%s\n' "$(basename "$d")" "$(cat "$d/status")" "$(sed -n 's/^playbook=//p' "$d/manifest" 2>/dev/null)" "$(sed -n 's/^started=//p' "$d/manifest" 2>/dev/null)"; done 2>/dev/null; true`)
	if err != nil {
		return nil, err
	}
	var out []PendingRun
	for _, ln := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
		f := strings.Split(ln, "\t")
		if len(f) < 4 || f[1] == "confirmed" || f[1] == "rolled_back" {
			continue
		}
		out = append(out, PendingRun{ID: f[0], Dir: path.Join(e.baseDir(), f[0]), Status: f[1], Playbook: f[2], Started: f[3]})
	}
	return out, nil
}
