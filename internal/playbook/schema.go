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
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Playbook is one YAML document.
type Playbook struct {
	ID          string `yaml:"id"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Version     string `yaml:"version"`
	Category    string `yaml:"category"` // ssh, firewall, bruteforce, updates, users, system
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
