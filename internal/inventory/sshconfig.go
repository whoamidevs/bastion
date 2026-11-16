package inventory

import (
	"os"
	"strconv"
	"strings"
)

// ImportedHost is a parsed ssh_config Host block.
type ImportedHost struct {
	Server
	ProxyJump string
}

// parseSSHConfig extracts Host blocks (HostName, User, Port, IdentityFile, ProxyJump).
func ParseSSHConfig(file string) ([]ImportedHost, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var out []ImportedHost
	var cur *ImportedHost
	flush := func() {
		if cur != nil && cur.Host != "" && !strings.ContainsAny(cur.Name, "*?") {
			if cur.User == "" {
				cur.User = "root"
			}
			if cur.Port == 0 {
				cur.Port = 22
			}
			if cur.KeyFile == "" {
				cur.UseAgent = true
			}
			out = append(out, *cur)
		}
	}
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		key, val := strings.ToLower(f[0]), strings.Join(f[1:], " ")
		switch key {
		case "host":
			flush()
			cur = &ImportedHost{Server: Server{Name: f[1], Host: f[1], Tags: []string{"ssh-config"}}}
		case "hostname":
			if cur != nil {
				cur.Host = val
			}
		case "user":
			if cur != nil {
				cur.User = val
			}
		case "port":
			if cur != nil {
				cur.Port, _ = strconv.Atoi(val)
			}
		case "identityfile":
			if cur != nil {
				cur.KeyFile = val
			}
		case "proxyjump":
			if cur != nil {
				cur.ProxyJump = val
			}
		}
	}
	flush()
	return out, nil
}
