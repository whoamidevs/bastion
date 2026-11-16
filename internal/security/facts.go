package security

import (
	"regexp"
	"strconv"
	"strings"

	"bastion/internal/inventory"
)

// facts is the parsed view of the collector output shared by all rules.
type facts struct {
	sec    map[string]string
	env    *inventory.Environment
	noSudo bool // collector ran without root/sudo

	// sshd is the effective configuration (lowercased keys). sshdSource says
	// where it came from: "sshd -T", "sshd_config" (fallback) or "".
	sshd       map[string]string
	sshdSource string
	sshPorts   []int

	passwd  []passwdEntry
	listens []listenEntry
	docker  bool
}

type passwdEntry struct {
	Name  string
	UID   int
	Home  string
	Shell string
}

type listenEntry struct {
	Proto   string // tcp, udp, tcp6...
	Addr    string
	Port    int
	Process string
}

func newFacts(sec map[string]string, env *inventory.Environment) *facts {
	f := &facts{sec: sec, env: env, sshd: map[string]string{}}
	meta := kv(sec["meta"])
	f.noSudo = meta["root"] == "0"
	if env != nil && env.IsRoot {
		f.noSudo = false
	}
	f.parseSSHD()
	f.parsePasswd()
	f.parseListening()
	d := kv(sec["docker"])
	f.docker = d["docker"] == "yes" || d["podman"] == "yes" || (env != nil && env.Docker)
	return f
}

// has reports whether the section exists and is not a marker-only section.
func (f *facts) has(section string) bool {
	s := strings.TrimSpace(f.sec[section])
	return s != "" && s != markMissing && s != markNoSudo && s != markFailed
}

func (f *facts) marker(section string) string {
	s := strings.TrimSpace(f.sec[section])
	switch {
	case s == markNoSudo || strings.HasPrefix(s, markNoSudo):
		return markNoSudo
	case s == markMissing:
		return markMissing
	case s == markFailed:
		return markFailed
	}
	return ""
}

func (f *facts) clientIP() string {
	fields := strings.Fields(kv(f.sec["meta"])["ssh_connection"])
	if len(fields) >= 1 {
		return fields[0]
	}
	return ""
}

// kv parses `key=value` lines (first occurrence wins, lines without '=' ignored).
func kv(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, dup := out[k]; !dup {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

// lines returns non-empty, non-marker lines of a section.
func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l == markNoSudo || l == markMissing || l == markFailed {
			continue
		}
		out = append(out, l)
	}
	return out
}

// subsection returns the text between `### name` and the next `### ` header.
func subsection(s, name string) string {
	var out []string
	in := false
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "### ") {
			in = strings.TrimSpace(strings.TrimPrefix(l, "### ")) == name
			continue
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// ---- sshd ----

func (f *facts) parseSSHD() {
	t := f.sec["sshd-T"]
	if f.marker("sshd-T") == "" && strings.TrimSpace(t) != "" {
		for _, l := range lines(t) {
			k, v, _ := strings.Cut(l, " ")
			k = strings.ToLower(k)
			if k == "port" {
				if p, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
					f.sshPorts = append(f.sshPorts, p)
				}
			}
			if _, dup := f.sshd[k]; !dup {
				f.sshd[k] = strings.TrimSpace(v)
			}
		}
		f.sshdSource = "sshd -T"
	} else if cfg := f.sec["sshd-config"]; f.marker("sshd-config") == "" && strings.TrimSpace(cfg) != "" {
		// Fallback: textual config. First occurrence wins (sshd semantics); the
		// collector prints drop-ins before the main file. Match blocks are skipped.
		inMatch := false
		for _, raw := range strings.Split(cfg, "\n") {
			l := strings.TrimSpace(raw)
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			if strings.HasPrefix(l, "### ") {
				inMatch = false
				continue
			}
			k, v, _ := strings.Cut(l, " ")
			if !strings.Contains(l, " ") {
				k, v, _ = strings.Cut(l, "=")
			}
			k = strings.ToLower(k)
			v = strings.TrimSpace(strings.TrimLeft(v, " ="))
			if k == "match" {
				inMatch = true
				continue
			}
			if inMatch {
				continue
			}
			if k == "port" {
				if p, err := strconv.Atoi(v); err == nil {
					f.sshPorts = append(f.sshPorts, p)
				}
			}
			if _, dup := f.sshd[k]; !dup {
				f.sshd[k] = v
			}
		}
		if len(f.sshd) > 0 {
			f.sshdSource = "sshd_config"
		}
	}
	if len(f.sshPorts) == 0 {
		if f.env != nil && f.env.SSHPort > 0 {
			f.sshPorts = []int{f.env.SSHPort}
		} else {
			f.sshPorts = []int{22}
		}
	}
}

// sshdDefaults mirrors upstream OpenSSH defaults for keys that may be absent
// from a textual config (sshd -T always prints them).
var sshdDefaults = map[string]string{
	"passwordauthentication": "yes",
	"permitrootlogin":        "prohibit-password",
	"permitemptypasswords":   "no",
	"maxauthtries":           "6",
	"x11forwarding":          "no",
}

// sshOpt returns the effective value of a lowercased sshd option and whether
// it is known at all (false when no sshd information was collected).
func (f *facts) sshOpt(key string) (string, bool) {
	if f.sshdSource == "" {
		return "", false
	}
	if v, ok := f.sshd[key]; ok {
		return strings.ToLower(v), true
	}
	if f.sshdSource == "sshd_config" {
		if v, ok := sshdDefaults[key]; ok {
			return v, true
		}
	}
	return "", false
}

func (f *facts) sshPortSet() map[int]bool {
	m := map[int]bool{}
	for _, p := range f.sshPorts {
		m[p] = true
	}
	return m
}

func (f *facts) sshPortList() string {
	parts := make([]string, 0, len(f.sshPorts))
	for _, p := range f.sshPorts {
		parts = append(parts, strconv.Itoa(p))
	}
	return strings.Join(parts, ",")
}

// ---- passwd ----

func (f *facts) parsePasswd() {
	for _, l := range lines(f.sec["passwd"]) {
		p := strings.Split(l, ":")
		if len(p) < 7 {
			continue
		}
		uid, err := strconv.Atoi(p[2])
		if err != nil {
			continue
		}
		f.passwd = append(f.passwd, passwdEntry{Name: p[0], UID: uid, Home: p[5], Shell: p[6]})
	}
}

// ---- listening sockets ----

var reProcess = regexp.MustCompile(`users:\(\("([^"]+)"`)

func (f *facts) parseListening() {
	for _, l := range lines(f.sec["listening"]) {
		fl := strings.Fields(l)
		if len(fl) < 4 {
			continue
		}
		var local string
		switch {
		case fl[1] == "LISTEN" || fl[1] == "UNCONN": // ss -H
			if len(fl) < 5 {
				continue
			}
			local = fl[4]
		case fl[0] == "tcp" || fl[0] == "udp" || fl[0] == "tcp6" || fl[0] == "udp6": // netstat
			local = fl[3]
		default:
			continue
		}
		i := strings.LastIndex(local, ":")
		if i < 0 {
			continue
		}
		port, err := strconv.Atoi(local[i+1:])
		if err != nil {
			continue
		}
		e := listenEntry{Proto: strings.TrimSuffix(fl[0], "6"), Addr: local[:i], Port: port}
		if m := reProcess.FindStringSubmatch(l); m != nil {
			e.Process = m[1]
		}
		f.listens = append(f.listens, e)
	}
}

func (e listenEntry) public() bool {
	a := strings.TrimPrefix(strings.TrimSuffix(e.Addr, "]"), "[")
	if i := strings.IndexByte(a, '%'); i >= 0 {
		a = a[:i]
	}
	return a == "0.0.0.0" || a == "*" || a == "::" || a == ""
}

// ---- fail2ban ----

func (f *facts) fail2banActive() bool {
	k := kv(f.sec["fail2ban"])
	return k["installed"] == "yes" && k["active"] == "active"
}

// ---- distro ----

// distro returns (id, version_id) from os-release with env as fallback.
func (f *facts) distro() (string, string, string) {
	id, ver, like := "", "", ""
	for _, l := range lines(f.sec["os-release"]) {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch k {
		case "ID":
			id = strings.ToLower(v)
		case "VERSION_ID":
			ver = v
		case "ID_LIKE":
			like = strings.ToLower(v)
		}
	}
	if id == "" && f.env != nil {
		id, ver = strings.ToLower(f.env.Distro), f.env.Version
	}
	return id, ver, like
}

// joinMax joins items with ", " and appends "и ещё N" beyond max.
func joinMax(items []string, max int) string {
	if len(items) <= max {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:max], ", ") + " и ещё " + strconv.Itoa(len(items)-max)
}
