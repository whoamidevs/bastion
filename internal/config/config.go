// Package config resolves where Bastion keeps its files and loads user settings.
package config

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"gopkg.in/yaml.v3"
)

// Settings are user-tunable knobs persisted in settings.yaml.
type Settings struct {
	Language        string        `yaml:"language"`         // "ru" | "en"
	PollInterval    time.Duration `yaml:"poll_interval"`    // stats poll period
	WatchdogTimeout time.Duration `yaml:"watchdog_timeout"` // auto-rollback window
	ConnectTimeout  time.Duration `yaml:"connect_timeout"`
	TorSocks        string        `yaml:"tor_socks"`   // default local Tor SOCKS endpoint
	TorControl      string        `yaml:"tor_control"` // control port for NEWNYM
	// How the Tor shipped with Bastion joins the network: "auto", a kind of
	// built-in bridges ("snowflake", "obfs4", "meek") or "custom" (TorBridgeLines).
	TorBridges     string `yaml:"tor_bridges,omitempty"`
	TorBridgeLines string `yaml:"tor_bridge_lines,omitempty"`
	StrictHostKeys bool   `yaml:"strict_host_keys"`
	// TorOnly: no connection of Bastion may leave the computer except through
	// Tor — routes that do not start with Tor are refused, the user's own
	// address is never looked up, country lookups go through Tor.
	TorOnly bool   `yaml:"tor_only"`
	Theme   string `yaml:"theme"`
	// SetupDone: the first setup was finished or skipped.
	SetupDone bool `yaml:"setup_done,omitempty"`
	// NoUpdateCheck: do not ask GitHub for a newer Bastion at every start.
	NoUpdateCheck bool `yaml:"no_update_check,omitempty"`
}

// Default returns settings used when no settings.yaml exists.
func Default() Settings {
	return Settings{
		Language:        "ru",
		PollInterval:    5 * time.Second,
		WatchdogTimeout: 5 * time.Minute,
		ConnectTimeout:  30 * time.Second,
		TorSocks:        "127.0.0.1:9050",
		TorControl:      "127.0.0.1:9051",
		TorBridges:      "auto",
		StrictHostKeys:  true,
		Theme:           "obsidian",
	}
}

// Paths groups every file location Bastion uses.
type Paths struct {
	Dir        string // config root
	Settings   string
	Inventory  string
	KnownHosts string
	Journal    string
	Playbooks  string // user playbooks
	Reports    string
	Logs       string
}

// The app was called Bastion up to 0.3.1. Another program on Windows has that
// name too, so the folders carry the new one.
const (
	AppName = "Bastion Terminal"
	OldName = "Bastion"
)

// Resolve computes paths from BASTION_HOME, XDG_CONFIG_HOME or the platform
// default. The first time, it brings the files of the app's former name along.
func Resolve() (Paths, error) {
	root := os.Getenv("BASTION_HOME")
	if root == "" {
		var old string
		if runtime.GOOS == "windows" {
			d, err := os.UserConfigDir()
			if err != nil {
				return Paths{}, err
			}
			root, old = filepath.Join(d, AppName), filepath.Join(d, OldName)
		} else {
			d := os.Getenv("XDG_CONFIG_HOME")
			if d == "" {
				h, err := os.UserHomeDir()
				if err != nil {
					return Paths{}, err
				}
				d = filepath.Join(h, ".config")
			}
			root, old = filepath.Join(d, "bastion-terminal"), filepath.Join(d, "bastion")
		}
		err := CarryOver(old, root, "settings.yaml", "inventory.yaml", "known_hosts", "journal.jsonl", "playbooks", "reports", "logs", "state")
		if err != nil {
			// Better the old folder than an empty list of servers; the next
			// start tries again.
			log.Print("carry over the files of ", OldName, ": ", err)
			root = old
		}
	}
	p := Paths{
		Dir:        root,
		Settings:   filepath.Join(root, "settings.yaml"),
		Inventory:  filepath.Join(root, "inventory.yaml"),
		KnownHosts: filepath.Join(root, "known_hosts"),
		Journal:    filepath.Join(root, "journal.jsonl"),
		Playbooks:  filepath.Join(root, "playbooks"),
		Reports:    filepath.Join(root, "reports"),
		Logs:       filepath.Join(root, "logs"),
	}
	for _, d := range []string{p.Dir, p.Playbooks, p.Reports, p.Logs} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return Paths{}, err
		}
	}
	return p, nil
}

// Load reads settings.yaml, filling gaps with defaults.
func Load(p Paths) (Settings, error) {
	s := Default()
	b, err := os.ReadFile(p.Settings)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	if err := yaml.Unmarshal(b, &s); err != nil {
		return s, err
	}
	d := Default()
	if s.PollInterval <= 0 {
		s.PollInterval = d.PollInterval
	}
	if s.WatchdogTimeout <= 0 {
		s.WatchdogTimeout = d.WatchdogTimeout
	}
	if s.ConnectTimeout <= 0 {
		s.ConnectTimeout = d.ConnectTimeout
	}
	if s.TorSocks == "" {
		s.TorSocks = d.TorSocks
	}
	if s.TorBridges == "" {
		s.TorBridges = d.TorBridges
	}
	return s, nil
}

// Save writes settings.yaml with owner-only permissions.
func Save(p Paths, s Settings) error {
	b, err := yaml.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(p.Settings, b, 0o600)
}
