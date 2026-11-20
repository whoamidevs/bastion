package desktop

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/playbook"
	"bastion/internal/remote"
	"bastion/internal/sshx"
	"bastion/playbooks"
)

// PlaybookView is a catalogue entry for the UI.
type PlaybookView struct {
	ID          string               `json:"id"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Explain     playbook.Explain     `json:"explain"`
	Version     string               `json:"version"`
	Category    string               `json:"category"`
	Distros     []string             `json:"distros"`
	Danger      bool                 `json:"danger"`
	Requires    []string             `json:"requires"`
	Files       []string             `json:"files"`
	Vars        map[string]string    `json:"vars"`
	Form        []playbook.FormField `json:"form"`
	Steps       []StepView           `json:"steps"`
	Builtin     bool                 `json:"builtin"`
	Source      string               `json:"source"`
	Applicable  bool                 `json:"applicable"`
}

// StepView is a step summary.
type StepView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Danger bool   `json:"danger"`
	Stage  bool   `json:"stage"`
}

// Playbooks lists the catalogue, marking applicability for a server.
func (a *App) Playbooks(serverID string) []PlaybookView {
	a.mu.Lock()
	var facts playbook.Facts
	distro := ""
	if s := a.sess(serverID); s != nil {
		facts = playbook.Facts{Route: s.route, User: s.server.User, ClientIP: "<ваш IP>"}
		if s.env != nil {
			facts.Env = *s.env
			distro = s.env.Distro
		}
	}
	a.mu.Unlock()
	var out []PlaybookView
	for _, p := range a.catalog.List() {
		f := facts
		f.Vars = p.Vars // default variables, so {{.vars.x}} in names renders
		v := PlaybookView{ID: p.ID, Title: p.Title, Description: playbook.RenderText(f, p.Description), Explain: p.Explain.Render(f), Version: p.Version, Category: p.Category, Distros: p.Distros,
			Danger: p.Danger, Requires: p.Requires, Files: p.Files, Vars: p.Vars, Form: p.Form, Builtin: p.Builtin, Source: p.Source,
			Applicable: distro == "" || p.AppliesTo(distro)}
		for _, s := range p.Steps {
			v.Steps = append(v.Steps, StepView{ID: s.ID, Name: playbook.RenderText(f, s.Name), Danger: s.Danger, Stage: s.Stage})
		}
		out = append(out, v)
	}
	return out
}

// PluginView is a plugin playbook with its install status on a server.
type PluginView struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Explain     playbook.Explain `json:"explain"`
	RemoveID    string           `json:"remove_id,omitempty"`
	Installed   *bool            `json:"installed,omitempty"` // nil when not connected / unknown
	Danger      bool             `json:"danger"`
}

// Plugins lists category "plugin" playbooks and checks their status with ONE
// remote command (every status check in a single shell script).
func (a *App) Plugins(serverID string) ([]PluginView, error) {
	var out []PluginView
	removes := map[string]string{}
	for _, p := range a.catalog.List() {
		if p.Category == "plugin-remove" && p.Plugin != "" {
			removes[p.Plugin] = p.ID
		}
	}
	var script strings.Builder
	for _, p := range a.catalog.List() {
		if p.Category != "plugin" {
			continue
		}
		v := PluginView{ID: p.ID, Title: p.Title, Description: p.Description, Explain: p.Explain.Render(playbook.Facts{Vars: p.Vars}), RemoveID: removes[p.ID], Danger: p.Danger}
		out = append(out, v)
		if p.Status != "" {
			script.WriteString("if ( " + p.Status + " ) >/dev/null 2>&1; then echo " + p.ID + "=1; else echo " + p.ID + "=0; fi\n")
		}
	}
	c, err := a.client(serverID)
	if err != nil || script.Len() == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	r, err := c.Run(ctx, script.String())
	if err != nil {
		return out, nil
	}
	status := map[string]bool{}
	for _, line := range strings.Split(r.Stdout, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			status[k] = v == "1"
		}
	}
	for i := range out {
		if v, ok := status[out[i].ID]; ok {
			b := v
			out[i].Installed = &b
		}
	}
	return out, nil
}

// PlaybookSource returns the YAML text.
func (a *App) PlaybookSource(id string) (string, error) {
	p, ok := a.catalog.Get(id)
	if !ok {
		return "", fmt.Errorf("плейбук %q не найден", id)
	}
	if p.Builtin {
		b, err := playbooks.FS.ReadFile(p.Source[len("builtin:"):])
		return string(b), err
	}
	b, err := readFile(p.Source)
	return string(b), err
}

func (a *App) newEngine(ctx context.Context, serverID string) (*playbook.Engine, *session, error) {
	c, err := a.client(serverID)
	if err != nil {
		return nil, nil, err
	}
	a.mu.Lock()
	s := a.sess(serverID)
	facts := playbook.Facts{Route: s.route, User: s.server.User}
	if s.env != nil {
		facts.Env = *s.env
	}
	sv, rt := s.server, s.route
	a.mu.Unlock()
	if ip, err := c.ClientIP(ctx); err == nil {
		facts.ClientIP = ip
	}
	eng := &playbook.Engine{Runner: c, Facts: facts, Watchdog: a.settings.WatchdogTimeout, Prober: &keyProber{app: a, sv: sv, rt: rt}}
	return eng, s, nil
}

type keyProber struct {
	app *App
	sv  inventory.Server
	rt  inventory.Route
}

func (k *keyProber) KeyLogin(ctx context.Context) (remote.Runner, func(), error) {
	c, err := sshx.Connect(ctx, k.sv, k.app.sshConfig(k.sv, k.rt, true))
	if err != nil {
		return nil, nil, err
	}
	k.app.recordOwnConn(k.sv.ID, c)
	return c, func() { c.Close() }, nil
}

// PlanView flattens playbook.Plan (errors → strings).
type PlanView struct {
	PlaybookID string              `json:"playbook_id"`
	Steps      []PlanStepView      `json:"steps"`
	Diffs      []playbook.FileDiff `json:"diffs"`
	Warnings   []string            `json:"warnings"`
	Blockers   []string            `json:"blockers"`
	Watchdog   string              `json:"watchdog"`
	NoChanges  bool                `json:"no_changes"`
}

// PlanStepView is one planned step.
type PlanStepView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Command string `json:"command"`
	Reason  string `json:"reason"`
	Error   string `json:"error,omitempty"`
	Danger  bool   `json:"danger"`
}

// maskSecrets hides secret settings (passwords) in commands shown in the UI.
func maskSecrets(cmd string, secrets []string) string {
	for _, v := range secrets {
		cmd = strings.ReplaceAll(cmd, v, "••••••")
	}
	return cmd
}

func planView(p *playbook.Plan, secrets []string) PlanView {
	v := PlanView{PlaybookID: p.Playbook.ID, Diffs: p.Diffs, Warnings: p.Warnings, Blockers: p.Blockers, Watchdog: p.Watchdog, NoChanges: p.NoChanges}
	if v.Warnings == nil {
		v.Warnings = []string{}
	}
	if v.Blockers == nil {
		v.Blockers = []string{}
	}
	if v.Diffs == nil {
		v.Diffs = []playbook.FileDiff{}
	}
	for _, s := range p.Steps {
		sv := PlanStepView{ID: s.Step.ID, Name: s.Step.Name, Status: string(s.Status), Command: maskSecrets(s.Command, secrets), Reason: s.Reason, Danger: s.Step.Danger}
		if s.Err != nil {
			sv.Error = s.Err.Error()
		}
		v.Steps = append(v.Steps, sv)
	}
	return v
}

// Plan performs a dry-run.
func (a *App) Plan(serverID, playbookID string, vars map[string]string) (PlanView, error) {
	p, ok := a.catalog.Get(playbookID)
	if !ok {
		return PlanView{}, fmt.Errorf("плейбук %q не найден", playbookID)
	}
	if err := a.guardVars(serverID, playbookID, vars); err != nil {
		return PlanView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	eng, s, err := a.newEngine(ctx, serverID)
	if err != nil {
		return PlanView{}, err
	}
	plan, err := eng.DryRun(ctx, p, vars)
	if err != nil {
		return PlanView{}, err
	}
	_ = a.journal.Append(journal.Entry{Server: s.server.Name, ServerID: s.server.ID, Playbook: p.ID, Event: "plan", Detail: fmt.Sprintf("%d шагов, %d diff, blockers=%d", len(plan.Steps), len(plan.Diffs), len(plan.Blockers))})
	return planView(plan, p.Secrets(vars)), nil
}

// RunView is the state of an applied run.
type RunView struct {
	ID         string         `json:"id"`
	ServerID   string         `json:"server_id"`
	PlaybookID string         `json:"playbook_id"`
	Dir        string         `json:"dir"`
	Watchdog   string         `json:"watchdog"`
	Deadline   *time.Time     `json:"deadline,omitempty"`
	Confirmed  bool           `json:"confirmed"`
	RolledBack bool           `json:"rolled_back"`
	Steps      []PlanStepView `json:"steps"`
	Error      string         `json:"error,omitempty"`
}

func (a *App) runView(rs *runState, err error) RunView {
	r := rs.run
	v := RunView{ServerID: rs.serverID, PlaybookID: rs.playbook.ID}
	if err != nil {
		v.Error = err.Error()
	}
	if r == nil {
		return v
	}
	v.ID, v.Dir, v.Watchdog, v.Confirmed, v.RolledBack = r.ID, r.Dir, r.Watchdog, r.Confirmed, r.RolledBack
	if !r.Deadline.IsZero() {
		d := r.Deadline
		v.Deadline = &d
	}
	secrets := rs.playbook.Secrets(r.Vars)
	for _, s := range r.Steps {
		sv := PlanStepView{ID: s.Step.ID, Name: s.Step.Name, Status: string(s.Status), Command: maskSecrets(s.Command, secrets), Reason: s.Reason, Danger: s.Step.Danger}
		if s.Err != nil {
			sv.Error = s.Err.Error()
		}
		v.Steps = append(v.Steps, sv)
	}
	return v
}

// RunEvent is emitted as "playbook:event" while applying.
type RunEvent struct {
	ServerID   string `json:"server_id"`
	PlaybookID string `json:"playbook_id"`
	Kind       string `json:"kind"`
	Step       string `json:"step"`
	Text       string `json:"text"`
	Status     string `json:"status"`
	At         string `json:"at"`
}

// Apply runs the playbook. Returns when steps are applied; for Danger
// playbooks the run then awaits ConfirmRun (or auto-rollback on the server).
func (a *App) Apply(serverID, playbookID string, vars map[string]string) (RunView, error) {
	p, ok := a.catalog.Get(playbookID)
	if !ok {
		return RunView{}, fmt.Errorf("плейбук %q не найден", playbookID)
	}
	if err := a.guardVars(serverID, playbookID, vars); err != nil {
		return RunView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	// Checked and claimed under one lock: a double click (or the same plugin
	// from two screens) must not run two playbooks on one server at once.
	a.mu.Lock()
	busy := a.applying[serverID]
	if busy == "" {
		busy = a.activeRunLocked(serverID)
	}
	if busy == "" {
		if a.applying == nil {
			a.applying = map[string]string{}
		}
		a.applying[serverID] = p.Title
	}
	a.mu.Unlock()
	if busy != "" {
		return RunView{}, fmt.Errorf("на этом сервере уже идёт применение плейбука «%s» — дождитесь его подтверждения или отката", busy)
	}
	defer func() {
		a.mu.Lock()
		delete(a.applying, serverID)
		a.mu.Unlock()
	}()
	eng, s, err := a.newEngine(ctx, serverID)
	if err != nil {
		return RunView{}, err
	}
	eng.OnEvent = func(ev playbook.Event) {
		a.emit("playbook:event", RunEvent{ServerID: serverID, PlaybookID: playbookID, Kind: ev.Kind, Step: ev.Step, Text: ev.Text, Status: string(ev.Status), At: time.Now().Format(time.RFC3339)})
	}
	rs := &runState{serverID: serverID, engine: eng, playbook: p}
	_ = a.journal.Append(journal.Entry{Server: s.server.Name, ServerID: s.server.ID, Playbook: p.ID, Event: "apply", Detail: "start", Route: s.route.String()})
	run, err := eng.Apply(ctx, p, vars)
	rs.run = run
	if err != nil {
		_ = a.journal.Append(journal.Entry{Server: s.server.Name, ServerID: s.server.ID, Playbook: p.ID, Event: "fail", Detail: err.Error()})
		return a.runView(rs, err), nil
	}
	a.mu.Lock()
	a.runs[run.ID] = rs
	a.mu.Unlock()
	if run.Confirmed {
		_ = a.journal.Append(journal.Entry{Server: s.server.Name, ServerID: s.server.ID, Playbook: p.ID, RunID: run.ID, Event: "confirm", Detail: "non-danger"})
		// The server changed (packages, services): re-detect what is installed so
		// the overview, services and plugin status reflect it at once.
		go a.refreshEnvForce(serverID)
		go a.rebaselineAfterRun(serverID)
	}
	return a.runView(rs, nil), nil
}

// activeRun returns the title of a run on serverID that is still waiting for
// confirmation (armed watchdog), or "" when none.
func (a *App) activeRun(serverID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.activeRunLocked(serverID)
}

func (a *App) activeRunLocked(serverID string) string {
	for _, rs := range a.runs {
		if rs.serverID == serverID && rs.run != nil && rs.run.Watchdog != "" && rs.run.Watchdog != "none" && !rs.run.Confirmed && !rs.run.RolledBack {
			return rs.playbook.Title
		}
	}
	return ""
}

// ConfirmRun opens a NEW session and, if it works, disarms the watchdog (GR-4).
func (a *App) ConfirmRun(runID string) (RunView, error) {
	a.mu.Lock()
	rs, ok := a.runs[runID]
	var sv inventory.Server
	var rt inventory.Route
	if ok {
		if s := a.sess(rs.serverID); s != nil {
			sv, rt = s.server, s.route
		} else {
			ok = false // the server was deleted meanwhile
		}
	}
	a.mu.Unlock()
	if !ok {
		return RunView{}, errors.New("прогон не найден")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if rs.playbook.ID == "ssh-port" && rs.run != nil {
		// The proof must come through the NEW port: that is what stays after confirmation.
		if p, err := strconv.Atoi(strings.TrimSpace(rs.run.Vars["port"])); err == nil && p > 0 {
			sv.Port = p
		}
	}
	fresh, err := sshx.Connect(ctx, sv, a.sshConfig(sv, rt, false))
	if err != nil {
		e := fmt.Errorf("новая сессия не открылась — изменения НЕ подтверждены, откат произойдёт по таймеру: %w", err)
		_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: rs.playbook.ID, RunID: runID, Event: "fail", Detail: e.Error()})
		return a.runView(rs, e), nil
	}
	defer fresh.Close()
	a.recordOwnConn(sv.ID, fresh)
	if err := rs.engine.Confirm(ctx, rs.run, fresh); err != nil {
		return a.runView(rs, err), nil
	}
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: rs.playbook.ID, RunID: runID, Event: "confirm", Detail: "new session"})
	if rs.playbook.ID == "ssh-port" {
		a.adoptNewPort(rs)
	}
	go a.refreshEnvForce(rs.serverID)
	go a.rebaselineAfterRun(rs.serverID)
	return a.runView(rs, nil), nil
}

// adoptNewPort switches the server profile to the port the ssh-port playbook
// confirmed, so the next connection goes to the right place.
func (a *App) adoptNewPort(rs *runState) {
	if rs.run == nil {
		return
	}
	port, err := strconv.Atoi(strings.TrimSpace(rs.run.Vars["port"]))
	if err != nil || port <= 0 || port > 65535 {
		return
	}
	a.mu.Lock()
	s := a.sess(rs.serverID)
	if s == nil || s.server.Port == port {
		a.mu.Unlock()
		return
	}
	old := s.server.Port
	s.server.Port = port
	if s.env != nil {
		s.env.SSHPort = port
	}
	saved, err := a.store.Upsert(s.server)
	if err == nil {
		s.server = saved
	}
	sv := s.server
	a.mu.Unlock()
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: "ssh-port", Event: "save", Detail: fmt.Sprintf("порт SSH %d → %d", old, port)})
	a.emitServers()
}

// RollbackRun forces rollback of a pending run.
func (a *App) RollbackRun(runID string) (RunView, error) {
	a.mu.Lock()
	rs, ok := a.runs[runID]
	a.mu.Unlock()
	if !ok {
		return RunView{}, errors.New("прогон не найден")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	rs.engine.RollbackRun(ctx, rs.run)
	a.mu.Lock()
	name := rs.serverID
	if s := a.sess(rs.serverID); s != nil {
		name = s.server.Name
	}
	a.mu.Unlock()
	_ = a.journal.Append(journal.Entry{Server: name, ServerID: rs.serverID, Playbook: rs.playbook.ID, RunID: runID, Event: "rollback", Detail: "manual"})
	return a.runView(rs, nil), nil
}

// PendingRuns lists unfinished runs left on the server.
func (a *App) PendingRuns(serverID string) ([]playbook.PendingRun, error) {
	c, err := a.client(serverID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	eng := &playbook.Engine{Runner: c}
	runs, err := eng.ListPending(ctx)
	if runs == nil {
		runs = []playbook.PendingRun{}
	}
	return runs, err
}

// ResolvePending rolls back or confirms a run found on the server by id.
func (a *App) ResolvePending(serverID, runID string, rollback bool) error {
	c, err := a.client(serverID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	dir := playbook.DefaultBaseDir + "/" + runID
	var cmd string
	if rollback {
		cmd = "/bin/sh " + sshx.ShellQuote(dir+"/rollback.sh")
	} else {
		cmd = "echo confirmed > " + sshx.ShellQuote(dir+"/status")
	}
	r, err := c.Run(ctx, c.Sudo(cmd))
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return fmt.Errorf("exit %d: %s", r.Code, r.Stderr)
	}
	ev := "confirm"
	if rollback {
		ev = "rollback"
	}
	_ = a.journal.Append(journal.Entry{Server: c.Server.Name, ServerID: serverID, RunID: runID, Event: ev, Detail: "незавершённый прогон, вручную", Route: c.Route.String()})
	return nil
}

// RefreshEnv re-detects what is installed on the server (bound for the UI).
func (a *App) RefreshEnv(serverID string) error {
	if _, err := a.client(serverID); err != nil {
		return err
	}
	a.refreshEnvForce(serverID)
	return nil
}

func (a *App) refreshEnvForce(serverID string) {
	c, err := a.client(serverID)
	if err != nil {
		return
	}
	a.mu.Lock()
	s := a.sess(serverID)
	if s.env != nil {
		s.env.CheckedAt = time.Time{}
	}
	a.mu.Unlock()
	a.refreshEnv(context.Background(), s, c)
}
