package security

import (
	"context"
	"strings"
	"testing"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/remote"
	"bastion/internal/sshx"
)

func init() {
	// Freeze time so the EOL table gives stable results.
	now = func() time.Time { return time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC) }
}

// fixtureFresh is an un-hardened Ubuntu 24.04 cloud image, collector run via sudo.
const fixtureFresh = `
@@@ meta
root=1
user=ubuntu
ssh_connection=203.0.113.7 51234 10.0.0.5 22
hostname=fresh
kernel=6.8.0-45-generic

@@@ os-release
PRETTY_NAME="Ubuntu 24.04.1 LTS"
NAME="Ubuntu"
VERSION_ID="24.04"
ID=ubuntu
ID_LIKE=debian

@@@ sshd-T
port 22
addressfamily any
listenaddress [::]:22
listenaddress 0.0.0.0:22
permitrootlogin yes
maxauthtries 6
passwordauthentication yes
permitemptypasswords no
x11forwarding yes
ciphers chacha20-poly1305@openssh.com,aes128-ctr,aes192-ctr,aes256-ctr,aes128-gcm@openssh.com,aes256-gcm@openssh.com
kexalgorithms sntrup761x25519-sha512@openssh.com,curve25519-sha256,diffie-hellman-group1-sha1
macs umac-64-etm@openssh.com,hmac-sha2-256

@@@ sshd-config
### /etc/ssh/sshd_config
Include /etc/ssh/sshd_config.d/*.conf
PasswordAuthentication yes

@@@ listening
tcp   LISTEN 0      4096         0.0.0.0:22        0.0.0.0:*    users:(("sshd",pid=712,fd=3))
tcp   LISTEN 0      4096    127.0.0.53%lo:53        0.0.0.0:*    users:(("systemd-resolve",pid=500,fd=14))
tcp   LISTEN 0      511          0.0.0.0:80        0.0.0.0:*    users:(("nginx",pid=900,fd=6))
tcp   LISTEN 0      4096            [::]:22           [::]:*    users:(("sshd",pid=712,fd=4))
tcp   LISTEN 0      80           0.0.0.0:3306      0.0.0.0:*    users:(("mysqld",pid=1200,fd=23))
udp   UNCONN 0      0            0.0.0.0:68        0.0.0.0:*    users:(("systemd-network",pid=480,fd=19))

@@@ authorized-keys
root 0 755 644 1
ubuntu 1000 700 600 2

@@@ pam-sshd
@include common-auth
account    required     pam_nologin.so
@include common-account
### modules

@@@ ufw
Status: inactive

@@@ firewalld
__MISSING__

@@@ nft
table inet filter {
	chain input {
		type filter hook input priority filter; policy accept;
	}
}

@@@ iptables
-P INPUT ACCEPT
-P FORWARD ACCEPT
-P OUTPUT ACCEPT
### ip6tables
-P INPUT ACCEPT

@@@ fail2ban
installed=no

@@@ updates
pkg=apt
unattended_installed=
### periodic
timer=enabled
### pending
upgradable=12
security=5
### reboot
reboot_required=yes

@@@ sudoers
Defaults	env_reset
root	ALL=(ALL:ALL) ALL
%admin ALL=(ALL) ALL
%sudo	ALL=(ALL:ALL) ALL
ubuntu ALL=(ALL) NOPASSWD:ALL

@@@ passwd
root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
ubuntu:x:1000:1000:Ubuntu:/home/ubuntu:/bin/bash
backdoor:x:0:0::/root:/bin/bash

@@@ shadow-empty
guest

@@@ sysctl
net.ipv4.tcp_syncookies=1
net.ipv4.conf.all.rp_filter=2
net.ipv4.conf.default.rp_filter=1
net.ipv4.icmp_echo_ignore_broadcasts=0
net.ipv4.ip_forward=1

@@@ docker
docker=no

@@@ swap
Filename				Type		Size		Used		Priority
### free
Swap:              0           0           0

@@@ time
NTPSynchronized=yes
### services
chronyd=inactive
systemd-timesyncd=active

@@@ journald
### usage
Archived and active journals take up 1.2G in the file system.

@@@ coredumps
core_pattern=|/usr/share/apport/apport -p%p -s%s -c%c -d%d -P%P -u%u -g%g -- %E
ulimit_c=0

@@@ end
`

// fixtureHardened is the same box after all playbooks were applied.
const fixtureHardened = `
@@@ meta
root=1
user=admin
ssh_connection=198.51.100.9 40000 10.0.0.5 2222
hostname=hard

@@@ os-release
ID=ubuntu
VERSION_ID="24.04"
PRETTY_NAME="Ubuntu 24.04.1 LTS"

@@@ sshd-T
port 2222
permitrootlogin prohibit-password
maxauthtries 3
passwordauthentication no
permitemptypasswords no
x11forwarding no
ciphers chacha20-poly1305@openssh.com,aes256-gcm@openssh.com
kexalgorithms sntrup761x25519-sha512@openssh.com,curve25519-sha256
macs hmac-sha2-512-etm@openssh.com

@@@ listening
tcp   LISTEN 0      4096         0.0.0.0:2222      0.0.0.0:*    users:(("sshd",pid=712,fd=3))
tcp   LISTEN 0      4096            [::]:2222         [::]:*    users:(("sshd",pid=712,fd=4))
tcp   LISTEN 0      511        127.0.0.1:8080      0.0.0.0:*    users:(("app",pid=900,fd=6))

@@@ authorized-keys
admin 1000 700 600 1

@@@ pam-sshd
auth required pam_google_authenticator.so nullok
@include common-auth
### modules
/usr/lib/x86_64-linux-gnu/security/pam_google_authenticator.so

@@@ ufw
Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
2222/tcp                   LIMIT IN    Anywhere
80,443/tcp                 ALLOW IN    Anywhere
2222/tcp (v6)              LIMIT IN    Anywhere (v6)

@@@ firewalld
__MISSING__

@@@ nft
table inet filter {
	chain input {
		type filter hook input priority filter; policy drop;
		tcp dport 2222 accept
	}
}

@@@ iptables
-P INPUT DROP
-A ufw-user-input -p tcp -m tcp --dport 2222 -j ACCEPT

@@@ fail2ban
installed=yes
active=active
### status
Status
|- Number of jail:	1
` + "`" + `- Jail list:	sshd
### jail-conf
## /etc/fail2ban/jail.local
[sshd]
enabled = true
maxretry = 5

@@@ updates
pkg=apt
unattended_installed=install ok installed
### periodic
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
timer=enabled
### pending
upgradable=0
security=0
### reboot
reboot_required=no

@@@ sudoers
Defaults	env_reset
root	ALL=(ALL:ALL) ALL
%sudo	ALL=(ALL:ALL) ALL

@@@ passwd
root:x:0:0:root:/root:/bin/bash
admin:x:1000:1000::/home/admin:/bin/bash

@@@ shadow-empty

@@@ sysctl
net.ipv4.tcp_syncookies=1
net.ipv4.conf.all.rp_filter=1
net.ipv4.conf.default.rp_filter=1
net.ipv4.icmp_echo_ignore_broadcasts=1
net.ipv4.ip_forward=0

@@@ docker
docker=no

@@@ swap
Filename				Type		Size		Used		Priority
/swapfile                               file		2097148		0		-2
### free
Swap:           2047           0        2047

@@@ time
NTPSynchronized=yes
### services
chronyd=active

@@@ journald
SystemMaxUse=500M
### usage
Archived and active journals take up 120.0M in the file system.

@@@ coredumps
core_pattern=core
ulimit_c=0
Storage=none

@@@ end
`

// fixtureNoSudo is a Debian 12 box seen from an unprivileged account.
const fixtureNoSudo = `
@@@ meta
root=0
user=deploy
ssh_connection=

@@@ os-release
ID=debian
VERSION_ID="12"

@@@ sshd-T
__NOSUDO__

@@@ sshd-config
### /etc/ssh/sshd_config.d/50-cloud-init.conf
PasswordAuthentication no
### /etc/ssh/sshd_config
Include /etc/ssh/sshd_config.d/*.conf
#PermitRootLogin prohibit-password
Port 22
X11Forwarding yes
Match User backup
    PasswordAuthentication yes

@@@ listening
tcp   LISTEN 0      128          0.0.0.0:22        0.0.0.0:*

@@@ authorized-keys
__NOSUDO__

@@@ pam-sshd
@include common-auth
### modules

@@@ ufw
__NOSUDO__

@@@ firewalld
__MISSING__

@@@ nft
__NOSUDO__

@@@ iptables
__NOSUDO__

@@@ fail2ban
installed=yes
active=active
### status
__NOSUDO__
### jail-conf

@@@ updates
pkg=apt
unattended_installed=install ok installed
### periodic
APT::Periodic::Unattended-Upgrade "1";
### pending
upgradable=?
security=?
### reboot
reboot_required=no

@@@ sudoers
__NOSUDO__

@@@ passwd
root:x:0:0:root:/root:/bin/bash
deploy:x:1000:1000::/home/deploy:/bin/bash

@@@ shadow-empty
__NOSUDO__

@@@ sysctl
net.ipv4.tcp_syncookies=1
net.ipv4.conf.all.rp_filter=1
net.ipv4.icmp_echo_ignore_broadcasts=1
net.ipv4.ip_forward=0

@@@ docker
docker=yes

@@@ swap
Filename				Type		Size		Used		Priority
/dev/sda2                               partition	1048572		0		-2

@@@ time
System clock synchronized: yes
### services

@@@ journald
__MISSING__

@@@ coredumps
core_pattern=core

@@@ end
`

func byID(t *testing.T, fs []Finding, id string) Finding {
	t.Helper()
	for _, f := range fs {
		if f.Check.ID == id {
			return f
		}
	}
	t.Fatalf("finding %s missing", id)
	return Finding{}
}

func expectStatus(t *testing.T, fs []Finding, id string, want Status) {
	t.Helper()
	if f := byID(t, fs, id); f.Status != want {
		t.Errorf("%s: status %s, want %s (evidence: %s)", id, f.Status, want, f.Evidence)
	}
}

func TestCatalogue(t *testing.T) {
	if n := len(Checks); n < 24 || n > 30 {
		t.Fatalf("catalogue has %d checks, want 24..30", n)
	}
	seen := map[string]bool{}
	for _, c := range Checks {
		if seen[c.ID] {
			t.Errorf("duplicate check id %s", c.ID)
		}
		seen[c.ID] = true
		if _, ok := rules[c.ID]; !ok {
			t.Errorf("check %s has no rule", c.ID)
		}
		if c.Title == "" || c.Advice == "" {
			t.Errorf("check %s lacks title or advice", c.ID)
		}
		if c.Weight != c.Severity.Weight() {
			t.Errorf("check %s weight %d does not match severity %s", c.ID, c.Weight, c.Severity)
		}
	}
	for id := range rules {
		if !seen[id] {
			t.Errorf("rule %s has no catalogue entry", id)
		}
	}
}

func TestFreshUbuntu(t *testing.T) {
	fs, score := Evaluate(fixtureFresh, nil, inventory.Direct)
	if len(fs) != len(Checks) {
		t.Fatalf("got %d findings, want %d", len(fs), len(Checks))
	}
	if score.Total >= 40 {
		t.Errorf("fresh box scored %d, want < 40", score.Total)
	}
	for _, id := range []string{
		"ssh.password_auth", "ssh.root_login", "ssh.protocol_algos", "ssh.max_auth_tries", "ssh.x11",
		"ssh.authorized_keys_perms", "fw.enabled", "fw.default_deny", "bf.fail2ban", "bf.sshd_jail",
		"upd.unattended", "upd.pending_security", "usr.uid0", "usr.empty_password",
		"sys.sysctl", "sys.swap", "sys.journald_limit",
	} {
		expectStatus(t, fs, id, StatusFail)
	}
	expectStatus(t, fs, "ssh.empty_passwords", StatusPass)
	expectStatus(t, fs, "fw.ssh_allowed", StatusWarn) // not allowed yet, firewall off → warn before enabling
	expectStatus(t, fs, "upd.reboot_required", StatusWarn)
	expectStatus(t, fs, "usr.sudo_nopasswd", StatusWarn)
	expectStatus(t, fs, "ssh.port_default", StatusInfo)
	expectStatus(t, fs, "ssh.totp", StatusInfo)
	expectStatus(t, fs, "sys.ntp", StatusPass)
	expectStatus(t, fs, "sys.os_eol", StatusPass)
	expectStatus(t, fs, "net.listening_public", StatusInfo)

	if f := byID(t, fs, "net.listening_public"); !strings.Contains(f.Evidence, "tcp/80 nginx") || !strings.Contains(f.Evidence, "tcp/3306 mysqld") || strings.Contains(f.Evidence, "tcp/22") || strings.Contains(f.Evidence, "/53") {
		t.Errorf("listening evidence: %s", f.Evidence)
	}
	if f := byID(t, fs, "usr.uid0"); !strings.Contains(f.Evidence, "backdoor") {
		t.Errorf("uid0 evidence: %s", f.Evidence)
	}
	if f := byID(t, fs, "ssh.protocol_algos"); !strings.Contains(f.Evidence, "diffie-hellman-group1") {
		t.Errorf("algos evidence: %s", f.Evidence)
	}
	if f := byID(t, fs, "ssh.authorized_keys_perms"); !strings.Contains(f.Evidence, "root") || strings.Contains(f.Evidence, "ubuntu") {
		t.Errorf("authorized_keys evidence: %s", f.Evidence)
	}
	if f := byID(t, fs, "sys.sysctl"); !strings.Contains(f.Evidence, "icmp_echo_ignore_broadcasts=0") || !strings.Contains(f.Evidence, "ip_forward=1") || strings.Contains(f.Evidence, "rp_filter") {
		t.Errorf("sysctl evidence: %s", f.Evidence)
	}
	if score.ByCategory[CatSSH] >= 50 || score.ByCategory[CatNetwork] != 100 {
		t.Errorf("by category: %v", score.ByCategory)
	}
	if score.Failed == 0 || score.Passed == 0 {
		t.Errorf("counters: %+v", score)
	}

	// Sorted: all fails first, criticals before the rest.
	if fs[0].Status != StatusFail || fs[0].Check.Severity != SevCritical {
		t.Errorf("first finding %+v", fs[0])
	}
	lastRank := -1
	for _, f := range fs {
		if r := f.Status.rank(); r < lastRank {
			t.Fatalf("findings not sorted by status: %s after rank %d", f.Status, lastRank)
		} else {
			lastRank = r
		}
	}
}

func TestHardened(t *testing.T) {
	fs, score := Evaluate(fixtureHardened, nil, inventory.Direct)
	if score.Total < 90 {
		for _, f := range fs {
			if f.Status == StatusFail || f.Status == StatusWarn {
				t.Logf("%s: %s — %s", f.Check.ID, f.Status, f.Evidence)
			}
		}
		t.Errorf("hardened box scored %d, want >= 90", score.Total)
	}
	for _, id := range []string{
		"ssh.password_auth", "ssh.root_login", "ssh.max_auth_tries", "ssh.x11", "ssh.empty_passwords",
		"ssh.protocol_algos", "ssh.authorized_keys_perms", "ssh.totp", "ssh.port_default",
		"fw.enabled", "fw.default_deny", "fw.ssh_allowed", "bf.fail2ban", "bf.sshd_jail",
		"upd.unattended", "upd.pending_security", "upd.reboot_required",
		"usr.uid0", "usr.empty_password", "usr.sudo_nopasswd",
		"sys.sysctl", "sys.swap", "sys.ntp", "sys.journald_limit", "sys.coredumps", "sys.os_eol",
		"net.listening_public",
	} {
		expectStatus(t, fs, id, StatusPass)
	}
	expectStatus(t, fs, "usr.stale_keys", StatusInfo)
	if f := byID(t, fs, "fw.ssh_allowed"); !strings.Contains(f.Evidence, "2222") {
		t.Errorf("ssh_allowed evidence: %s", f.Evidence)
	}
	for c, v := range score.ByCategory {
		if v != 100 {
			t.Errorf("category %s = %d", c, v)
		}
	}
	if len(Prioritized(fs)) != 0 {
		t.Errorf("hardened box should have no priorities")
	}
	// No Tor rule on a direct route.
	for _, f := range fs {
		if f.Check.ID == TorExitRisk.ID {
			t.Errorf("tor finding on direct route")
		}
	}
}

func TestNoSudo(t *testing.T) {
	fs, score := Evaluate(fixtureNoSudo, nil, inventory.Direct)
	for _, id := range []string{
		"ssh.authorized_keys_perms", "usr.stale_keys", "usr.empty_password", "usr.sudo_nopasswd",
		"fw.enabled", "fw.default_deny", "fw.ssh_allowed", "bf.sshd_jail", "upd.pending_security",
	} {
		expectStatus(t, fs, id, StatusUnknown)
		if f := byID(t, fs, id); !strings.Contains(f.Detail, "root") {
			t.Errorf("%s: unknown without root advice: %q", id, f.Detail)
		}
	}
	// Fallback to sshd_config text works without root; drop-in wins and Match is ignored.
	expectStatus(t, fs, "ssh.password_auth", StatusPass)
	expectStatus(t, fs, "ssh.root_login", StatusPass) // upstream default prohibit-password
	expectStatus(t, fs, "ssh.x11", StatusFail)
	expectStatus(t, fs, "ssh.protocol_algos", StatusUnknown)
	expectStatus(t, fs, "bf.fail2ban", StatusPass)
	expectStatus(t, fs, "sys.journald_limit", StatusInfo)
	expectStatus(t, fs, "sys.ntp", StatusPass)
	expectStatus(t, fs, "sys.swap", StatusPass)
	expectStatus(t, fs, "sys.sysctl", StatusPass) // ip_forward skipped because of Docker
	if f := byID(t, fs, "sys.os_eol"); f.Status != StatusWarn || !strings.Contains(f.Evidence, "debian 12") {
		t.Errorf("debian 12 in Nov 2026 should be in LTS-only: %s %s", f.Status, f.Evidence)
	}
	if score.Unknown < 9 {
		t.Errorf("unknown count %d", score.Unknown)
	}
	expectStatus(t, fs, "ssh.max_auth_tries", StatusFail) // upstream default 6 when not set in config
	// Unknowns never deduct points: only x11 (2), MaxAuthTries (5) and EOL warn (7) do.
	if score.Total != 100-2-5-7 {
		t.Errorf("score %d", score.Total)
	}
}

func TestGarbageInput(t *testing.T) {
	for _, raw := range []string{"", "garbage\nno sections", "@@@ meta\n", "@@@ sshd-T\n__FAILED__\n@@@ end"} {
		fs, score := Evaluate(raw, nil, inventory.ViaTor)
		if len(fs) != len(Checks) {
			t.Errorf("%q: %d findings", raw, len(fs))
		}
		if score.Total < 0 || score.Total > 100 {
			t.Errorf("%q: score %d", raw, score.Total)
		}
	}
}

func TestEnvFallbacks(t *testing.T) {
	env := &inventory.Environment{SSHPort: 2222, Docker: true, Distro: "rocky", Version: "9.3"}
	raw := "@@@ meta\nroot=0\n@@@ sysctl\nnet.ipv4.tcp_syncookies=1\nnet.ipv4.conf.all.rp_filter=1\nnet.ipv4.icmp_echo_ignore_broadcasts=1\nnet.ipv4.ip_forward=1\n@@@ end"
	fs, _ := Evaluate(raw, env, inventory.Direct)
	expectStatus(t, fs, "sys.sysctl", StatusPass)
	expectStatus(t, fs, "ssh.port_default", StatusPass)
	if f := byID(t, fs, "sys.os_eol"); f.Status != StatusPass || !strings.Contains(f.Evidence, "rocky 9.3") {
		t.Errorf("eol via env: %s %s", f.Status, f.Evidence)
	}
}

func TestPrioritized(t *testing.T) {
	fs, _ := Evaluate(fixtureFresh, nil, inventory.Direct)
	top := Prioritized(fs)
	if len(top) != 5 {
		t.Fatalf("got %d priorities, want 5", len(top))
	}
	for i := range top {
		if top[i].Status != StatusFail {
			t.Errorf("priority %d is %s", i, top[i].Status)
		}
		if i > 0 && top[i].Deduction() > top[i-1].Deduction() {
			t.Errorf("priorities not ordered by weight: %v", top)
		}
	}
	if top[0].Check.Weight != 15 {
		t.Errorf("first priority weight %d", top[0].Check.Weight)
	}
	// Warnings top up when there are fewer than five fails.
	few := []Finding{
		{Check: Checks[0], Status: StatusFail},
		{Check: mk("x", "x", CatSSH, SevHigh, "", "x"), Status: StatusWarn},
		{Check: mk("y", "y", CatSSH, SevInfo, "", "y"), Status: StatusWarn},
	}
	if got := Prioritized(few); len(got) != 2 || got[1].Check.ID != "x" {
		t.Errorf("top-up: %+v", got)
	}
}

func TestTorRule(t *testing.T) {
	fs, score := Evaluate(fixtureHardened, nil, inventory.ViaTor)
	var tor *Finding
	for i := range fs {
		if fs[i].Check.ID == TorExitRisk.ID {
			tor = &fs[i]
		}
	}
	if tor == nil {
		t.Fatal("tor exit risk finding missing on Tor route with active fail2ban")
	}
	if tor.Status != StatusWarn || !strings.Contains(tor.Detail, "Tor") || !strings.Contains(tor.Evidence, "198.51.100.9") {
		t.Errorf("tor finding: %+v", tor)
	}
	if !strings.Contains(tor.Check.Advice, "jump") {
		t.Errorf("advice should mention jump host: %s", tor.Check.Advice)
	}
	if score.Total < 90 {
		t.Errorf("tor warning must not cost points: %d", score.Total)
	}
	// Chain containing Tor also triggers; fresh box (no fail2ban) does not.
	chain := inventory.Route{Name: "c", Hops: []inventory.Hop{{Kind: inventory.HopSocks5, Addr: "127.0.0.1:1080"}, {Kind: inventory.HopTor}}}
	fs, _ = Evaluate(fixtureHardened, nil, chain)
	if _, ok := find(fs, TorExitRisk.ID); !ok {
		t.Error("chain with tor hop should trigger")
	}
	fs, _ = Evaluate(fixtureFresh, nil, inventory.ViaTor)
	if _, ok := find(fs, TorExitRisk.ID); ok {
		t.Error("no fail2ban → no tor finding")
	}
}

func find(fs []Finding, id string) (Finding, bool) {
	for _, f := range fs {
		if f.Check.ID == id {
			return f, true
		}
	}
	return Finding{}, false
}

func TestAssess(t *testing.T) {
	fake := &remote.Fake{Responses: map[string]sshx.Result{"sh -s": {Stdout: fixtureHardened}}}
	fs, score, err := Assess(context.Background(), fake, nil, inventory.Direct)
	if err != nil {
		t.Fatal(err)
	}
	if string(fake.Inputs["sh -s"]) != Script {
		t.Error("script not passed on stdin")
	}
	if score.Total < 90 || len(fs) != len(Checks) {
		t.Errorf("score %d, %d findings", score.Total, len(fs))
	}

	trunc := &remote.Fake{Responses: map[string]sshx.Result{"sh -s": {Stdout: strings.Split(fixtureFresh, "@@@ ufw")[0], Code: 1}}}
	fs, _, err = Assess(context.Background(), trunc, nil, inventory.Direct)
	if err != ErrIncomplete || len(fs) == 0 {
		t.Errorf("truncated: err=%v findings=%d", err, len(fs))
	}

	empty := &remote.Fake{Responses: map[string]sshx.Result{"sh -s": {Stdout: "", Stderr: "sh: not found", Code: 127}}}
	if _, _, err = Assess(context.Background(), empty, nil, inventory.Direct); err == nil {
		t.Error("expected error for empty output")
	}
}

func TestScript(t *testing.T) {
	if !strings.HasSuffix(strings.TrimSpace(Script), "exit 0") || !strings.Contains(Script, "sec end") {
		t.Error("script must end with the end marker and exit 0")
	}
	for _, s := range []string{"meta", "os-release", "sshd-T", "sshd-config", "listening", "authorized-keys", "pam-sshd", "ufw", "firewalld", "nft", "iptables", "fail2ban", "updates", "sudoers", "passwd", "shadow-empty", "sysctl", "docker", "swap", "time", "journald", "coredumps"} {
		if !strings.Contains(Script, "sec "+s+"\n") {
			t.Errorf("script lacks section %s", s)
		}
	}
	if strings.Contains(Script, "sudo ") && !strings.Contains(Script, "sudo -n") {
		t.Error("sudo must be non-interactive")
	}
	if strings.Contains(Script, "`") {
		t.Error("backticks would break the Go raw string")
	}
}

func TestFirewallVariants(t *testing.T) {
	base := "@@@ meta\nroot=1\n@@@ sshd-T\nport 22\n"
	cases := []struct {
		name    string
		sec     string
		enabled Status
		deny    Status
		ssh     Status
	}{
		{"firewalld", "@@@ ufw\n__MISSING__\n@@@ firewalld\nservice=active\n### state\nrunning\n### list-all\npublic (active)\n  target: default\n  services: cockpit dhcpv6-client ssh\n  ports: \n@@@ end", StatusPass, StatusPass, StatusPass},
		{"firewalld-port", "@@@ ufw\n__MISSING__\n@@@ firewalld\nservice=active\n### state\nrunning\n### list-all\n  target: ACCEPT\n  services: dhcpv6-client\n  ports: 22/tcp 8080/tcp\n@@@ end", StatusPass, StatusFail, StatusPass},
		{"nft-only", "@@@ ufw\n__MISSING__\n@@@ firewalld\n__MISSING__\n@@@ nft\ntable inet filter {\n chain input {\n  type filter hook input priority 0; policy drop;\n  tcp dport { 22, 80, 443 } accept\n }\n}\n@@@ end", StatusPass, StatusPass, StatusPass},
		{"iptables-legacy", "@@@ ufw\n__MISSING__\n@@@ firewalld\n__MISSING__\n@@@ nft\n__MISSING__\n@@@ iptables\n-P INPUT DROP\n-A INPUT -p tcp -m multiport --dports 80,443 -j ACCEPT\n@@@ end", StatusPass, StatusPass, StatusFail},
		{"ufw-active-no-ssh", "@@@ ufw\nStatus: active\nDefault: deny (incoming), allow (outgoing), disabled (routed)\n\nTo Action From\n80/tcp ALLOW IN Anywhere\n@@@ end", StatusPass, StatusPass, StatusFail},
		{"ufw-openssh-profile", "@@@ ufw\nStatus: active\nDefault: deny (incoming), allow (outgoing), disabled (routed)\n\nTo Action From\nOpenSSH ALLOW IN Anywhere\n@@@ end", StatusPass, StatusPass, StatusPass},
		{"none", "@@@ ufw\n__MISSING__\n@@@ firewalld\n__MISSING__\n@@@ nft\n__MISSING__\n@@@ iptables\n__MISSING__\n@@@ end", StatusFail, StatusFail, StatusInfo},
	}
	for _, c := range cases {
		fs, _ := Evaluate(base+c.sec, nil, inventory.Direct)
		t.Run(c.name, func(t *testing.T) {
			expectStatus(t, fs, "fw.enabled", c.enabled)
			expectStatus(t, fs, "fw.default_deny", c.deny)
			expectStatus(t, fs, "fw.ssh_allowed", c.ssh)
		})
	}
}

func TestSections(t *testing.T) {
	s := Sections("junk\n@@@ a\n1\n2\n\n@@@ b\n\n@@@ end\n")
	if s["a"] != "1\n2" || s["b"] != "" {
		t.Errorf("%#v", s)
	}
	if _, ok := s["end"]; !ok {
		t.Error("end marker missing")
	}
}

func TestEveryCheckExplained(t *testing.T) {
	all := append(append([]Check{}, Checks...), TorExitRisk)
	for _, c := range all {
		e := c.Explain
		if e.What == "" || e.Why == "" || e.How == "" {
			t.Errorf("%s: plain-language explanation is incomplete: %+v", c.ID, e)
		}
	}
	for id := range explanations {
		if _, ok := ByID(id); !ok {
			t.Errorf("explanation for unknown check %q", id)
		}
	}
}
