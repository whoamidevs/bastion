package security

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// rules maps Check.ID to its evaluation function. Evaluate fills Finding.Check.
var rules = map[string]func(*facts) Finding{
	"ssh.password_auth":         evalPasswordAuth,
	"ssh.root_login":            evalRootLogin,
	"ssh.empty_passwords":       evalEmptyPasswords,
	"ssh.protocol_algos":        evalAlgos,
	"ssh.max_auth_tries":        evalMaxAuthTries,
	"ssh.authorized_keys_perms": evalAuthorizedKeysPerms,
	"ssh.x11":                   evalX11,
	"ssh.port_default":          evalPortDefault,
	"ssh.totp":                  evalTOTP,
	"fw.enabled":                evalFWEnabled,
	"fw.default_deny":           evalFWDefaultDeny,
	"fw.ssh_allowed":            evalFWSSHAllowed,
	"bf.fail2ban":               evalFail2ban,
	"bf.sshd_jail":              evalSSHDJail,
	"upd.unattended":            evalUnattended,
	"upd.pending_security":      evalPendingSecurity,
	"upd.reboot_required":       evalRebootRequired,
	"usr.uid0":                  evalUID0,
	"usr.empty_password":        evalEmptyPassword,
	"usr.sudo_nopasswd":         evalSudoNopasswd,
	"usr.stale_keys":            evalStaleKeys,
	"sys.os_eol":                evalOSEOL,
	"sys.sysctl":                evalSysctl,
	"sys.swap":                  evalSwap,
	"sys.ntp":                   evalNTP,
	"sys.journald_limit":        evalJournald,
	"sys.coredumps":             evalCoredumps,
	"net.listening_public":      evalListeningPublic,
}

func pass(ev string) Finding    { return Finding{Status: StatusPass, Evidence: ev} }
func fail(ev string) Finding    { return Finding{Status: StatusFail, Evidence: ev} }
func warn(ev string) Finding    { return Finding{Status: StatusWarn, Evidence: ev} }
func info(ev string) Finding    { return Finding{Status: StatusInfo, Evidence: ev} }
func unknown(ev string) Finding { return Finding{Status: StatusUnknown, Evidence: ev} }

func withDetail(f Finding, d string) Finding { f.Detail = d; return f }

// ---------------------------------------------------------------- SSH ----

// sshUnknown explains why an sshd option could not be read.
func sshUnknown(f *facts) Finding {
	switch f.marker("sshd-T") {
	case markMissing:
		return unknown("sshd не найден")
	case markNoSudo:
		return withDetail(unknown("sshd -T требует root, конфиг недоступен"), adviceNeedRoot)
	case markFailed:
		return unknown("sshd -T завершился с ошибкой, конфиг недоступен")
	}
	return unknown("конфигурация sshd не получена")
}

func sshBool(f *facts, key, want, title string) Finding {
	v, ok := f.sshOpt(key)
	if !ok {
		return sshUnknown(f)
	}
	ev := fmt.Sprintf("%s %s (%s)", title, v, f.sshdSource)
	if v == want {
		return pass(ev)
	}
	return fail(ev)
}

func evalPasswordAuth(f *facts) Finding {
	fd := sshBool(f, "passwordauthentication", "no", "PasswordAuthentication")
	if fd.Status == StatusFail {
		fd.Detail = "Парольный вход открывает дорогу брутфорсу. Отключайте только после проверки, что вход по ключу работает (GR-1)."
	}
	return fd
}

func evalRootLogin(f *facts) Finding {
	v, ok := f.sshOpt("permitrootlogin")
	if !ok {
		return sshUnknown(f)
	}
	ev := fmt.Sprintf("PermitRootLogin %s (%s)", v, f.sshdSource)
	switch v {
	case "no", "prohibit-password", "without-password", "forced-commands-only":
		return pass(ev)
	}
	// "yes" is still safe when every allowed method chain requires a public key
	// (AuthenticationMethods publickey,keyboard-interactive — the TOTP setup):
	// a password alone can never log root in.
	if am, ok := f.sshOpt("authenticationmethods"); ok && am != "" && am != "any" && everyChainNeedsKey(am) {
		return pass(ev + ", но каждый способ входа требует ключ: " + am)
	}
	return fail(ev)
}

// everyChainNeedsKey reports whether each alternative in an AuthenticationMethods
// value ("publickey,keyboard-interactive publickey,password") includes publickey.
func everyChainNeedsKey(am string) bool {
	for _, chain := range strings.Fields(am) {
		needs := false
		for _, m := range strings.Split(chain, ",") {
			if strings.TrimSpace(m) == "publickey" {
				needs = true
			}
		}
		if !needs {
			return false
		}
	}
	return true
}

func evalEmptyPasswords(f *facts) Finding {
	return sshBool(f, "permitemptypasswords", "no", "PermitEmptyPasswords")
}

func evalX11(f *facts) Finding {
	return sshBool(f, "x11forwarding", "no", "X11Forwarding")
}

func evalMaxAuthTries(f *facts) Finding {
	v, ok := f.sshOpt("maxauthtries")
	if !ok {
		return sshUnknown(f)
	}
	n, err := strconv.Atoi(v)
	ev := fmt.Sprintf("MaxAuthTries %s (%s)", v, f.sshdSource)
	if err != nil {
		return unknown(ev)
	}
	if n <= 4 {
		return pass(ev)
	}
	return fail(ev)
}

// weakAlgos are compared against whole algorithm names (Mozilla "modern" baseline):
// SHA-1 key exchange and MACs, MD5, RC4, CBC ciphers, 64-bit umac.
var weakAlgos = map[string]bool{
	"diffie-hellman-group1-sha1": true, "diffie-hellman-group14-sha1": true, "diffie-hellman-group-exchange-sha1": true,
	"arcfour": true, "arcfour128": true, "arcfour256": true, "3des-cbc": true, "blowfish-cbc": true, "cast128-cbc": true,
	"aes128-cbc": true, "aes192-cbc": true, "aes256-cbc": true, "rijndael-cbc@lysator.liu.se": true,
	"hmac-md5": true, "hmac-md5-96": true, "hmac-md5-etm@openssh.com": true, "hmac-md5-96-etm@openssh.com": true,
	"hmac-sha1": true, "hmac-sha1-96": true, "hmac-sha1-etm@openssh.com": true, "hmac-sha1-96-etm@openssh.com": true,
	"umac-64@openssh.com": true, "umac-64-etm@openssh.com": true,
}

func evalAlgos(f *facts) Finding {
	if f.sshdSource == "" {
		return sshUnknown(f)
	}
	var found []string
	for _, key := range []string{"ciphers", "kexalgorithms", "macs"} {
		v, ok := f.sshd[key]
		if !ok {
			continue
		}
		for _, name := range strings.Split(strings.ToLower(v), ",") {
			name = strings.TrimSpace(name)
			if weakAlgos[name] {
				found = append(found, name)
			}
		}
	}
	if len(found) > 0 {
		return fail("слабые алгоритмы: " + joinMax(found, 5))
	}
	if f.sshdSource != "sshd -T" {
		if _, hasC := f.sshd["ciphers"]; !hasC {
			if _, hasK := f.sshd["kexalgorithms"]; !hasK {
				return unknown("алгоритмы не переопределены в конфиге; эффективный список виден только через sshd -T")
			}
		}
	}
	return pass("слабых шифров и kex не найдено (" + f.sshdSource + ")")
}

func evalPortDefault(f *facts) Finding {
	ports := f.sshPortSet()
	if ports[22] {
		return info("sshd слушает порт 22")
	}
	return pass("sshd на порту " + f.sshPortList())
}

// authorizedKeysEntries parses "user uid dirmode filemode count" lines.
type akEntry struct {
	User  string
	UID   int
	Dir   string
	File  string
	Count int
}

func (f *facts) authorizedKeys() ([]akEntry, bool) {
	if f.marker("authorized-keys") == markNoSudo {
		return nil, false
	}
	var out []akEntry
	for _, l := range lines(f.sec["authorized-keys"]) {
		p := strings.Fields(l)
		if len(p) != 5 {
			continue
		}
		uid, _ := strconv.Atoi(p[1])
		n, _ := strconv.Atoi(p[4])
		out = append(out, akEntry{User: p[0], UID: uid, Dir: p[2], File: p[3], Count: n})
	}
	return out, true
}

// permOK reports whether an octal mode string has no group/other bits.
func permOK(mode string) bool {
	m, err := strconv.ParseInt(mode, 8, 32)
	if err != nil {
		return false
	}
	return m&0o077 == 0
}

func evalAuthorizedKeysPerms(f *facts) Finding {
	entries, ok := f.authorizedKeys()
	if !ok {
		return withDetail(unknown("нужен root, чтобы прочитать ~/.ssh других пользователей"), adviceNeedRoot)
	}
	if len(entries) == 0 {
		return info("файлов authorized_keys не найдено")
	}
	var bad []string
	for _, e := range entries {
		if !permOK(e.Dir) || !permOK(e.File) {
			bad = append(bad, fmt.Sprintf("%s (.ssh %s, authorized_keys %s)", e.User, e.Dir, e.File))
		}
	}
	if len(bad) > 0 {
		return fail("небезопасные права: " + joinMax(bad, 4))
	}
	return pass(fmt.Sprintf("права корректны у %d пользователей", len(entries)))
}

func evalTOTP(f *facts) Finding {
	pam := f.sec["pam-sshd"]
	if strings.TrimSpace(pam) == "" {
		return unknown("/etc/pam.d/sshd не прочитан")
	}
	for _, l := range lines(subsectionBefore(pam, "### modules")) {
		if strings.HasPrefix(l, "#") {
			continue
		}
		if strings.Contains(l, "pam_google_authenticator") || strings.Contains(l, "pam_oath") {
			return pass("в PAM sshd подключён " + firstMatch(l, "pam_google_authenticator", "pam_oath"))
		}
	}
	if strings.Contains(subsection(pam, "modules"), "pam_google_authenticator.so") {
		return info("модуль pam_google_authenticator установлен, но не подключён в PAM sshd")
	}
	return info("TOTP не настроен")
}

func subsectionBefore(s, header string) string {
	if i := strings.Index(s, header); i >= 0 {
		return s[:i]
	}
	return s
}

func firstMatch(s string, needles ...string) string {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return n
		}
	}
	return ""
}

// ----------------------------------------------------------- Firewall ----

type fwState struct {
	Tool        string // ufw, firewalld, nftables, iptables, ""
	Active      bool
	DefaultDeny bool
	SSHAllowed  bool
	Evidence    string
	NoSudo      bool // every available tool needed root
	Installed   bool // some firewall tool exists
}

var (
	reUFWRule   = regexp.MustCompile(`^(\S+(?: \(v6\))?)\s+(ALLOW|LIMIT|DENY|REJECT)(?: IN| OUT|)\s+(.*)$`)
	reNftPolicy = regexp.MustCompile(`hook input[^}]*?policy (drop|reject|accept)`)
	reNftDport  = regexp.MustCompile(`dport\s*(\{[^}]*\}|\S+)[^\n]*accept`)
	reIptDport  = regexp.MustCompile(`--dports?\s+(\S+)`)
)

func (f *facts) firewall() fwState {
	st := fwState{}
	ports := f.sshPortSet()

	// ufw
	if m := f.marker("ufw"); m != markMissing {
		st.Installed = true
		if m == markNoSudo {
			st.NoSudo = true
		} else {
			st.Tool = "ufw"
			out := f.sec["ufw"]
			st.Active = strings.Contains(out, "Status: active")
			if strings.Contains(out, "Default: deny (incoming)") || strings.Contains(out, "Default: reject (incoming)") {
				st.DefaultDeny = true
			}
			for _, l := range lines(out) {
				mm := reUFWRule.FindStringSubmatch(l)
				if mm == nil || (mm[2] != "ALLOW" && mm[2] != "LIMIT") {
					continue
				}
				to := strings.TrimSuffix(mm[1], " (v6)")
				if ufwToMatches(to, ports) {
					st.SSHAllowed = true
				}
			}
			if st.Active {
				st.Evidence = "ufw active"
				return st
			}
			st.Evidence = "ufw установлен, но не активен"
		}
	}

	// firewalld
	if m := f.marker("firewalld"); m != markMissing && f.sec["firewalld"] != "" {
		st.Installed = true
		out := f.sec["firewalld"]
		state := strings.TrimSpace(subsection(out, "state"))
		list := subsection(out, "list-all")
		if state == markNoSudo || strings.Contains(list, markNoSudo) {
			st.NoSudo = true
			if kv(out)["service"] == "active" {
				st.Tool, st.Active, st.Evidence = "firewalld", true, "firewalld запущен (правила недоступны без root)"
				return st
			}
		} else if state == "running" || kv(out)["service"] == "active" {
			st.Tool, st.Active, st.NoSudo = "firewalld", true, false
			st.DefaultDeny = true
			for _, l := range lines(list) {
				if strings.HasPrefix(l, "target:") && strings.Contains(l, "ACCEPT") {
					st.DefaultDeny = false
				}
				if strings.HasPrefix(l, "services:") {
					for _, s := range strings.Fields(strings.TrimPrefix(l, "services:")) {
						if s == "ssh" && ports[22] {
							st.SSHAllowed = true
						}
					}
				}
				if strings.HasPrefix(l, "ports:") {
					for _, p := range strings.Fields(strings.TrimPrefix(l, "ports:")) {
						if portSpecMatches(strings.TrimSuffix(p, "/tcp"), ports) {
							st.SSHAllowed = true
						}
					}
				}
			}
			st.Evidence = "firewalld running"
			return st
		}
	}

	// nftables
	if m := f.marker("nft"); m != markMissing && f.sec["nft"] != "" {
		st.Installed = true
		if m == markNoSudo {
			st.NoSudo = true
		} else {
			out := f.sec["nft"]
			if pm := reNftPolicy.FindStringSubmatch(out); pm != nil {
				st.Tool, st.NoSudo = "nftables", false
				st.DefaultDeny = pm[1] != "accept"
				st.Active = st.DefaultDeny || strings.Contains(out, " drop") || strings.Contains(out, " reject")
				for _, mm := range reNftDport.FindAllStringSubmatch(out, -1) {
					spec := strings.Trim(mm[1], "{} ")
					for _, p := range strings.Split(spec, ",") {
						if portSpecMatches(strings.TrimSpace(p), ports) {
							st.SSHAllowed = true
						}
					}
				}
				if st.Active {
					st.Evidence = "nftables: input policy " + pm[1]
					return st
				}
			}
		}
	}

	// legacy iptables
	if m := f.marker("iptables"); m != markMissing && f.sec["iptables"] != "" {
		st.Installed = true
		if m == markNoSudo {
			st.NoSudo = true
		} else {
			out := f.sec["iptables"]
			hasRules := false
			for _, l := range lines(out) {
				if strings.HasPrefix(l, "-P INPUT DROP") || strings.HasPrefix(l, "-P INPUT REJECT") {
					st.DefaultDeny = true
				}
				if strings.HasPrefix(l, "-A INPUT") && (strings.Contains(l, "-j DROP") || strings.Contains(l, "-j REJECT")) {
					hasRules = true
				}
				if strings.Contains(l, "-j ACCEPT") {
					if mm := reIptDport.FindStringSubmatch(l); mm != nil {
						for _, p := range strings.Split(mm[1], ",") {
							if portSpecMatches(p, ports) {
								st.SSHAllowed = true
							}
						}
					}
				}
			}
			if st.DefaultDeny || hasRules {
				st.Tool, st.Active, st.NoSudo = "iptables", true, false
				st.Evidence = "iptables: есть блокирующие правила"
				return st
			}
		}
	}

	if st.Evidence == "" {
		switch {
		case !st.Installed:
			st.Evidence = "фаервол не установлен (нет ufw/firewalld/nft/iptables)"
		case st.NoSudo && st.Tool == "":
			st.Evidence = "правила фаервола недоступны без root"
		default:
			st.Evidence = "фаервол не активен"
		}
	}
	return st
}

// ufwToMatches reports whether the ufw "To" column covers one of the SSH ports.
func ufwToMatches(to string, ports map[int]bool) bool {
	switch strings.ToLower(to) {
	case "openssh", "ssh":
		return ports[22]
	case "anywhere":
		return true // allow-all-from-source rule
	}
	spec := to
	if i := strings.Index(spec, "/"); i >= 0 {
		proto := spec[i+1:]
		if proto != "tcp" {
			return false
		}
		spec = spec[:i]
	}
	for _, p := range strings.Split(spec, ",") {
		if portSpecMatches(p, ports) {
			return true
		}
	}
	return false
}

// portSpecMatches handles "22", "20:22", "20-22".
func portSpecMatches(spec string, ports map[int]bool) bool {
	spec = strings.TrimSpace(spec)
	if n, err := strconv.Atoi(spec); err == nil {
		return ports[n]
	}
	sep := ":"
	if !strings.Contains(spec, ":") {
		sep = "-"
	}
	a, b, ok := strings.Cut(spec, sep)
	if !ok {
		return false
	}
	lo, err1 := strconv.Atoi(strings.TrimSpace(a))
	hi, err2 := strconv.Atoi(strings.TrimSpace(b))
	if err1 != nil || err2 != nil {
		return false
	}
	for p := range ports {
		if p >= lo && p <= hi {
			return true
		}
	}
	return false
}

func fwUnknown(st fwState) Finding {
	return withDetail(unknown(st.Evidence), adviceNeedRoot)
}

func evalFWEnabled(f *facts) Finding {
	st := f.firewall()
	if st.Active {
		return pass(st.Evidence)
	}
	if st.NoSudo && st.Tool == "" {
		return fwUnknown(st)
	}
	return fail(st.Evidence)
}

func evalFWDefaultDeny(f *facts) Finding {
	st := f.firewall()
	if !st.Active {
		if st.NoSudo && st.Tool == "" {
			return fwUnknown(st)
		}
		return fail(st.Evidence)
	}
	if st.NoSudo {
		return fwUnknown(st)
	}
	if st.DefaultDeny {
		return pass(st.Evidence + ", входящие запрещены по умолчанию")
	}
	return fail(st.Evidence + ", политика входящих — accept")
}

func evalFWSSHAllowed(f *facts) Finding {
	st := f.firewall()
	port := f.sshPortList()
	if !st.Installed {
		return info("фаервол не установлен; при его настройке разрешите порт " + port)
	}
	if st.NoSudo && (st.Tool == "" || st.Active) {
		return fwUnknown(st)
	}
	if st.SSHAllowed {
		return pass(fmt.Sprintf("порт %s разрешён (%s)", port, st.Tool))
	}
	if st.Active {
		return withDetail(fail(fmt.Sprintf("фаервол активен, явного правила для порта %s не найдено", port)),
			"Текущая сессия работает, значит доступ есть по другому правилу, но после перезагрузки или очистки правил SSH может оказаться закрыт.")
	}
	return withDetail(warn(fmt.Sprintf("правила для порта %s нет; при включении фаервола SSH будет заблокирован", port)),
		"Bastion добавит правило автоматически перед включением фаервола (GR-2), но лучше добавить его заранее.")
}

// --------------------------------------------------------- Brute force ----

func evalFail2ban(f *facts) Finding {
	k := kv(f.sec["fail2ban"])
	switch {
	case k["installed"] != "yes":
		return fail("fail2ban не установлен")
	case k["active"] == "active":
		return pass("fail2ban установлен и активен")
	case k["active"] == "unknown":
		return unknown("fail2ban установлен, состояние службы неизвестно (нет systemctl/rc-service)")
	}
	return fail("fail2ban установлен, но служба не запущена (" + k["active"] + ")")
}

var reJailList = regexp.MustCompile(`Jail list:\s*(.*)`)

func evalSSHDJail(f *facts) Finding {
	out := f.sec["fail2ban"]
	k := kv(out)
	if k["installed"] != "yes" {
		return fail("fail2ban не установлен")
	}
	status := subsection(out, "status")
	if m := reJailList.FindStringSubmatch(status); m != nil {
		jails := strings.Split(strings.ReplaceAll(m[1], " ", ""), ",")
		for _, j := range jails {
			if j == "sshd" || j == "ssh" {
				return pass("активные jail: " + strings.Join(jails, ", "))
			}
		}
		return fail("jail sshd не активен (активные: " + strings.TrimSpace(m[1]) + ")")
	}
	// Fallback: configuration files.
	conf := subsection(out, "jail-conf")
	enabled := false
	for _, l := range lines(conf) {
		l = strings.ReplaceAll(l, " ", "")
		if strings.HasPrefix(l, "enabled=true") {
			enabled = true
		}
	}
	if enabled {
		if k["active"] == "active" {
			return pass("jail [sshd] включён в конфигурации")
		}
		return warn("jail [sshd] включён в конфигурации, но fail2ban не запущен")
	}
	if strings.Contains(status, markNoSudo) {
		return withDetail(unknown("fail2ban-client status требует root; в конфиге jail [sshd] не включён явно"), adviceNeedRoot)
	}
	return fail("jail [sshd] не включён")
}

// ------------------------------------------------------------- Updates ----

func evalUnattended(f *facts) Finding {
	out := f.sec["updates"]
	k := kv(out)
	switch k["pkg"] {
	case "apt":
		installed := strings.Contains(k["unattended_installed"], "installed") && !strings.Contains(k["unattended_installed"], "not-installed")
		if !installed {
			return fail("пакет unattended-upgrades не установлен")
		}
		periodic := subsection(out, "periodic")
		enabled := regexp.MustCompile(`APT::Periodic::Unattended-Upgrade\s+"?[1-9]`).MatchString(periodic)
		if !enabled {
			return warn("unattended-upgrades установлен, но APT::Periodic::Unattended-Upgrade не равен 1")
		}
		if t := k["timer"]; t != "" && t != "enabled" && t != "static" && t != "unknown" {
			return warn("unattended-upgrades включён, но apt-daily-upgrade.timer " + t)
		}
		return pass("unattended-upgrades установлен и включён")
	case "dnf":
		if k["unattended_installed"] != "yes" {
			return fail("dnf-automatic не установлен")
		}
		if k["timer"] == "enabled" || k["timer_install"] == "enabled" {
			return pass("dnf-automatic установлен, таймер включён")
		}
		return warn("dnf-automatic установлен, но таймер не включён")
	case "apk":
		return info("Alpine: штатного механизма автообновлений нет, обновляйте вручную или по cron")
	}
	return unknown("пакетный менеджер не распознан")
}

func evalPendingSecurity(f *facts) Finding {
	out := f.sec["updates"]
	k := kv(subsection(out, "pending"))
	sec, ok := k["security"]
	if !ok || sec == "?" || sec == "" {
		return unknown("число ожидающих обновлений безопасности не получено")
	}
	n, err := strconv.Atoi(sec)
	if err != nil {
		return unknown("не удалось разобрать: " + sec)
	}
	total := k["upgradable"]
	if n == 0 {
		if total != "" && total != "?" && total != "0" {
			return pass("обновлений безопасности нет (всего ожидает " + total + ")")
		}
		return pass("обновлений безопасности нет")
	}
	ev := fmt.Sprintf("%d обновлений безопасности ожидают установки", n)
	if total != "" && total != "?" {
		ev += " (всего " + total + ")"
	}
	return fail(ev)
}

func evalRebootRequired(f *facts) Finding {
	k := kv(subsection(f.sec["updates"], "reboot"))
	if k["reboot_required"] == "yes" {
		return warn("/var/run/reboot-required присутствует")
	}
	if rc, ok := k["needs_restarting_rc"]; ok && rc == "1" {
		return warn("needs-restarting сообщает о необходимости перезагрузки")
	}
	if k["reboot_required"] == "no" {
		return pass("перезагрузка не требуется")
	}
	return unknown("признак необходимости перезагрузки не получен")
}

// -------------------------------------------------------------- Users ----

func evalUID0(f *facts) Finding {
	if len(f.passwd) == 0 {
		return unknown("/etc/passwd не прочитан")
	}
	var extra []string
	for _, p := range f.passwd {
		if p.UID == 0 && p.Name != "root" {
			extra = append(extra, p.Name)
		}
	}
	if len(extra) > 0 {
		return fail("UID 0 также у: " + strings.Join(extra, ", "))
	}
	return pass("UID 0 только у root")
}

func evalEmptyPassword(f *facts) Finding {
	if f.marker("shadow-empty") == markNoSudo {
		return withDetail(unknown("/etc/shadow доступен только root"), adviceNeedRoot)
	}
	names := lines(f.sec["shadow-empty"])
	if len(names) > 0 {
		return fail("пустой пароль у: " + joinMax(names, 5))
	}
	return pass("учётных записей с пустым паролем нет")
}

var reNopasswd = regexp.MustCompile(`(?i)NOPASSWD:\s*ALL`)

func evalSudoNopasswd(f *facts) Finding {
	if f.marker("sudoers") == markNoSudo {
		return withDetail(unknown("/etc/sudoers доступен только root"), adviceNeedRoot)
	}
	if strings.TrimSpace(f.sec["sudoers"]) == "" {
		return info("sudoers пуст или sudo не установлен")
	}
	var hits []string
	for _, l := range lines(f.sec["sudoers"]) {
		if strings.HasPrefix(l, "#") || strings.HasPrefix(l, "Defaults") {
			continue
		}
		if reNopasswd.MatchString(l) {
			who := strings.Fields(l)[0]
			if who == "root" {
				continue
			}
			hits = append(hits, who)
		}
	}
	if len(hits) > 0 {
		return withDetail(warn("NOPASSWD: ALL у "+joinMax(hits, 5)),
			"Такой доступ приемлем, если пользователь входит только по ключу; иначе компрометация пароля даёт root.")
	}
	return pass("правил NOPASSWD: ALL для не-root нет")
}

func evalStaleKeys(f *facts) Finding {
	entries, ok := f.authorizedKeys()
	if !ok {
		return withDetail(unknown("нужен root для обхода домашних каталогов"), adviceNeedRoot)
	}
	if len(entries) == 0 {
		return info("файлов authorized_keys нет")
	}
	total := 0
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		total += e.Count
		parts = append(parts, fmt.Sprintf("%s(%d)", e.User, e.Count))
	}
	return info(fmt.Sprintf("%d ключей у %d пользователей: %s", total, len(entries), joinMax(parts, 6)))
}

// ------------------------------------------------------------- System ----

// eolEntry holds support end dates: Standard is the end of regular updates,
// Extended the end of LTS/ESM (paid or community) updates.
type eolEntry struct {
	Standard, Extended time.Time
}

func d(y, m, day int) time.Time { return time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.UTC) }

// eolTable maps "<distro>-<major version>" to dates.
var eolTable = map[string]eolEntry{
	"ubuntu-18.04": {d(2023, 5, 31), d(2028, 5, 31)},
	"ubuntu-20.04": {d(2025, 5, 31), d(2030, 4, 2)},
	"ubuntu-22.04": {d(2027, 6, 1), d(2032, 4, 9)},
	"ubuntu-24.04": {d(2029, 5, 31), d(2034, 4, 25)},
	"debian-10":    {d(2022, 9, 10), d(2024, 6, 30)},
	"debian-11":    {d(2024, 8, 14), d(2026, 8, 31)},
	"debian-12":    {d(2026, 6, 10), d(2028, 6, 30)},
	"debian-13":    {d(2028, 8, 9), d(2030, 6, 30)},
	"rhel-8":       {d(2029, 5, 31), d(2032, 5, 31)},
	"rhel-9":       {d(2032, 5, 31), d(2035, 5, 31)},
}

func evalOSEOL(f *facts) Finding {
	id, ver, like := f.distro()
	if id == "" {
		return unknown("os-release не прочитан")
	}
	family := id
	switch id {
	case "rocky", "almalinux", "centos", "rhel", "ol":
		family = "rhel"
	default:
		if strings.Contains(like, "rhel") || strings.Contains(like, "fedora") {
			family = "rhel"
		}
	}
	key := family + "-" + ver
	if family != "ubuntu" {
		if major, _, ok := strings.Cut(ver, "."); ok {
			key = family + "-" + major
		}
	}
	e, ok := eolTable[key]
	if !ok {
		return unknown(fmt.Sprintf("нет данных о сроке поддержки %s %s", id, ver))
	}
	t := now()
	name := id + " " + ver
	switch {
	case t.After(e.Extended):
		return fail(fmt.Sprintf("%s: поддержка полностью закончилась %s", name, e.Extended.Format("2006-01-02")))
	case t.After(e.Standard):
		return withDetail(warn(fmt.Sprintf("%s: стандартная поддержка закончилась %s, расширенная до %s", name, e.Standard.Format("2006-01-02"), e.Extended.Format("2006-01-02"))),
			"Обновления безопасности поступают только в рамках LTS/ESM (для Ubuntu — по подписке Ubuntu Pro).")
	case e.Standard.Sub(t) < 180*24*time.Hour:
		return warn(fmt.Sprintf("%s: стандартная поддержка заканчивается %s", name, e.Standard.Format("2006-01-02")))
	}
	return pass(fmt.Sprintf("%s поддерживается до %s", name, e.Standard.Format("2006-01-02")))
}

func evalSysctl(f *facts) Finding {
	k := kv(f.sec["sysctl"])
	if len(k) == 0 {
		return unknown("sysctl не прочитан")
	}
	want := []struct {
		key  string
		ok   func(string) bool
		want string
	}{
		{"net.ipv4.tcp_syncookies", func(v string) bool { return v == "1" }, "1"},
		{"net.ipv4.conf.all.rp_filter", func(v string) bool { return v == "1" || v == "2" }, "1"},
		{"net.ipv4.icmp_echo_ignore_broadcasts", func(v string) bool { return v == "1" }, "1"},
	}
	if !f.docker {
		want = append(want, struct {
			key  string
			ok   func(string) bool
			want string
		}{"net.ipv4.ip_forward", func(v string) bool { return v == "0" }, "0"})
	}
	var bad []string
	missing := 0
	for _, w := range want {
		v := k[w.key]
		if v == "" {
			missing++
			continue
		}
		if !w.ok(v) {
			bad = append(bad, fmt.Sprintf("%s=%s (нужно %s)", strings.TrimPrefix(w.key, "net.ipv4."), v, w.want))
		}
	}
	if missing == len(want) {
		return unknown("значения sysctl недоступны")
	}
	note := ""
	if f.docker {
		note = "; ip_forward не проверяется (обнаружен Docker)"
	}
	if len(bad) > 0 {
		return fail(strings.Join(bad, ", ") + note)
	}
	return pass("syncookies, rp_filter, icmp_echo_ignore_broadcasts в норме" + note)
}

func evalSwap(f *facts) Finding {
	out := f.sec["swap"]
	if strings.TrimSpace(out) == "" {
		return unknown("/proc/swaps не прочитан")
	}
	var devs []string
	for _, l := range lines(subsectionBefore(out, "### free")) {
		if strings.HasPrefix(l, "Filename") {
			continue
		}
		fl := strings.Fields(l)
		if len(fl) >= 3 {
			kb, _ := strconv.Atoi(fl[2])
			devs = append(devs, fmt.Sprintf("%s (%d МБ)", fl[0], kb/1024))
		}
	}
	if len(devs) > 0 {
		return pass("swap: " + joinMax(devs, 3))
	}
	for _, l := range lines(subsection(out, "free")) {
		fl := strings.Fields(l)
		if len(fl) >= 2 && fl[1] != "0" {
			return pass("swap: " + fl[1] + " МБ")
		}
	}
	return fail("swap не настроен")
}

func evalNTP(f *facts) Finding {
	out := f.sec["time"]
	head := subsectionBefore(out, "### services")
	synced := strings.Contains(head, "NTPSynchronized=yes") || strings.Contains(head, "System clock synchronized: yes")
	var active []string
	for k, v := range kv(subsection(out, "services")) {
		if v == "active" {
			active = append(active, k)
		}
	}
	sort.Strings(active)
	switch {
	case synced:
		if len(active) > 0 {
			return pass("время синхронизировано (" + strings.Join(active, ", ") + ")")
		}
		return pass("время синхронизировано")
	case strings.Contains(head, "NTPSynchronized=no") || strings.Contains(head, "System clock synchronized: no"):
		if len(active) > 0 {
			return warn("служба " + strings.Join(active, ", ") + " запущена, но часы не синхронизированы")
		}
		return fail("часы не синхронизированы, служба NTP не запущена")
	case len(active) > 0:
		return pass("запущена служба " + strings.Join(active, ", "))
	case strings.TrimSpace(out) == "":
		return unknown("состояние NTP не получено")
	}
	return fail("служба синхронизации времени не найдена")
}

func evalJournald(f *facts) Finding {
	if f.marker("journald") == markMissing {
		return info("journald отсутствует (не systemd)")
	}
	out := f.sec["journald"]
	for _, l := range lines(subsectionBefore(out, "### usage")) {
		if strings.HasPrefix(l, "SystemMaxUse") {
			_, v, _ := strings.Cut(l, "=")
			if strings.TrimSpace(v) != "" {
				ev := "SystemMaxUse=" + strings.TrimSpace(v)
				if u := strings.TrimSpace(subsection(out, "usage")); u != "" {
					ev += "; " + shorten(u, 80)
				}
				return pass(ev)
			}
		}
	}
	ev := "SystemMaxUse не задан"
	if u := strings.TrimSpace(subsection(out, "usage")); u != "" {
		ev += "; " + shorten(u, 80)
	}
	return fail(ev)
}

func evalCoredumps(f *facts) Finding {
	out := f.sec["coredumps"]
	if strings.TrimSpace(out) == "" {
		return unknown("сведения о core dump не получены")
	}
	k := kv(out)
	pattern := k["core_pattern"]
	storageNone := false
	hardZero := false
	for _, l := range lines(out) {
		ll := strings.ReplaceAll(l, " ", "")
		if strings.HasPrefix(ll, "Storage=none") {
			storageNone = true
		}
		if strings.Contains(l, "hard") && strings.Contains(l, "core") && strings.HasSuffix(strings.TrimSpace(l), " 0") {
			hardZero = true
		}
	}
	switch {
	case storageNone:
		return pass("systemd-coredump Storage=none")
	case hardZero && !strings.HasPrefix(pattern, "|"):
		return pass("hard core 0 в limits.conf")
	case strings.HasPrefix(pattern, "|"):
		return info("core dump обрабатывает " + shorten(strings.TrimPrefix(pattern, "|"), 60))
	}
	return info("core dump включены (core_pattern=" + shorten(pattern, 40) + ", ulimit -c " + k["ulimit_c"] + ")")
}

// ------------------------------------------------------------ Network ----

func evalListeningPublic(f *facts) Finding {
	if f.marker("listening") == markMissing {
		return unknown("нет ss/netstat")
	}
	if len(f.listens) == 0 {
		return unknown("список слушающих сокетов пуст или не разобран")
	}
	ssh := f.sshPortSet()
	seen := map[string]bool{}
	var pub []string
	for _, e := range f.listens {
		if !e.public() || (e.Proto == "tcp" && ssh[e.Port]) {
			continue
		}
		key := fmt.Sprintf("%s/%d", e.Proto, e.Port)
		if seen[key] {
			continue
		}
		seen[key] = true
		if e.Process != "" {
			key += " " + e.Process
		}
		pub = append(pub, key)
	}
	if len(pub) == 0 {
		return pass("наружу слушает только sshd")
	}
	sort.Strings(pub)
	return withDetail(info(fmt.Sprintf("наружу слушают %d сервисов: %s", len(pub), joinMax(pub, 8))),
		"Каждый публичный порт — поверхность атаки. Убедитесь, что он нужен и закрыт фаерволом для посторонних.")
}

func shorten(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
