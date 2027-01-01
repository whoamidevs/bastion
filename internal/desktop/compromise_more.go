package desktop

import (
	"net"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The second half of «Признаки взлома»: rootkits and the kernel, tampered
// logins (PAM, sudo, sshd), hidden files and web shells, connections,
// containers and wiped logs. The checks follow what incident responders
// publish: Elastic Security Labs on Linux persistence, Aqua on perfctl,
// Huntress and Wiz on React2Shell, Sandfly on BPFDoor.

// compRev grows when checks are added that compare with a remembered state. A
// server remembered by an older Bastion has nothing to compare them with, so
// their first run is a "first check" of its own.
const compRev = 2

// compCheck is what every group of checks needs.
type compCheck struct {
	secs   map[string]string
	base   compBaseline
	first  bool // nothing remembered yet
	fresh  bool // nothing remembered yet for the checks in this file
	passwd map[string]int
	uid0   []string
}

// add files a finding unless it was marked normal.
func (c *compCheck) add(s *CompSection, f CompFinding) {
	if !c.base.Known[f.Key] {
		s.Findings = append(s.Findings, f)
	}
}

func (c *compCheck) isNew(k string) bool { return !c.first && !c.base.Known[k] && !c.base.Seen[k] }

// hit is a finding that is wrong at any time, on the first check too.
func (c *compCheck) hit(s *CompSection, level string, f CompFinding) {
	f.Level = level
	f.New = !c.fresh && c.isNew(f.Key)
	c.add(s, f)
}

// novel is a finding that only matters when it appears later: the first check
// shows it once and remembers it.
func (c *compCheck) novel(s *CompSection, f CompFinding) {
	if c.fresh {
		f.Level, f.Advice = "info", ""
		f.Detail += " Bastion Terminal запомнил это как есть."
		c.add(s, f)
		return
	}
	f.Detail += " Раньше этого не было."
	c.hit(s, "warn", f)
}

const compromiseMoreScript = `T2=""; has timeout && T2="timeout 45"
# unowned prints the files from stdin that no package brought.
unowned() {
  if has dpkg; then L="cat /var/lib/dpkg/info/*.list /var/lib/dpkg/diversions"; elif has rpm; then L="rpm -qal"; else cat >/dev/null; echo "@@nopkg"; return; fi
  { cat; echo "@@owned"; eval "$L" 2>/dev/null; } | awk '!d&&$0=="@@owned"{d=1;next} {k=$0; sub(/^\/usr\//,"/",k)} !d{a[k]=$0;next} (k in a){delete a[k]} END{for(k in a) if(k!="") print a[k]}' | sort
}
sec caps
# In portions: getcap stopped by the time limit loses all it has found.
CD=""; for d in /usr/bin /usr/sbin /usr/local/bin /usr/local/sbin /usr/lib /root /tmp /var/tmp /home /srv /opt /usr/local/lib; do [ -d "$d" ] && [ ! -L "$d" ] && CD="$CD $d"; done
has getcap && $T2 find $CD -xdev -type f -perm -100 -exec getcap {} + 2>/dev/null | head -n 100
sec sshdconf
SSHDT=$(sshd -T 2>/dev/null | grep -E '^(permitemptypasswords|authorizedkeyscommand|trustedusercakeys|authorizedkeysfile) ')
printf '%s\n' "$SSHDT"
sec unowned
{
  find /bin/ /sbin/ /usr/bin /usr/sbin -xdev -type f 2>/dev/null
  for f in /etc/init.d/* /etc/update-motd.d/* /etc/udev/rules.d/* /run/udev/rules.d/* /usr/local/lib/udev/rules.d/* /etc/apt/apt.conf.d/* \
    /etc/NetworkManager/dispatcher.d/* /etc/networkd-dispatcher/*/* /etc/network/if-*.d/* /etc/dhcp/dhclient-*-hooks.d/* \
    /etc/systemd/system-generators/* /run/systemd/system-generators/* /usr/local/lib/systemd/system-generators/* /usr/lib/systemd/system-generators/* /lib/systemd/system-generators/* \
    /lib/security/pam_*.so /lib64/security/pam_*.so /lib/*/security/pam_*.so /usr/lib/security/pam_*.so /usr/lib64/security/pam_*.so /usr/lib/*/security/pam_*.so \
    $(printf '%s\n' "$SSHDT" | sed -n 's/^authorizedkeyscommand \(\/[^ ]*\).*/\1/p'); do
    [ -f "$f" ] && [ ! -L "$f" ] && printf '%s\n' "$f"
  done
} | unowned | head -n 300
sec shadowed
for d in /usr/local/bin /usr/local/sbin /root/.local/bin /home/*/.local/bin /root/bin /home/*/bin; do
  for n in ls ps top lsof ldd crontab ss netstat find who w last lastlog login su sudo passwd ssh sshd lsmod; do [ -e "$d/$n" ] && printf '%s\n' "$d/$n"; done
done
sec hooks
hook() { printf '@@f %s\n' "$1"; cut -c1-400 | head -n 20; }
for f in /etc/init.d/* /etc/update-motd.d/* /etc/NetworkManager/dispatcher.d/* /etc/networkd-dispatcher/*/* /etc/network/if-*.d/* /etc/dhcp/dhclient-*-hooks.d/* /etc/systemd/system-generators/* /usr/local/lib/systemd/system-generators/* /etc/ld.so.conf /etc/ld.so.conf.d/*; do
  [ -f "$f" ] || continue
  R=$(grep -av '^[[:space:]]*#' "$f" 2>/dev/null | grep -aE 'curl|wget|base64|/dev/tcp|/tmp/|/dev/shm|nc |socat|chattr|xmrig|stratum|/\.')
  [ -n "$R" ] && printf '%s\n' "$R" | hook "$f"
done
for f in /etc/udev/rules.d/* /run/udev/rules.d/* /usr/local/lib/udev/rules.d/*; do
  [ -f "$f" ] || continue
  R=$(grep -av '^[[:space:]]*#' "$f" 2>/dev/null | grep -aE '(RUN|PROGRAM)([{][a-z]+[}])?[+:=]')
  [ -n "$R" ] && printf '%s\n' "$R" | hook "$f"
done
for f in /etc/apt/apt.conf.d/*; do
  [ -f "$f" ] || continue
  R=$(grep -avE '^[[:space:]]*(//|#)' "$f" 2>/dev/null | grep -aA3 'Invoke')
  [ -n "$R" ] && printf '%s\n' "$R" | hook "$f"
done
for f in /etc/rc.local /etc/rc.d/rc.local; do
  [ -x "$f" ] && [ ! -L "$f" ] || continue
  R=$(grep -avE '^[[:space:]]*(#|exit 0|touch /var/lock/subsys/local|$)' "$f" 2>/dev/null)
  [ -n "$R" ] && printf '%s\n' "$R" | hook "$f"
done
sec userunits
for f in /root/.config/systemd/user/*.service /root/.config/systemd/user/.*.service /home/*/.config/systemd/user/*.service /home/*/.config/systemd/user/.*.service /etc/systemd/user/*.service /etc/systemd/user/.*.service /etc/systemd/system/.*.service /usr/lib/systemd/system/.*.service; do
  [ -f "$f" ] && [ ! -L "$f" ] && printf '%s\t%s\n' "$f" "$(grep -am1 '^ExecStart=' "$f" 2>/dev/null | cut -d= -f2- | cut -c1-300)"
done
sec procs2
for p in /proc/[0-9]*; do
  e=$(readlink "$p/exe" 2>/dev/null) || continue
  n=""; { read -r n < "$p/comm"; } 2>/dev/null
  c=$(tr '\0\t\n' '   ' 2>/dev/null < "$p/cmdline" | cut -c1-300)
  r=""
  case "$n" in
    kworker*|ksoftirqd*|kthreadd|kswapd*|khugepaged|migration/*|rcu_*|kdmtmpflush) r=kthread;;
    systemd-logind|systemd-journal|systemd-udevd|sshd|cron|crond|dbus-daemon|auditd|rsyslogd) case "$e" in /usr/*|/lib/*|/bin/*|/sbin/*|/snap/*|/nix/*) ;; *) r=daemon;; esac;;
  esac
  case "$c" in
    "[kworker"*|"[ksoftirqd"*|"[kthreadd"*|"[kswapd"*|"[khugepaged"*|"[migration/"*|"[rcu_"*|"[kcached"*|"[kaluad"*|"[kstrp"*|"[watchdogd]"*|"[ksmd]"*|"[mm_percpu_wq]"*|"[slub_flushwq]"*|"[raid5wq]"*|"[card0-crtc8]"*) r=kthread;;
    *stratum+tcp*|*stratum+ssl*|*xmrig*|*--donate-level*|*randomx*) r=miner;;
    *gs-netcat*|*gsocket*) r=backdoor;;
  esac
  l=$(tr '\0' '\n' 2>/dev/null < "$p/environ" | sed -n 's/^LD_PRELOAD=//p' | head -n 1 | cut -c1-200)
  [ -n "$r$l" ] || continue
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "${p#/proc/}" "$(stat -c %U "$p" 2>/dev/null)" "$n" "$e" "$r" "$l" "$c"
done
sec procmounts
awk '$2 ~ /^\/proc\/[0-9]+(\/|$)/ {print $2}' /proc/mounts 2>/dev/null
sec hidproc
if [ "$(id -u)" = 0 ] && [ -d /sys/fs/cgroup ]; then
  # The kernel's own list of processes against what a listing of /proc shows.
  gone() { { find /sys/fs/cgroup -name cgroup.procs -exec cat {} + 2>/dev/null; echo "@"; for p in /proc/[0-9]*; do echo "${p#/proc/}"; done; } | awk '$0=="@"{d=1;next} !d{a[$0]=1;next} {delete a[$0]} END{for(k in a) if(k+0>0) print k}'; }
  A=$(gone)
  if [ -n "$A" ]; then
    sleep 1; B=" $(gone | tr '\n' ' ')"
    for p in $A; do case "$B" in *" $p "*) printf '%s\t%s\n' "$p" "$(cat "/proc/$p/comm" 2>/dev/null)";; esac; done | head -n 20
  fi
fi
sec kmods
if [ -d "/lib/modules/$(uname -r)" ]; then
  echo "@@taint $(cat /proc/sys/kernel/tainted 2>/dev/null)"
  M=" $(cut -d' ' -f1 /proc/modules 2>/dev/null | tr '\n' ' ')"
  for m in /sys/module/*; do
    [ -f "$m/initstate" ] || continue
    n=${m##*/}; t=""; { read -r t < "$m/taint"; } 2>/dev/null
    case "$M" in *" $n "*) l=listed;; *) sleep 1; [ -f "$m/initstate" ] && grep -q live "$m/initstate" 2>/dev/null || continue; grep -q "^$n " /proc/modules && l=listed || l=hidden;; esac
    printf '%s\t%s\t%s\n' "$n" "$l" "$t"
  done
fi
sec ksyms
grep -ioE 'hacked_(kill|getdents(64)?)|hook(ed)?_getdents(64)?|diamorphine[a-z_]*|reptile_[a-z_]*|khook_[a-z_]*|kovid_[a-z_]*|suterusu[a-z_]*' /proc/kallsyms 2>/dev/null | sort -u | head -n 5
sec ioc
for f in /root/.config/cron/perfcc /usr/bin/perfcc /usr/bin/perfctl /usr/lib/libpprocps.so /usr/lib/libfsnkdev.so /usr/bin/wizlmsh /lib/libgcwrap.so /usr/lib/libgcwrap.so /bin/.local /tmp/.xdiag /tmp/.apid /tmp/smpr \
  /usr/share/zov_f /lib64/libs.so /dev/shm/kdmtmpflush /var/run/haldrund.pid \
  /var/tmp/systemd-logind /tmp/corn /tmp/defunctr /dev/health \
  /tmp/kinsing /var/tmp/kinsing /etc/kinsing /etc/data/kinsing /tmp/kdevtmpfsi /var/tmp/kdevtmpfsi /etc/libsystem.so /usr/local/lib/libprocesshider.so \
  /lib/libntpVnQE6mk /lib/libseconf /lib/libudev4.so /lib/udev/udev /etc/cron.hourly/gcc.sh /reptile /tmp/.X25-unix /tmp/.X19-unix \
  /root/.configrc* /home/*/.configrc* /usr/bin/gs-dbus /root/.config/htop/defunct /home/*/.config/htop/defunct /var/www/.config/htop/defunct; do
  { [ -e "$f" ] || [ -L "$f" ]; } && printf '%s\n' "$f"
done
sec tmpexec
$T2 find /tmp /var/tmp /dev/shm -xdev -type f -perm -100 ! -name '*.so' ! -name '*.so.*' ! -name '*.node' ! -path '*/go-build*' ! -path '*/node_modules/*' ! -path '*/pip-*' 2>/dev/null | head -n 200 | while IFS= read -r f; do
  case "$(head -c 4 "$f" 2>/dev/null | od -An -c | tr -d ' \n')" in 177ELF) printf 'elf\t%s\n' "$f";; '#!'*) printf 'script\t%s\n' "$f";; esac
done | head -n 60
sec devfiles
find /dev -xdev -type f 2>/dev/null | head -n 20 | while IFS= read -r f; do [ -x "$f" ] && printf 'x\t%s\n' "$f" || printf -- '-\t%s\n' "$f"; done
sec hidbin
{ find /bin/ /sbin/ /usr/bin /usr/sbin /usr/local/bin /usr/local/sbin -xdev -maxdepth 1 -name '.?*' ! -name '*.hmac' 2>/dev/null
  $T2 find /usr/lib /etc -xdev -maxdepth 4 -name .git -prune -o -type f -name '.?*' -perm -100 -print 2>/dev/null; } | unowned | head -n 40
sec attrs
if has lsattr; then
  lsattr -d /etc/passwd /etc/shadow /etc/sudoers /etc/hosts /etc/crontab /etc/cron.d /etc/cron.d/* /var/spool/cron /var/spool/cron/* /var/spool/cron/crontabs/* /etc/ld.so.preload /etc/ssh/sshd_config /etc/systemd/system /etc/systemd/system/*.service \
    /root /root/.ssh /root/.ssh/* /home/*/.ssh /home/*/.ssh/* /tmp/* /var/tmp/* /usr/bin /usr/bin/* /usr/sbin/* /usr/local/bin/* 2>/dev/null | awk '$1 ~ /[ia]/' | head -n 40
fi
sec webshell
R=""; for d in /var/www /srv /opt /home /usr/share/nginx/html /usr/local/apache2/htdocs /var/lib/docker/volumes; do [ -d "$d" ] && R="$R $d"; done
[ -n "$R" ] && $T find $R -xdev \( -name node_modules -o -name .git \) -prune -o -type f \( -name '*.php' -o -name '*.phtml' -o -name '*.php[3-8]' \) -size -1000k -exec sh -c '
  grep -laE "(eval|assert|system|shell_exec|passthru|popen|proc_open)[[:space:]]*\([[:space:]]*@?\\\$_(GET|POST|REQUEST|COOKIE)|FilesMan|b374k|c99shell|r57shell" "$@" | sed "s/^/shell	/"
  grep -laE "(eval|assert)[[:space:]]*\([[:space:]]*@?(base64_decode|gzinflate|gzuncompress|str_rot13)[[:space:]]*\(" "$@" | sed "s/^/packed	/"
  for f; do case "$f" in */index.php) ;; */uploads/*) printf "upload\t%s\n" "$f";; esac; done' _ {} + 2>/dev/null | head -n 60
sec pam
grep -HE 'pam_exec|pam_permit|pam_python|pam_script' /etc/pam.d/* 2>/dev/null | grep -vE '^[^:]*:[[:space:]]*#'
sec sudorules
grep -HE 'NOPASSWD|!authenticate' /etc/sudoers /etc/sudoers.d/* 2>/dev/null | grep -vE '^[^:]*:[[:space:]]*#'
sec shadowst
awk -F: '{s="set"; if($2=="")s="empty"; else if($2 ~ /^[!*]/)s="locked"; print $1":"s}' /etc/shadow 2>/dev/null
sec hosts
grep -v '^[[:space:]]*#' /etc/hosts 2>/dev/null | head -n 200
sec listen
ss -Hltnp 2>/dev/null
sec conns
if has ss; then
  # Every container has its own network: look inside each.
  seen=" "; k=0
  for p in self $(ls /proc 2>/dev/null | grep '^[0-9]'); do
    ns=$(readlink "/proc/$p/ns/net" 2>/dev/null) || continue
    case "$seen" in *" $ns "*) continue;; esac
    seen="$seen$ns "; k=$((k+1)); [ "$k" -gt 60 ] && break
    if [ "$p" = self ]; then ss -Htnp state established 2>/dev/null
    elif has nsenter; then nsenter -t "$p" -n ss -Htnp state established 2>/dev/null; fi
  done | head -n 3000
fi
sec rawsock
ss -H -0 -anp 2>/dev/null | head -n 50
sec nat
has iptables && iptables -t nat -S PREROUTING 2>/dev/null | grep -E -- '-s .*-j REDIRECT' | head -n 10
sec containers
if has docker; then
  C=$($T2 docker ps -aq 2>/dev/null) && echo "@@ok"
  [ -n "$C" ] && $T2 docker inspect --format '{{.Name}}	{{.Config.Image}}	{{.HostConfig.Privileged}}	{{.HostConfig.PidMode}}	{{range .Mounts}}{{.Source}}:{{.RW}},{{end}}	{{json .Config.Entrypoint}} {{json .Config.Cmd}}' $C 2>/dev/null
fi
sec logstate
for f in /var/log/auth.log /var/log/syslog /var/log/secure /var/log/messages /var/log/wtmp /var/log/btmp /var/log/lastlog /root/.bash_history /home/*/.bash_history /root/.zsh_history /home/*/.zsh_history; do
  [ -L "$f" ] && [ "$(readlink -f "$f")" = /dev/null ] && printf 'null\t%s\n' "$f"
done
if has systemctl && [ -d /run/systemd/system ]; then
  systemctl is-active --quiet systemd-journald || echo nojournal
  grep -qsE '^[[:space:]]*Storage=none' /etc/systemd/journald.conf /etc/systemd/journald.conf.d/*.conf && echo storagenone
  if systemctl is-active --quiet rsyslog && grep -qsE '^[^#]*auth.*/var/log/auth\.log' /etc/rsyslog.d/50-default.conf /etc/rsyslog.conf && [ ! -e /var/log/auth.log ]; then echo noauth; fi
fi
sec history
for f in /root/.bash_history /home/*/.bash_history /root/.zsh_history /home/*/.zsh_history /var/www/.bash_history; do
  [ -f "$f" ] || continue
  R=$(grep -aE 'xmrig|c3pool|supportxmr|stratum\+|kinsing|/dev/tcp/|gs-netcat|gsocket|history -c|unset HISTFILE|HISTFILE=/dev/null|HISTSIZE=0|(wget|curl).*(/tmp/|/dev/shm/).*chmod' "$f" 2>/dev/null | tail -n 10 | cut -c1-300)
  [ -n "$R" ] && printf '@@f %s\n%s\n' "$f" "$R"
done
`

var (
	// Programs that hand their caller a shell or any file: never SUID.
	reShellTool = regexp.MustCompile(`^(ba|da|z|k|a|c|tc|fi)?sh$|^(busybox|env|find|awk|gawk|mawk|vim?|vim\..*|nano|less|more|cp|mv|dd|tar|tee|sed|nmap|gdb|docker|systemctl|node|nodejs)$|^(python|perl|ruby|php|lua)[0-9.]*$`)
	reBigCap    = regexp.MustCompile(`cap_(setuid|setgid|dac_override|dac_read_search|sys_admin|sys_module|sys_ptrace|chown|fowner|setfcap)`)
	reSSProc    = regexp.MustCompile(`\("([^"]+)",pid=(\d+)`)
	reEvilMod   = regexp.MustCompile(`(?i)^(diamorphine|reptile|puma|kovid|suterusu|adore|nurupo|knark|singularity|hideproc|rootkit)`)
	reGoodLib   = regexp.MustCompile(`(?i)(jemalloc|tcmalloc|mimalloc|nss_wrapper|faketime|libeatmydata|gtk3-nocsd|stderred|proxychains|torsocks|newrelic|datadog|dynatrace|liboneagent)`)
	reSniffOK   = regexp.MustCompile(`^(systemd-network|dhclient|dhcpcd|NetworkManager|tcpdump|lldpd|suricata.*|Suricata.*|snort|keepalived|arpwatch|wpa_supplicant|hostapd|udhcpc|zeek|ntopng|dumpcap|cilium.*|pppoe.*|arping|dnsmasq|sssd|connmand|kea-dhcp4|dhcpd|speaker|calico.*|qemu.*|avahi-autoipd|netplan)$`)
	reShellName = regexp.MustCompile(`^(ba|da|z|k|a)?sh$`)
	reAliasTrap = regexp.MustCompile(`^\s*alias\s+(sudo|su|ssh|passwd)=['"]?([^\s'"]*)`)
	reUpdates   = regexp.MustCompile(`(?i)(^|\.)(ubuntu\.com|debian\.org|docker\.com|docker\.io|github\.com|clamav\.net|virustotal\.com|letsencrypt\.org|centos\.org|almalinux\.org|rockylinux\.org)$`)
	rePamFree   = regexp.MustCompile(`auth\s+(sufficient|\[[^\]]*success=(done|end)[^\]]*\])\s+(\S*/)?pam_permit\.so`)
	reUdevRun   = regexp.MustCompile(`(?:RUN|PROGRAM)(?:\{[a-z]+\})?[+:=]+\s*"([^"]*)"`)
	minerPorts  = map[string]bool{"3333": true, "4444": true, "10128": true, "10343": true, "14433": true, "14444": true, "45700": true}
)

// strictlySuspicious is suspicious without the rules that ordinary system
// scripts trip over (a mention of /tmp, of authorized_keys).
func strictlySuspicious(cmd string) string {
	why := suspicious(cmd)
	if strings.Contains(why, "временной папки") || strings.Contains(why, "ключи входа") {
		return ""
	}
	return why
}

// moreNormalKeys is normalKeys for the checks in this file.
func moreNormalKeys(secs map[string]string, out map[string]bool) {
	for _, l := range parseListen(secs["listen"]) {
		out[l.key()] = true
	}
}

type listener struct{ proc, port string }

func (l listener) key() string {
	p := l.port
	if n, _ := strconv.Atoi(p); n >= 32768 { // picked at random on every start
		p = "*"
	}
	return "listen:" + l.proc + ":" + p
}

// parseListen lists programs that accept connections from outside. Published
// container ports are left to «Порты наружу»: every deploy changes them.
func parseListen(sec string) []listener {
	var out []listener
	for _, ln := range nonEmptyLines(sec) {
		f := strings.Fields(ln)
		m := reSSProc.FindStringSubmatch(ln)
		if len(f) < 5 || m == nil || m[1] == "docker-proxy" {
			continue
		}
		host, port := splitHostPort(f[3])
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			continue
		}
		out = append(out, listener{m[1], port})
	}
	return out
}

func splitHostPort(s string) (string, string) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return s, ""
	}
	h := strings.Trim(s[:i], "[]")
	h, _, _ = strings.Cut(h, "%")
	return strings.TrimPrefix(h, "::ffff:"), s[i+1:]
}

func inHome(p string) bool {
	return strings.HasPrefix(p, "/home/") || strings.HasPrefix(p, "/root/")
}

func sysBinDir(p string) bool {
	switch path.Dir(p) {
	case "/bin", "/sbin", "/usr/bin", "/usr/sbin":
		return true
	}
	return false
}

// moreSUID: file capabilities are SUID's quieter relative.
func (c *compCheck) moreSUID(s *CompSection) {
	for _, ln := range nonEmptyLines(c.secs["caps"]) {
		p, caps, ok := strings.Cut(ln, " ")
		if !ok || !reBigCap.MatchString(caps) {
			continue
		}
		caps = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(caps), "="))
		f := CompFinding{Key: "cap:" + p + "\x00" + caps, Title: p, Path: p}
		if reShellTool.MatchString(path.Base(p)) || tempPath(p) || hiddenPath(p) || inHome(p) {
			f.Detail = "Программе тихо выданы особые права (" + caps + "): с ними любой пользователь становится администратором. Среди SUID-программ её не видно."
			f.Advice = "Если вы не выдавали эти права сами, это запасной вход. Снять их можно командой setcap -r " + p + "."
			c.hit(s, "danger", f)
			continue
		}
		f.Detail = "У программы есть особые права администратора: " + caps + "."
		f.Advice = "Если вы ставили эту программу сами, нажмите «Это моё»."
		c.novel(s, f)
	}
}

// moreBins: strangers among the system programs and stand-ins for them.
func (c *compCheck) moreBins(s *CompSection) {
	for _, p := range nonEmptyLines(c.secs["unowned"]) {
		if !sysBinDir(p) {
			continue
		}
		c.novel(s, CompFinding{Key: "sysbin:" + p, Title: p, Path: p,
			Detail: "Лежит среди системных программ, но не принадлежит ни одному пакету: её положили вручную или установщиком.",
			Advice: "Свои программы обычно ставят в /usr/local/bin, а вирусы любят прятаться среди системных. Если не знаете, что это, выясните."})
	}
	for _, p := range nonEmptyLines(c.secs["shadowed"]) {
		name := path.Base(p)
		c.hit(s, "warn", CompFinding{Key: "shadow:" + p, Title: p, Path: p,
			Detail: "Называется как системная команда " + name + " и может запускаться вместо неё. Так вирус perfctl подменяет top, lsof и crontab, чтобы его не было видно.",
			Advice: "Если вы ставили свою версию " + name + ", нажмите «Это моё». Иначе посмотрите, что это за файл и когда он появился."})
	}
}

// moreAutostart: the less known places where things start on their own.
func (c *compCheck) moreAutostart(s *CompSection) {
	unowned := setOf(nonEmptyLines(c.secs["unowned"]))
	for _, p := range nonEmptyLines(c.secs["unowned"]) {
		kind := ""
		switch {
		case strings.Contains(p, "/system-generators/"):
			c.hit(s, "warn", CompFinding{Key: "gen:" + p, Title: p, Path: p,
				Detail: "Генератор служб: запускается раньше всего остального при каждой загрузке и сам создаёт службы. Ни одному пакету не принадлежит.",
				Advice: "Вручную такие файлы почти никогда не создают. Посмотрите, что внутри."})
			continue
		case strings.HasPrefix(p, "/etc/init.d/"):
			kind = "Запускается при загрузке сервера (/etc/init.d)"
		case strings.HasPrefix(p, "/etc/update-motd.d/"):
			kind = "Запускается с правами root при каждом входе на сервер (приветствие)"
		case strings.Contains(p, "dispatcher") || strings.HasPrefix(p, "/etc/network/") || strings.HasPrefix(p, "/etc/dhcp/"):
			kind = "Запускается при каждом подключении сети"
		default:
			continue
		}
		c.novel(s, CompFinding{Key: "hookfile:" + p, Title: p, Path: p, Detail: kind + ", ни одному пакету не принадлежит.",
			Advice: "Если файл создали вы или ваш хостинг, нажмите «Это моё»."})
	}
	eachFile(c.secs["hooks"], func(file, body string) {
		for _, ln := range nonEmptyLines(body) {
			f := CompFinding{Key: "hook:" + file + "\x00" + ln, Title: ln, Path: file}
			why := strictlySuspicious(ln)
			switch {
			case strings.Contains(file, "/udev/"):
				m := reUdevRun.FindStringSubmatch(ln)
				if m == nil || strings.HasPrefix(path.Base(file), "70-snap.") {
					continue
				}
				if why == "" {
					why = suspicious(m[1])
				}
				if exe, _, _ := strings.Cut(m[1], " "); why == "" && hiddenPath(exe) {
					why = "запускает программу из скрытой папки"
				}
				f.Detail = "Правило устройств (" + file + ") запускает программу, когда подключается диск, сеть или другое устройство."
			case strings.Contains(file, "/apt.conf.d/"):
				f.Detail = "Выполняется с правами root при каждом обновлении или установке пакетов (" + file + ")."
				if why == "" && !unowned[file] {
					continue
				}
				if why == "" && !strings.Contains(ln, "Invoke") {
					continue
				}
			case strings.HasSuffix(file, "/rc.local"):
				f.Detail = "Выполняется с правами root при каждой загрузке (" + file + ")."
				if why == "" {
					why = suspicious(ln)
				}
			case strings.Contains(file, "ld.so.conf"):
				if !tempPath(ln) && !hiddenPath(ln) {
					continue
				}
				f.Detail = "Отсюда все программы берут системные библиотеки (" + file + ")."
				why = "библиотеки берутся из временной или скрытой папки"
			default:
				if why == "" {
					continue
				}
				f.Detail = "Выполняется само, с правами root (" + file + ")."
			}
			if why != "" {
				f.Detail += " Подозрительно: " + why + "."
				f.Advice = "Если строку добавили не вы, сохраните её для разбора, уберите из файла и выясните, как она туда попала."
				c.hit(s, "danger", f)
				continue
			}
			f.Advice = "Если это ваша настройка, нажмите «Это моё»."
			c.novel(s, f)
		}
	})
	for _, ln := range strings.Split(c.secs["userunits"], "\n") {
		p, exec, _ := strings.Cut(strings.TrimSpace(ln), "\t")
		if p == "" {
			continue
		}
		f := CompFinding{Key: "uunit:" + p + "\x00" + exec, Title: path.Base(p), Path: p, Detail: "Личная служба пользователя, файл " + p + ", запускает: " + exec + "."}
		exe, _, _ := strings.Cut(strings.TrimLeft(exec, "-@+!:"), " ")
		why := suspicious(exec)
		switch {
		case strings.HasPrefix(path.Base(p), "."):
			why = "имя файла начинается с точки, чтобы его не было видно в списке"
		case why == "" && (tempPath(exe) || hiddenPath(exe)):
			why = "запускает программу из временной или скрытой папки"
		case why == "" && reMiner.MatchString(ln):
			why = "похоже на майнер криптовалюты"
		}
		if why != "" {
			f.Detail += " Подозрительно: " + why + "."
			f.Advice = "Такие службы не видны в общем списке, поэтому там любят прятаться вирусы. Если она не ваша, сохраните файл и отключите её."
			c.hit(s, "danger", f)
			continue
		}
		f.Advice = "Если это ваша программа, нажмите «Это моё»."
		c.novel(s, f)
	}
	eachFile(c.secs["shellrc"], func(file, body string) {
		for _, ln := range nonEmptyLines(body) {
			m := reAliasTrap.FindStringSubmatch(ln)
			if m == nil || path.Base(m[2]) == m[1] {
				continue
			}
			c.hit(s, "warn", CompFinding{Key: "alias:" + file + "\x00" + ln, Title: ln, Path: file,
				Detail: "Вместо команды " + m[1] + " запускается другая (" + file + "). Так крадут пароли: вы вводите их не в настоящую программу.",
				Advice: "Если это ваше сокращение, нажмите «Это моё». Иначе уберите строку и смените пароль."})
		}
	})
}

// moreProcs: processes that pretend to be something else or are not shown.
func (c *compCheck) moreProcs(s *CompSection) {
	shown := map[string]bool{}
	for _, f := range s.Findings {
		shown[f.Key] = true
	}
	for _, ln := range strings.Split(c.secs["procs2"], "\n") {
		f := strings.SplitN(ln, "\t", 7)
		if len(f) < 7 {
			continue
		}
		pid, user, comm, reason, lib, args := f[0], f[1], f[2], f[4], f[5], strings.TrimSpace(f[6])
		exe := strings.TrimSuffix(f[3], " (deleted)")
		who := "PID " + pid + ", пользователь " + user
		title := firstNonEmpty(args, exe)
		key := "proc:" + exe
		if reason != "" && !shown[key] {
			fd := CompFinding{Key: key, Title: title}
			switch reason {
			case "kthread":
				fd.Detail = who + ". Притворяется частью ядра Linux, но на самом деле это обычная программа " + exe + "."
				fd.Advice = "Так маскируются только вредоносные программы. Сохраните сведения о процессе, найдите, что его запускает, затем остановите."
			case "daemon":
				fd.Detail = who + ". Называется как системная служба " + comm + ", но запущена из необычного места: " + exe + "."
				fd.Advice = "Настоящая " + comm + " лежит в /usr. Выясните, что это за файл и кто его запустил."
			case "miner":
				fd.Detail = who + ". Похоже на майнер криптовалюты: " + exe + "."
				fd.Advice = "Сервер или один из контейнеров почти наверняка взломан. Сначала найдите, как майнер запускается, иначе он вернётся."
			case "backdoor":
				fd.Detail = who + ". Похоже на gsocket: программу, через которую сервером управляют в обход фаервола."
				fd.Advice = "Если вы её не ставили, это запасной вход взломщика."
			}
			shown[key] = true
			c.hit(s, "danger", fd)
		}
		if lib == "" || reGoodLib.MatchString(lib) {
			continue
		}
		key = "env:" + exe + "\x00" + lib
		if shown[key] {
			continue
		}
		shown[key] = true
		fd := CompFinding{Key: key, Title: title, Detail: who + ". В программу при запуске подмешана чужая библиотека (LD_PRELOAD): " + lib + "."}
		if tempPath(lib) || hiddenPath(lib) {
			fd.Advice = "Библиотека лежит во временной или скрытой папке: почти наверняка она вредоносная."
			c.hit(s, "danger", fd)
			continue
		}
		fd.Advice = "Иногда так делают ради скорости, но так же работают и перехватчики паролей. Если не знаете эту библиотеку, проверьте её."
		c.novel(s, fd)
	}
	for _, ln := range nonEmptyLines(c.secs["hidproc"]) {
		pid, comm, _ := strings.Cut(ln, "\t")
		c.hit(s, "danger", CompFinding{Key: "hidproc:" + firstNonEmpty(comm, pid), Title: firstNonEmpty(comm, "без имени") + " (PID " + pid + ")",
			Detail: "Ядро знает об этом процессе, но в общем списке процессов его нет: его кто-то прячет.",
			Advice: "Так работают руткиты. Командам на этом сервере больше нельзя верить: сохраните данные и перенесите всё на чистый сервер."})
	}
	for _, p := range nonEmptyLines(c.secs["procmounts"]) {
		c.hit(s, "danger", CompFinding{Key: "procmount", Title: p,
			Detail: "Поверх сведений о процессе подключена другая папка, поэтому ps и top его не показывают.",
			Advice: "Это известный способ спрятать процесс. Уберите подключение (umount " + p + ") и посмотрите, что за процесс скрывался."})
	}
}

func (c *compCheck) network() CompSection {
	s := CompSection{ID: "network", Title: "Соединения и сеть",
		What: "Смотрит, с кем сервер общается прямо сейчас, в том числе внутри контейнеров: командная строка, подключённая к интернету, майнинговые пулы, прослушивание чужого трафика, новые открытые порты, подмена адресов в /etc/hosts.",
		Why:  "Взломщику нужна связь с сервером: чтобы отдавать команды, забирать данные или отправлять намайненное. Спрятать файл легко, а соединение почти всегда видно.",
		Do:   "Запишите адрес и программу: они помогут понять, откуда пришла атака. Потом остановите процесс и закройте лишний порт в «Порты наружу».",
	}
	peers := map[string]bool{}
	total := 0
	for _, ln := range nonEmptyLines(c.secs["conns"]) {
		f := strings.Fields(ln)
		if len(f) < 4 {
			continue
		}
		total++
		host, port := splitHostPort(f[3])
		_, lport := splitHostPort(f[2])
		ip := net.ParseIP(host)
		if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			continue
		}
		proc, pid := "", ""
		for _, m := range reSSProc.FindAllStringSubmatch(ln, -1) {
			if proc == "" || reShellName.MatchString(m[1]) {
				proc, pid = m[1], m[2]
			}
		}
		peer := host + ":" + port
		switch {
		case reShellName.MatchString(proc):
			if peers[proc+host] {
				continue
			}
			peers[proc+host] = true
			c.hit(&s, "danger", CompFinding{Key: "revshell:" + proc + ":" + host, Title: proc + " → " + peer,
				Detail: "Командная строка сервера (PID " + pid + ") напрямую соединена с адресом " + peer + ". Обычно так выглядит удалённое управление взломанным сервером.",
				Advice: "Скорее всего, взломщик на сервере прямо сейчас. Запишите адрес, остановите процесс и смените пароли и ключи с другого компьютера."})
		case proc == "nc" || proc == "ncat" || proc == "netcat" || proc == "gs-netcat":
			c.hit(&s, "warn", CompFinding{Key: "nc:" + host, Title: proc + " → " + peer,
				Detail: "Программа для прямых соединений " + proc + " (PID " + pid + ") связана с адресом " + peer + ".",
				Advice: "Если вы сейчас ничего не передаёте через " + proc + ", разберитесь, кто её запустил."})
		case minerPorts[port] && len(lport) >= 5:
			if peers["m"+peer] {
				continue
			}
			peers["m"+peer] = true
			c.hit(&s, "warn", CompFinding{Key: "pool:" + peer, Title: firstNonEmpty(proc, "неизвестная программа") + " → " + peer,
				Detail: "Соединение с портом " + port + ": им обычно пользуются пулы для добычи криптовалюты.",
				Advice: "Посмотрите, что это за программа и сколько процессора она занимает. Если адрес вам знаком, нажмите «Это моё»."})
		}
	}
	for _, ln := range nonEmptyLines(c.secs["rawsock"]) {
		for _, m := range reSSProc.FindAllStringSubmatch(ln, -1) {
			if reSniffOK.MatchString(m[1]) || peers["raw"+m[1]] {
				continue
			}
			peers["raw"+m[1]] = true
			c.hit(&s, "warn", CompFinding{Key: "raw:" + m[1], Title: m[1] + " (PID " + m[2] + ")",
				Detail: "Программа видит весь сетевой трафик сервера в обход фаервола. Так ждёт команд скрытый вход BPFDoor.",
				Advice: "Это нормально для программ, которые следят за сетью. Если вы такую не ставили, проверьте её."})
		}
	}
	seen := map[string]bool{}
	for _, l := range parseListen(c.secs["listen"]) {
		if l.port == "2375" && !seen["2375"] {
			seen["2375"] = true
			c.hit(&s, "danger", CompFinding{Key: "dockerapi", Title: "Порт 2375: управление Docker без пароля",
				Detail: "Программа " + l.proc + " принимает соединения не только с самого сервера. Через этот порт любой может запустить контейнер и получить права root.",
				Advice: "Это одна из самых частых причин заражения майнерами. Закройте порт сейчас и проверьте раздел «Контейнеры»."})
			continue
		}
		if c.fresh || seen[l.key()] {
			continue
		}
		seen[l.key()] = true
		c.hit(&s, "warn", CompFinding{Key: l.key(), Title: l.proc + ", порт " + l.port,
			Detail: "Программа начала принимать соединения не только с самого сервера. При прошлых проверках этого не было.",
			Advice: "Если вы недавно ставили эту программу, нажмите «Это моё». Открыт ли порт наружу, видно в «Порты наружу»."})
	}
	for _, ln := range nonEmptyLines(c.secs["nat"]) {
		c.hit(&s, "warn", CompFinding{Key: "nat:" + ln, Title: ln,
			Detail: "Фаервол незаметно перенаправляет соединения с одного определённого адреса на другой порт. Так открывают потайной вход, который остальным не виден.",
			Advice: "Если вы не настраивали такое правило, проверьте, чей это адрес."})
	}
	for _, ln := range nonEmptyLines(c.secs["hosts"]) {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		for _, h := range f[1:] {
			if strings.HasPrefix(h, "#") {
				break
			}
			if reUpdates.MatchString(h) {
				c.hit(&s, "warn", CompFinding{Key: "hosts:" + h, Title: h + " → " + f[0], Path: "/etc/hosts",
					Detail: "В /etc/hosts вручную задан адрес для " + h + ". Вирусы так отключают обновления и антивирусы или подсовывают свои файлы.",
					Advice: "Если вы не добавляли эту строку, удалите её."})
			}
		}
	}
	s.Summary = "Соединений сейчас: " + strconv.Itoa(total)
	return s
}

func (c *compCheck) access() CompSection {
	s := CompSection{ID: "access", Title: "Подмена входа",
		What: "Проверяет, не ослаблен ли сам вход на сервер: лишний root, пустые пароли, пароль у служебных пользователей, sudo без пароля, посторонние программы в проверке пароля (PAM) и в настройках SSH.",
		Why:  "Вместо нового ключа взломщик может поправить саму проверку: тогда подойдёт любой пароль, или каждый введённый пароль отправится ему. В списке ключей такого входа не видно.",
		Do:   "Верните настройку, как была, и смените пароли с другого компьютера: пока вход был подменён, их могли записать.",
	}
	for _, u := range c.uid0 {
		key := "uid0:" + u
		c.add(&s, CompFinding{Key: key, Level: "danger", Title: "Пользователь " + u + " с правами root", Path: "/etc/passwd", New: c.isNew(key),
			Detail: "У пользователя " + u + " UID 0, он такой же всемогущий, как root.",
			Advice: "Если вы его не создавали, это запасной вход взломщика: удалите пользователя и смените пароли."})
	}
	shells := map[string]string{}
	for _, ln := range nonEmptyLines(c.secs["passwd"]) {
		if f := strings.Split(ln, ":"); len(f) >= 7 {
			shells[f[0]] = f[6]
		}
	}
	for _, ln := range nonEmptyLines(c.secs["shadowst"]) {
		u, st, _ := strings.Cut(ln, ":")
		uid, ok := c.passwd[u]
		login := !strings.HasSuffix(shells[u], "nologin") && !strings.HasSuffix(shells[u], "/false") && !strings.HasSuffix(shells[u], "/sync")
		switch {
		case !ok || !login:
		case st == "empty":
			c.hit(&s, "danger", CompFinding{Key: "nopass:" + u, Title: "Пользователь " + u + " без пароля", Path: "/etc/shadow",
				Detail: "Пароль пустой: под этим пользователем можно войти, ничего не вводя.",
				Advice: "Задайте пароль (passwd " + u + ") или заблокируйте вход по паролю (passwd -l " + u + ")."})
		case st == "set" && uid > 0 && uid < 1000:
			c.hit(&s, "warn", CompFinding{Key: "svcpass:" + u, Title: "Служебному пользователю " + u + " задан пароль", Path: "/etc/passwd",
				Detail: "Под служебными пользователями обычно не входят, и пароля у них нет. Взломщики задают его, чтобы вернуться.",
				Advice: "Если вы не задавали этот пароль, заблокируйте его: passwd -l " + u + "."})
		}
	}
	for _, ln := range nonEmptyLines(c.secs["sudorules"]) {
		file, rule, ok := strings.Cut(ln, ":")
		rule = strings.TrimSpace(rule)
		if !ok || rule == "" {
			continue
		}
		who := strings.Fields(rule)[0]
		f := CompFinding{Key: "sudo:" + rule, Title: rule, Path: file}
		uid, isUser := c.passwd[who]
		if isUser && uid > 0 && uid < 1000 && strings.Contains(rule, "ALL") && regexp.MustCompile(`NOPASSWD:\s*(\S+:\s*)*ALL`).MatchString(rule) {
			f.Detail = "Служебный пользователь " + who + " может выполнять что угодно с правами root без пароля (" + file + "). Тогда взлом сайта сразу даёт весь сервер."
			f.Advice = "Если вы не добавляли это правило, удалите его: скорее всего, его оставил взломщик."
			c.hit(&s, "danger", f)
			continue
		}
		f.Detail = "Правило sudo без пароля (" + file + ")."
		f.Advice = "Если вы добавили его сами (или это сделал хостинг), нажмите «Это моё»."
		c.novel(&s, f)
	}
	for _, ln := range nonEmptyLines(c.secs["pam"]) {
		file, rule, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		rule = strings.Join(strings.Fields(rule), " ")
		f := CompFinding{Key: "pam:" + file + "\x00" + rule, Title: rule, Path: file}
		switch {
		case rePamFree.MatchString(rule):
			f.Detail = "Проверка пароля в " + file + " отключена: подойдёт любой пароль."
			f.Advice = "Уберите строку прямо сейчас и смените пароли."
			c.hit(&s, "danger", f)
		case strings.Contains(rule, "pam_permit"):
		case strings.Contains(rule, "expose_authtok"):
			f.Detail = "При каждом входе введённый пароль передаётся посторонней программе (" + file + ")."
			f.Advice = "Так крадут пароли. Если вы этого не настраивали, уберите строку и смените все пароли, которыми входили на сервер."
			c.hit(&s, "danger", f)
		default:
			f.Detail = "При каждом входе запускается дополнительная программа (" + file + ")."
			f.Advice = "Так настраивают уведомления о входе, но так же ставят и запасной вход. Если это не ваше, посмотрите, что делает программа."
			c.hit(&s, "warn", f)
		}
	}
	for _, p := range nonEmptyLines(c.secs["unowned"]) {
		if strings.Contains(p, "/security/pam_") {
			c.hit(&s, "warn", CompFinding{Key: "pammod:" + p, Title: p, Path: p,
				Detail: "Часть системы, которая проверяет пароли, но ни одному пакету не принадлежит.",
				Advice: "Подложенный модуль может пускать с секретным паролем. Если вы не собирали его сами, проверьте, откуда он."})
		}
	}
	unowned := setOf(nonEmptyLines(c.secs["unowned"]))
	for _, ln := range nonEmptyLines(c.secs["sshdconf"]) {
		k, val, _ := strings.Cut(ln, " ")
		val = strings.TrimSpace(val)
		f := CompFinding{Key: "sshd:" + ln, Title: ln, Path: "/etc/ssh/sshd_config"}
		switch k {
		case "permitemptypasswords":
			if val == "yes" {
				f.Detail = "SSH пускает пользователей с пустым паролем."
				f.Advice = "Поставьте PermitEmptyPasswords no."
				c.hit(&s, "danger", f)
			}
		case "authorizedkeyscommand":
			prog, _, _ := strings.Cut(val, " ")
			if val == "none" || val == "" {
				continue
			}
			f.Detail = "Кого пускать по ключу, решает отдельная программа " + prog + ". В списках ключей её ключей не видно."
			if unowned[prog] {
				f.Advice = "Программа не из пакета. Если вы её не ставили, это может быть запасной вход."
				c.hit(&s, "warn", f)
				continue
			}
			f.Advice = "Так делают некоторые хостинги. Если настройка появилась без вас, проверьте её."
			c.novel(&s, f)
		case "trustedusercakeys":
			if val != "none" && val != "" {
				f.Detail = "SSH пускает всех, чей ключ подписан центром из файла " + val + ". В списках ключей их не видно."
				f.Advice = "Если вы не настраивали вход по сертификатам, уберите эту настройку."
				c.novel(&s, f)
			}
		case "authorizedkeysfile":
			for _, p := range strings.Fields(val) {
				if p == "none" || strings.HasPrefix(p, ".ssh/authorized_keys") || strings.HasPrefix(p, "%h/.ssh/authorized_keys") {
					continue
				}
				f.Detail = "SSH ищет ключи для входа ещё и в необычном месте: " + p + "."
				f.Advice = "Если вы этого не настраивали, посмотрите, чьи там ключи."
				c.novel(&s, f)
				break
			}
		}
	}
	return s
}

func (c *compCheck) rootkit() CompSection {
	s := CompSection{ID: "rootkit", Title: "Руткиты и ядро",
		What: "Ищет программы, которые прячут взлом: подмену системных библиотек (ld.so.preload), чужие и скрытые модули ядра, а также файлы известных вирусов (perfctl, Kinsing, PUMAKIT, BPFDoor, XorDDoS, gsocket и других).",
		Why:  "Руткит встраивается в саму систему, и обычные команды начинают врать: не показывают его файлы, процессы и соединения. Поэтому Bastion Terminal сверяет разные источники между собой.",
		Do:   "Если нашёлся руткит, сервер уже не вылечить надёжно. Сохраните данные, поставьте систему заново и смените все пароли и ключи.",
	}
	if pre := nonEmptyLines(c.secs["preload"]); len(pre) > 0 {
		key := "preload:" + strings.Join(pre, "|")
		c.add(&s, CompFinding{Key: key, Level: "danger", Title: "/etc/ld.so.preload не пуст", Path: "/etc/ld.so.preload", New: c.isNew(key),
			Detail: "В каждую программу подмешивается: " + strings.Join(pre, ", ") + ".",
			Advice: "Обычно этот файл пуст. Если вы ничего туда не добавляли, это почти наверняка руткит: программа, которая прячет взлом."})
	}
	for _, p := range nonEmptyLines(c.secs["ioc"]) {
		c.hit(&s, "danger", CompFinding{Key: "ioc:" + p, Title: p, Path: p,
			Detail: "Файл с таким именем и в таком месте оставляет известная вредоносная программа.",
			Advice: "Не удаляйте его сразу: сначала проверьте расписание, службы и ключи, иначе он вернётся."})
	}
	taint, mods, explained := 0, 0, false
	for _, ln := range strings.Split(c.secs["kmods"], "\n") {
		if t, ok := strings.CutPrefix(ln, "@@taint "); ok {
			taint, _ = strconv.Atoi(strings.TrimSpace(t))
			continue
		}
		f := strings.Split(ln, "\t")
		if len(f) < 3 {
			continue
		}
		mods++
		name, flags := f[0], strings.TrimSpace(f[2])
		foreign := strings.ContainsAny(flags, "OE")
		explained = explained || foreign
		fd := CompFinding{Key: "kmod:" + name, Title: "Модуль ядра " + name}
		switch {
		case reEvilMod.MatchString(name):
			fd.Detail = "Так называется известный руткит."
			fd.Advice = "Сохраните данные и переносите всё на чистый сервер."
			c.hit(&s, "danger", fd)
		case f[1] == "hidden":
			fd.Key = "kmodhid:" + name
			fd.Detail = "Модуль загружен, но в списке модулей ядра его нет: он себя прячет."
			fd.Advice = "Обычные модули так не делают. Почти наверняка это руткит."
			c.hit(&s, "danger", fd)
		case foreign:
			fd.Detail = "Модуль собран не вместе с ядром этой системы. Так устанавливаются драйверы (например, NVIDIA или VirtualBox), но и руткиты тоже."
			fd.Advice = "Если вы недавно ставили драйвер, нажмите «Это моё»."
			c.novel(&s, fd)
		}
	}
	if taint&(1<<12|1<<13) != 0 && !explained {
		c.hit(&s, "warn", CompFinding{Key: "taint", Title: "В ядро загружали посторонний модуль",
			Detail: "Ядро помнит, что после включения сервера в него загружали модуль со стороны, но сейчас такого модуля в списке нет: его выгрузили или он прячется.",
			Advice: "Если вы удаляли драйвер, всё в порядке: отметка исчезнет после перезагрузки. Если она вернётся, ищите, что загружает модуль."})
	}
	if sy := nonEmptyLines(c.secs["ksyms"]); len(sy) > 0 {
		c.hit(&s, "danger", CompFinding{Key: "ksyms:" + strings.Join(sy, ","), Title: strings.Join(sy, ", "),
			Detail: "В памяти ядра есть функции с именами из известных руткитов.",
			Advice: "Командам на этом сервере больше нельзя верить. Сохраните данные и переносите всё на чистый сервер."})
	}
	if mods > 0 {
		s.Summary = "Проверено модулей ядра: " + strconv.Itoa(mods)
	} else if c.secs["kmods"] == "" {
		s.Note = "Модули ядра отсюда не видны: так бывает на виртуальных серверах, где ядро общее с хостингом."
	}
	return s
}

func (c *compCheck) files() CompSection {
	s := CompSection{ID: "files", Title: "Спрятанные файлы и веб-шеллы",
		What: "Ищет программы во временных папках, файлы с именами-невидимками («...», точка с пробелом), скрытые программы среди системных, файлы, защищённые от удаления, и веб-шеллы: страницы PHP, через которые управляют сервером.",
		Why:  "Временные папки доступны для записи всем, поэтому туда попадает первая вредоносная программа. А веб-шелл лежит среди файлов сайта и открывается обычным браузером.",
		Do:   "Посмотрите дату файла и владельца: они подскажут, когда и через что вошли. Веб-шелл значит, что дыра в самом сайте: обновите его и все плагины.",
	}
	for _, ln := range strings.Split(c.secs["tmpexec"], "\n") {
		kind, p, ok := strings.Cut(ln, "\t")
		if !ok {
			continue
		}
		f := CompFinding{Key: "tmpexec:" + p, Title: p, Path: p, Detail: "Готовая к запуску программа лежит во временной папке."}
		sly := strings.HasPrefix(p, "/dev/shm/") || hiddenPath(p)
		switch {
		case kind == "elf" && sly:
			f.Detail += " К тому же она спрятана."
			f.Advice = "Почти наверняка она вредоносная. Не запускайте её; посмотрите, кто владелец и когда она появилась."
			c.hit(&s, "danger", f)
		case kind == "elf" || sly:
			f.Advice = "Иногда её оставляют установщики. Если не знаете, откуда она, проверьте владельца и дату."
			c.hit(&s, "warn", f)
		}
	}
	for _, ln := range strings.Split(c.secs["devfiles"], "\n") {
		x, p, ok := strings.Cut(ln, "\t")
		if !ok {
			continue
		}
		f := CompFinding{Key: "dev:" + p, Title: p, Path: p, Detail: "Обычный файл в папке /dev. Там живут только устройства, поэтому туда редко заглядывают, и вирусы этим пользуются.",
			Advice: "Посмотрите, что внутри. Иногда это просто опечатка в чьей-то команде (например, /dev/nul)."}
		c.hit(&s, map[bool]string{true: "danger", false: "warn"}[x == "x"], f)
	}
	for _, ln := range strings.Split(c.secs["oddnames"], "\n") {
		p, ok := strings.CutSuffix(ln, "|")
		if !ok {
			continue
		}
		lvl := "danger"
		if inHome(p) || strings.HasPrefix(p, "/srv/") || strings.HasPrefix(p, "/var/www/") || strings.HasPrefix(p, "/opt/") {
			lvl = "warn"
		}
		c.hit(&s, lvl, CompFinding{Key: "odd:" + p, Title: "«" + p + "»", Path: p,
			Detail: "Имя подобрано так, чтобы его не заметили в списке файлов: одни точки или пробелы.",
			Advice: "Случайно таких имён почти не бывает. Посмотрите, что внутри."})
	}
	for _, p := range nonEmptyLines(c.secs["hidbin"]) {
		if p == "@@nopkg" {
			continue
		}
		c.hit(&s, "warn", CompFinding{Key: "hidbin:" + p, Title: p, Path: p,
			Detail: "Скрытый файл или папка (имя начинается с точки) среди системных. Ни одному пакету не принадлежит.",
			Advice: "В системных папках скрытых программ обычно нет. Посмотрите, что это."})
	}
	locked := []string{}
	for _, ln := range nonEmptyLines(c.secs["attrs"]) {
		if _, p, ok := strings.Cut(ln, " "); ok {
			locked = append(locked, strings.TrimSpace(p))
		}
	}
	sort.Strings(locked)
	for _, p := range locked {
		c.hit(&s, "warn", CompFinding{Key: "attr:" + p, Title: p, Path: p,
			Detail: "Файл защищён от изменения и удаления (chattr +i или +a): его не может поменять даже root.",
			Advice: "Так вирусы не дают себя удалить. Если защиту ставили не вы, снимите её (chattr -ia) и проверьте содержимое."})
	}
	shown := map[string]bool{}
	for _, ln := range strings.Split(c.secs["webshell"], "\n") {
		kind, p, ok := strings.Cut(ln, "\t")
		if !ok || shown[p] {
			continue
		}
		shown[p] = true
		f := CompFinding{Key: "web:" + p, Title: p, Path: p}
		switch kind {
		case "shell":
			f.Detail = "Страница сайта выполняет команды, которые ей присылают из браузера. Так устроен веб-шелл."
			f.Advice = "Сохраните копию файла, уберите его с сайта, обновите сайт и плагины и смените пароли от него."
			c.hit(&s, "danger", f)
		case "packed":
			f.Detail = "Страница прячет свой код (зашифрован и запускается на лету). Так скрывают вредоносные вставки, хотя иногда так защищают платные плагины."
			f.Advice = "Сравните файл с оригиналом из плагина или темы. Если его там нет, удалите."
			c.hit(&s, "warn", f)
		case "upload":
			f.Detail = "Программа PHP лежит в папке для загрузок, где должны быть только картинки и документы."
			f.Advice = "Так попадают на сервер веб-шеллы. Если файл создан не вашим плагином, удалите его и запретите запуск PHP в этой папке."
			c.hit(&s, "warn", f)
		}
	}
	return s
}

// containers returns nil when there is no Docker to look at.
func (c *compCheck) containers() *CompSection {
	if !strings.Contains(c.secs["containers"], "@@ok") {
		return nil
	}
	s := &CompSection{ID: "containers", Title: "Контейнеры",
		What: "Смотрит все контейнеры Docker, включая остановленные: майнеры, запуск скачанных из интернета команд, доступ ко всему диску сервера, полные права и управление самим Docker.",
		Why:  "Контейнер с полными правами или с диском сервера внутри по сути и есть root. Взломщики, найдя открытый Docker, первым делом запускают именно такой контейнер.",
		Do:   "Незнакомый контейнер остановите, но не удаляйте сразу: в нём остались следы. Проверьте, не открыт ли наружу порт Docker (2375).",
	}
	n := 0
	shown := map[string]bool{}
	for _, ln := range strings.Split(c.secs["containers"], "\n") {
		f := strings.SplitN(ln, "\t", 6)
		if len(f) < 6 {
			continue
		}
		n++
		name, image, cmd := strings.TrimPrefix(f[0], "/"), f[1], f[5]
		repo := imageRepo(image)
		title := name + " (" + image + ")"
		once := func(kind string) (string, bool) {
			k := "ctr:" + kind + ":" + repo
			if shown[k] {
				return k, false
			}
			shown[k] = true
			return k, true
		}
		why := strictlySuspicious(cmd)
		if reMiner.MatchString(name + " " + image + " " + cmd) {
			if k, ok := once("miner"); ok {
				c.hit(s, "danger", CompFinding{Key: k, Title: title, Detail: "Похоже на майнер криптовалюты.",
					Advice: "Если вы его не запускали, остановите контейнер и выясните, как он появился: через открытый Docker или через взломанное приложение."})
			}
		} else if why != "" {
			if k, ok := once("cmd"); ok {
				c.hit(s, "warn", CompFinding{Key: k, Title: title, Detail: "Команда запуска подозрительна: " + why + ".",
					Advice: "Некоторые образы так устанавливают свои части. Если контейнер вам незнаком, остановите его."})
			}
		}
		rootRW, sock := false, false
		for _, m := range strings.Split(f[4], ",") {
			src, rw, _ := cutLast(m, ":")
			if src == "/" || src == "/etc" || src == "/root" {
				rootRW = rootRW || rw == "true"
			}
			sock = sock || strings.HasSuffix(src, "/docker.sock")
		}
		if rootRW {
			if k, ok := once("root"); ok {
				c.hit(s, "warn", CompFinding{Key: k, Title: title, Detail: "Контейнер может менять системные файлы сервера: внутри подключён весь диск, /etc или /root.",
					Advice: "Так бывает у программ для слежения за сервером. Если контейнер не ваш, через него получают права root."})
			}
		}
		powers := []string{}
		if f[2] == "true" {
			powers = append(powers, "полные права (privileged)")
		}
		if f[3] == "host" {
			powers = append(powers, "доступ ко всем процессам сервера")
		}
		if sock {
			powers = append(powers, "управление самим Docker")
		}
		if len(powers) > 0 {
			if k, ok := once("power:" + strings.Join(powers, "+")); ok {
				c.novel(s, CompFinding{Key: k, Title: title, Detail: "Контейнер получил " + strings.Join(powers, ", ") + ". Для Coolify, Portainer, Traefik и подобных это нормально.",
					Advice: "Если вы не ставили эту программу, остановите контейнер и разберитесь, откуда он."})
			}
		}
	}
	s.Summary = "Контейнеров: " + strconv.Itoa(n)
	return s
}

// imageRepo drops the tag and digest: a new version is the same program.
func imageRepo(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		image = image[:i]
	}
	return image
}

func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

func (c *compCheck) logs() CompSection {
	s := CompSection{ID: "logs", Title: "Стёртые следы",
		What: "Проверяет, ведутся ли системные журналы и история команд, не отправлены ли они «в никуда» (/dev/null), и ищет в истории команды, которые вводят взломщики.",
		Why:  "Первое, что делает взломщик после входа, — отключает запись истории и чистит журналы, чтобы никто не узнал, что он делал.",
		Do:   "Если журналы отключили не вы, включите их снова и посмотрите «Кто заходил»: там могло что-то остаться.",
	}
	for _, ln := range nonEmptyLines(c.secs["logstate"]) {
		kind, p, _ := strings.Cut(ln, "\t")
		switch kind {
		case "null":
			f := CompFinding{Key: "lognull:" + p, Title: p, Path: p, Advice: "Если это сделали не вы, удалите ссылку: файл появится снова."}
			if strings.HasSuffix(p, "_history") {
				f.Detail = "История команд отправляется в никуда: что вводили на сервере, узнать нельзя."
				c.hit(&s, "warn", f)
			} else {
				f.Detail = "Системный журнал отправляется в никуда: кто и когда входил, не записывается."
				c.hit(&s, "danger", f)
			}
		case "nojournal":
			c.hit(&s, "danger", CompFinding{Key: "nojournal", Title: "Системный журнал остановлен", Detail: "Служба systemd-journald не работает, поэтому сервер ничего не записывает о своей работе.", Advice: "Сама она не останавливается. Запустите её: systemctl start systemd-journald."})
		case "storagenone":
			c.hit(&s, "warn", CompFinding{Key: "storagenone", Title: "Журнал настроен ничего не хранить", Path: "/etc/systemd/journald.conf", Detail: "В настройках стоит Storage=none: записи сразу выбрасываются.", Advice: "Если вы этого не меняли, верните Storage=auto."})
		case "noauth":
			c.hit(&s, "warn", CompFinding{Key: "noauth", Title: "/var/log/auth.log пропал", Path: "/var/log/auth.log", Detail: "Журнал входов должен вестись, но файла нет: похоже, его удалили.", Advice: "Посмотрите «Кто заходил»: часть записей могла остаться в системном журнале."})
		}
	}
	eachFile(c.secs["shellrc"], func(file, body string) {
		for _, ln := range nonEmptyLines(body) {
			if strings.Contains(ln, "unset HISTFILE") || strings.Contains(ln, "HISTFILE=/dev/null") || regexp.MustCompile(`HISTSIZE=0\b`).MatchString(ln) {
				c.hit(&s, "warn", CompFinding{Key: "nohist:" + file + "\x00" + ln, Title: ln, Path: file, Detail: "История команд отключается при каждом входе (" + file + ").", Advice: "Если вы не отключали её сами, уберите строку."})
			}
		}
	})
	eachFile(c.secs["history"], func(file, body string) {
		for _, ln := range nonEmptyLines(body) {
			f := CompFinding{Key: "hist:" + file + "\x00" + ln, Title: ln, Path: file, Detail: "Эту команду вводили на сервере, она записана в " + file + ". Так скачивают вредоносные программы, открывают удалённый доступ или стирают историю.",
				Advice: "Если вводили не вы, на сервере был кто-то ещё: посмотрите «Кто заходил». Если вы, нажмите «Это моё»."}
			c.hit(&s, "warn", f)
		}
	})
	return s
}
