package playbook

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"bastion/internal/inventory"
	"bastion/internal/sshx"
)

// Facts feed playbook templates. Built by the caller from the detected
// environment, the active route and the live session.
type Facts struct {
	Env      inventory.Environment
	Route    inventory.Route
	ClientIP string // what the server sees in $SSH_CONNECTION
	User     string // login user of the session
	Vars     map[string]string
}

// templateData flattens Facts for templates: {{.ssh_port}}, {{.vars.x}}, {{.uses_tor}} …
func (f Facts) templateData() map[string]any {
	port := f.Env.SSHPort
	if port == 0 {
		port = 22
	}
	vars := map[string]string{}
	for k, v := range f.Vars {
		vars[k] = v
	}
	return map[string]any{
		"distro":      f.Env.Distro,
		"version":     f.Env.Version,
		"pkg":         f.Env.PkgManager,
		"init":        f.Env.Init,
		"firewall":    strings.TrimSuffix(f.Env.Firewall, ":inactive"),
		"fw_active":   f.Env.Firewall != "" && f.Env.Firewall != "none" && !strings.HasSuffix(f.Env.Firewall, ":inactive"),
		"has_systemd": f.Env.Init == "systemd",
		"has_at":      f.Env.HasAt,
		"docker":      f.Env.Docker,
		"fail2ban":    f.Env.Fail2ban,
		"is_root":     f.Env.IsRoot,
		"ssh_port":    port,
		"client_ip":   f.ClientIP,
		"route":       f.Route.Kind(),
		"uses_tor":    f.Route.UsesTor(),
		"anonymised":  f.Route.Anonymised(),
		"user":        f.User,
		"vars":        vars,
	}
}

// renderer renders step templates with a file-path mapper (real or staged).
type renderer struct {
	data    map[string]any
	mapFile func(string) string
}

func newRenderer(f Facts, mapFile func(string) string) *renderer {
	if mapFile == nil {
		mapFile = func(s string) string { return s }
	}
	return &renderer{data: f.templateData(), mapFile: mapFile}
}

func (r *renderer) funcs() template.FuncMap {
	return template.FuncMap{
		"file":  func(p string) string { return r.mapFile(p) },
		"quote": sshx.ShellQuote,
		"default": func(def, v any) any {
			if v == nil || v == "" {
				return def
			}
			return v
		},
	}
}

// Render executes a template string.
func (r *renderer) Render(name, text string) (string, error) {
	t, err := template.New(name).Funcs(r.funcs()).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, r.data); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return buf.String(), nil
}

// Cond renders a condition; empty → true.
func (r *renderer) Cond(name, text string) (bool, error) {
	if strings.TrimSpace(text) == "" {
		return true, nil
	}
	out, err := r.Render(name, text)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "true", nil
}

// RenderText renders a template fragment (e.g. a step name) with facts; on
// error the raw text is returned so UIs never fail on display.
func RenderText(f Facts, text string) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	out, err := newRenderer(f, nil).Render("text", text)
	if err != nil {
		return text
	}
	return strings.TrimSpace(out)
}

// renderName renders a step's display name.
func (r *renderer) renderName(s Step) string {
	if !strings.Contains(s.Name, "{{") {
		return s.Name
	}
	out, err := r.Render(s.ID+".name", s.Name)
	if err != nil {
		return s.Name
	}
	return strings.TrimSpace(out)
}
