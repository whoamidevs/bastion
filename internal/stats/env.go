package stats

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/remote"
)

// EnvScript is the one-shot environment probe (FR-5.1). Same section format
// as Script; also fed to `sh -s` on stdin.
const EnvScript = `#!/bin/sh
# bastion environment probe: read-only, POSIX sh.
export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin"
sec() { printf '@@@ %s\n' "$1"; }
has() { command -v "$1" >/dev/null 2>&1; }

main() {
SUDO=""
SUDO_OK=""
if has sudo && sudo -n true 2>/dev/null; then SUDO_OK=1; [ "$(id -u 2>/dev/null)" != "0" ] && SUDO="sudo -n"; fi

sec os_release
cat /etc/os-release 2>/dev/null || cat /usr/lib/os-release 2>/dev/null || true

sec kernel
uname -r 2>/dev/null || true

sec arch
uname -m 2>/dev/null || true

sec pkg
for p in apt-get dnf yum apk pacman zypper; do
  if has "$p"; then echo "$p"; break; fi
done

sec init
ps -p 1 -o comm= 2>/dev/null || true
[ -d /run/systemd/system ] && echo systemd-running
has rc-service && echo have-openrc
has systemctl && echo have-systemctl

sec firewall
for t in ufw firewall-cmd nft iptables; do has "$t" && echo "have $t"; done
if has ufw; then echo "ufw $($SUDO ufw status 2>/dev/null | head -1)"; fi
if has firewall-cmd; then echo "firewalld $(systemctl is-active firewalld 2>/dev/null)"; fi

sec fail2ban
has fail2ban-client && echo have

sec docker
has docker && echo have

sec coolify
[ -e /data/coolify/source/docker-compose.yml ] && echo have

sec sudo
has sudo && echo have
[ -n "$SUDO_OK" ] && echo ok

sec id
id -u 2>/dev/null || true

sec sshport
if has sshd; then $SUDO sshd -T 2>/dev/null | awk '$1=="port"{print $2}' 2>/dev/null; fi
grep -hi '^[[:space:]]*Port[[:space:]]' /etc/ssh/sshd_config /etc/ssh/sshd_config.d/*.conf 2>/dev/null | awk '{print $2}' 2>/dev/null

sec at
has at && echo have

sec systemd_run
has systemd-run && echo have

sec end
}
main </dev/null
`

// DetectEnv runs EnvScript on the server and returns the parsed Environment
// with CheckedAt set to now.
func DetectEnv(ctx context.Context, r remote.Runner) (inventory.Environment, error) {
	res, err := r.RunInput(ctx, probeCmd, []byte(EnvScript))
	if err != nil {
		return inventory.Environment{}, fmt.Errorf("stats: env probe: %w", err)
	}
	if !strings.Contains(res.Stdout, "@@@ ") {
		return inventory.Environment{}, fmt.Errorf("stats: env probe produced no sections (exit %d: %s)", res.Code, firstLine(res.Stderr))
	}
	env := ParseEnv(res.Stdout)
	env.CheckedAt = time.Now()
	return env, nil
}

// knownDistros maps os-release ID (and ID_LIKE tokens) to normalised names.
var knownDistros = map[string]string{
	"ubuntu": "ubuntu", "debian": "debian", "rocky": "rocky", "almalinux": "almalinux",
	"rhel": "rhel", "centos": "centos", "fedora": "fedora", "alpine": "alpine", "arch": "arch",
}

// ParseEnv turns EnvScript output into an Environment. CheckedAt is left zero.
func ParseEnv(raw string) inventory.Environment {
	secs, _ := splitSections(raw)
	var e inventory.Environment

	osr := parseOSRelease(secs["os_release"])
	e.Distro = normaliseDistro(osr["ID"], osr["ID_LIKE"])
	e.Version = osr["VERSION_ID"]
	e.PrettyName = osr["PRETTY_NAME"]
	e.Kernel = firstLine(secs["kernel"])
	e.Arch = firstLine(secs["arch"])

	switch firstLine(secs["pkg"]) {
	case "apt-get":
		e.PkgManager = "apt"
	case "dnf":
		e.PkgManager = "dnf"
	case "yum":
		e.PkgManager = "yum"
	case "apk":
		e.PkgManager = "apk"
	case "pacman":
		e.PkgManager = "pacman"
	case "zypper":
		e.PkgManager = "zypper"
	default:
		e.PkgManager = "unknown"
	}

	e.Init = parseInit(secs["init"])
	e.Firewall = parseFirewall(secs["firewall"])
	e.Fail2ban = hasLine(secs["fail2ban"], "have")
	e.Docker = hasLine(secs["docker"], "have")
	e.Coolify = hasLine(secs["coolify"], "have")
	e.Sudo = hasLine(secs["sudo"], "ok")
	e.IsRoot = firstLine(secs["id"]) == "0"
	e.SSHPort = parseSSHPort(secs["sshport"])
	e.HasAt = hasLine(secs["at"], "have")
	return e
}

func parseOSRelease(sec string) map[string]string {
	out := map[string]string{}
	for _, line := range lines(sec) {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		out[strings.TrimSpace(k)] = v
	}
	return out
}

func normaliseDistro(id, like string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if d, ok := knownDistros[id]; ok {
		return d
	}
	for _, t := range strings.Fields(strings.ToLower(like)) {
		if d, ok := knownDistros[t]; ok {
			return d
		}
	}
	return "other"
}

// parseInit decides between systemd, openrc and others from PID 1's comm and
// the presence hints printed by the script.
func parseInit(sec string) string {
	comm := strings.TrimPrefix(firstLine(sec), "/sbin/")
	switch {
	case comm == "systemd" || hasLine(sec, "systemd-running"):
		return "systemd"
	case hasLine(sec, "have-openrc"):
		return "openrc"
	case comm == "":
		return "unknown"
	case comm == "init":
		return "sysvinit"
	default:
		return comm
	}
}

// parseFirewall encodes the firewall tool and, when known, its state:
// "ufw", "ufw:inactive", "firewalld", "firewalld:inactive", "nftables",
// "iptables" or "none".
func parseFirewall(sec string) string {
	have := map[string]bool{}
	var ufwStatus, fwdState string
	for _, line := range lines(sec) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "have":
			if len(f) > 1 {
				have[f[1]] = true
			}
		case "ufw":
			ufwStatus = strings.ToLower(strings.Join(f[1:], " "))
		case "firewalld":
			fwdState = strings.Join(f[1:], " ")
		}
	}
	switch {
	case have["ufw"]:
		if strings.Contains(ufwStatus, "inactive") {
			return "ufw:inactive"
		}
		return "ufw"
	case have["firewall-cmd"]:
		if fwdState != "" && fwdState != "active" {
			return "firewalld:inactive"
		}
		return "firewalld"
	case have["nft"]:
		return "nftables"
	case have["iptables"]:
		return "iptables"
	}
	return "none"
}

// parseSSHPort takes the first numeric port printed (sshd -T first, then the
// config files) and defaults to 22.
func parseSSHPort(sec string) int {
	for _, l := range lines(sec) {
		if n, err := strconv.Atoi(strings.TrimSpace(l)); err == nil && n > 0 && n < 65536 {
			return n
		}
	}
	return 22
}

func hasLine(sec, want string) bool {
	for _, l := range lines(sec) {
		if strings.TrimSpace(l) == want {
			return true
		}
	}
	return false
}
