// Package playbook loads declarative hardening playbooks and applies them with
// the guard rails from TЗ §4.8: backups, dry-run diffs, server-side watchdog
// rollback and confirmation from a fresh session.
package playbook

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Playbook is one YAML document.
type Playbook struct {
	ID          string `yaml:"id"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	// Explain is the plain-language description for people who are not
	// administrators: what it is, why, what changes for them, what can go wrong.
	Explain  Explain `yaml:"explain,omitempty"`
	Version  string  `yaml:"version"`
	Category string  `yaml:"category"` // ssh, firewall, bruteforce, updates, users, system
	// Distros limits applicability (os-release IDs). Empty = any.
	Distros []string `yaml:"distros,omitempty"`
	// Danger marks playbooks that can lock the operator out → watchdog is mandatory.
	Danger bool `yaml:"danger"`
	// Requires lists guard-rail preconditions: key_login, root, systemd, firewall_known.
	Requires []string `yaml:"requires,omitempty"`
	// Files are config files the playbook may touch: backed up, diffed, restored on rollback.
	Files []string `yaml:"files,omitempty"`
	// Services are restarted by rollback after files are restored.
	Services []string `yaml:"services,omitempty"`
	// Verify commands must exit 0 after apply (and after rollback), e.g. "sshd -t".
	Verify []string `yaml:"verify,omitempty"`
	// Rollback holds extra commands for rollback.sh (e.g. "ufw --force disable").
	Rollback []string `yaml:"rollback,omitempty"`
	// Vars are defaults the user may override.
	Vars map[string]string `yaml:"vars,omitempty"`
	// Form describes how vars appear in the settings form: order, labels,
	// choices, secrets and validation. Vars without a field stay plain inputs.
	Form []FormField `yaml:"form,omitempty"`
	// When is a template condition; the playbook is skipped unless it renders "true".
	When string `yaml:"when,omitempty"`
	// Status (plugins): a command that exits 0 when the plugin is installed.
	Status string `yaml:"status,omitempty"`
	// Plugin (category plugin-remove): id of the plugin this playbook removes.
	Plugin       string `yaml:"plugin,omitempty"`
	Steps        []Step `yaml:"steps"`
	AfterConfirm []Step `yaml:"after_confirm,omitempty"`
	// Builtin is set for embedded playbooks.
	Builtin bool   `yaml:"-"`
	Source  string `yaml:"-"`
}

// Explain describes a playbook in plain words. Every field is optional and may
// use the same template variables as Description.
type Explain struct {
	What    string `yaml:"what,omitempty" json:"what,omitempty"`       // что это такое
	Why     string `yaml:"why,omitempty" json:"why,omitempty"`         // зачем это нужно, от чего защищает
	Changes string `yaml:"changes,omitempty" json:"changes,omitempty"` // что поменяется для вас
	Risk    string `yaml:"risk,omitempty" json:"risk,omitempty"`       // что может пойти не так, когда не стоит
}

// Empty reports whether no field is filled.
func (e Explain) Empty() bool { return e.What == "" && e.Why == "" && e.Changes == "" && e.Risk == "" }

// Render fills template variables in every field.
func (e Explain) Render(f Facts) Explain {
	return Explain{What: RenderText(f, e.What), Why: RenderText(f, e.Why), Changes: RenderText(f, e.Changes), Risk: RenderText(f, e.Risk)}
}

// FormField is one setting in a playbook's settings form.
type FormField struct {
	Var   string `yaml:"var" json:"var"`
	Label string `yaml:"label" json:"label"`
	Hint  string `yaml:"hint,omitempty" json:"hint,omitempty"`
	// Placeholder is shown in an empty input (e.g. "авто").
	Placeholder string `yaml:"placeholder,omitempty" json:"placeholder,omitempty"`
	// Options turns the field into a choice; the value must be one of them.
	Options []FormOption `yaml:"options,omitempty" json:"options,omitempty"`
	// Secret hides the value in the form and masks it in shown commands.
	Secret bool `yaml:"secret,omitempty" json:"secret,omitempty"`
	// Pattern is a regexp the whole value must match (empty values are allowed
	// unless Required). Error is the message shown when it does not.
	Pattern  string `yaml:"pattern,omitempty" json:"pattern,omitempty"`
	Error    string `yaml:"error,omitempty" json:"error,omitempty"`
	Required bool   `yaml:"required,omitempty" json:"required,omitempty"`
}

// FormOption is one choice of a FormField.
type FormOption struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label" json:"label"`
}

// unsafeVarChars can break out of the shell commands a value is pasted into.
const unsafeVarChars = "'\"`$\\;&|<>\n\r\x00"

// CheckVars validates vars (merged over defaults) against the form. It returns
// one human-readable message per bad field. Variables without a pattern or a
// list of options in the form are free text that lands in root shell
// commands: there quotes, $, ;, |, & and line breaks are refused.
func (p *Playbook) CheckVars(vars map[string]string) []string {
	var bad []string
	strict := map[string]bool{}
	for _, f := range p.Form {
		if f.Pattern != "" || len(f.Options) > 0 {
			strict[f.Var] = true
		}
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strict[k] {
			continue
		}
		if strings.ContainsAny(vars[k], unsafeVarChars) {
			bad = append(bad, fmt.Sprintf("«%s»: недопустимые символы — кавычки, $, ;, |, &, <, >, \\ и переводы строки не принимаются.", p.varLabel(k)))
		}
	}
	for _, f := range p.Form {
		v, ok := vars[f.Var]
		if !ok {
			v = p.Vars[f.Var]
		}
		v = strings.TrimSpace(v)
		name := f.Label
		if name == "" {
			name = f.Var
		}
		if v == "" {
			if f.Required {
				bad = append(bad, fmt.Sprintf("«%s»: заполните поле.", name))
			}
			continue
		}
		if len(f.Options) > 0 {
			found := false
			for _, o := range f.Options {
				found = found || o.Value == v
			}
			if !found {
				bad = append(bad, fmt.Sprintf("«%s»: выберите один из вариантов.", name))
				continue
			}
		}
		if f.Pattern != "" {
			re, err := regexp.Compile("^(?:" + f.Pattern + ")$")
			if err == nil && !re.MatchString(v) {
				msg := f.Error
				if msg == "" {
					msg = "недопустимое значение."
				}
				bad = append(bad, fmt.Sprintf("«%s»: %s", name, msg))
			}
		}
	}
	return bad
}

func (p *Playbook) varLabel(v string) string {
	for _, f := range p.Form {
		if f.Var == v && f.Label != "" {
			return f.Label
		}
	}
	return v
}

// Secrets returns the non-empty values of secret form fields, for masking.
func (p *Playbook) Secrets(vars map[string]string) []string {
	var out []string
	for _, f := range p.Form {
		if !f.Secret {
			continue
		}
		v, ok := vars[f.Var]
		if !ok {
			v = p.Vars[f.Var]
		}
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Step is one idempotent action.
type Step struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	// When skips the step unless the template renders "true".
	When string `yaml:"when,omitempty"`
	// Check exits 0 when the step is already satisfied → step is skipped (idempotency).
	Check string `yaml:"check,omitempty"`
	// Apply performs the change. Use {{file "/etc/x"}} for paths so dry-run can stage them.
	Apply string `yaml:"apply,omitempty"`
	// Verify runs after apply; non-zero exit aborts and rolls back.
	Verify string `yaml:"verify,omitempty"`
	// Stage=true means Apply only edits files from Files → it is simulated on
	// staged copies during dry-run to produce a real diff. Non-stage steps
	// (package installs, service restarts) are only listed in dry-run.
	Stage bool `yaml:"stage,omitempty"`
	// Restart names a service to restart after this step (skipped in dry-run).
	Restart string `yaml:"restart,omitempty"`
	// Danger marks the single step that can cut access (for UI emphasis).
	Danger bool `yaml:"danger,omitempty"`
	// Show publishes the step's output to the UI (secrets, backup codes, summaries).
	Show bool `yaml:"show,omitempty"`
}

// Validate checks the schema invariants.
func (p *Playbook) Validate() error {
	if p.ID == "" || p.Title == "" {
		return errors.New("playbook needs id and title")
	}
	if len(p.Steps) == 0 {
		return fmt.Errorf("playbook %s: no steps", p.ID)
	}
	seen := map[string]bool{}
	for i, s := range p.Steps {
		if s.ID == "" {
			return fmt.Errorf("playbook %s: step %d has no id", p.ID, i)
		}
		if seen[s.ID] {
			return fmt.Errorf("playbook %s: duplicate step id %s", p.ID, s.ID)
		}
		seen[s.ID] = true
		if s.Apply == "" && s.Restart == "" {
			return fmt.Errorf("playbook %s: step %s has neither apply nor restart", p.ID, s.ID)
		}
	}
	for _, f := range p.Form {
		if f.Var == "" {
			return fmt.Errorf("playbook %s: form field without var", p.ID)
		}
		if _, ok := p.Vars[f.Var]; !ok {
			return fmt.Errorf("playbook %s: form field %s has no default in vars", p.ID, f.Var)
		}
		if f.Pattern != "" {
			if _, err := regexp.Compile(f.Pattern); err != nil {
				return fmt.Errorf("playbook %s: form field %s: bad pattern: %w", p.ID, f.Var, err)
			}
		}
	}
	for _, r := range p.Requires {
		switch r {
		case "key_login", "root", "systemd", "firewall_known", "client_ip":
		default:
			return fmt.Errorf("playbook %s: unknown requirement %q", p.ID, r)
		}
	}
	return nil
}

// AppliesTo reports whether the playbook targets this distro.
func (p *Playbook) AppliesTo(distro string) bool {
	if len(p.Distros) == 0 {
		return true
	}
	for _, d := range p.Distros {
		if strings.EqualFold(d, distro) {
			return true
		}
	}
	return false
}

// Parse decodes a YAML playbook.
func Parse(b []byte) (*Playbook, error) {
	var p Playbook
	if err := yaml.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	if p.Version == "" {
		p.Version = "0"
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// Catalog holds built-in and user playbooks.
type Catalog struct {
	items map[string]*Playbook
}

// NewCatalog loads embedded playbooks from fsys and user YAMLs from userDir (may be empty).
func NewCatalog(fsys fs.FS, userDir string) (*Catalog, error) {
	c := &Catalog{items: map[string]*Playbook{}}
	if fsys != nil {
		entries, err := fs.ReadDir(fsys, ".")
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
				continue
			}
			b, err := fs.ReadFile(fsys, e.Name())
			if err != nil {
				return nil, err
			}
			p, err := Parse(b)
			if err != nil {
				return nil, fmt.Errorf("builtin %s: %w", e.Name(), err)
			}
			p.Builtin, p.Source = true, "builtin:"+e.Name()
			c.items[p.ID] = p
		}
	}
	if userDir != "" {
		matches, _ := filepath.Glob(filepath.Join(userDir, "*.yaml"))
		for _, m := range matches {
			b, err := os.ReadFile(m)
			if err != nil {
				return nil, err
			}
			p, err := Parse(b)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			p.Source = m
			c.items[p.ID] = p // user playbooks override builtins with the same id
		}
	}
	return c, nil
}

// Get returns a playbook by id.
func (c *Catalog) Get(id string) (*Playbook, bool) {
	p, ok := c.items[id]
	return p, ok
}

// List returns playbooks sorted by category then title.
func (c *Catalog) List() []*Playbook {
	out := make([]*Playbook, 0, len(c.items))
	for _, p := range c.items {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Title < out[j].Title
	})
	return out
}
