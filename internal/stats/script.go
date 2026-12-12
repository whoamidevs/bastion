// Package stats collects server metrics over SSH with a single batched,
// read-only shell probe per poll (NFR-3) and parses the output into a typed
// Snapshot. No agent is installed on the server; the probe is plain POSIX sh
// and degrades gracefully when a tool is missing.
package stats

// Script is the metrics probe. It is fed to `sh -s` on stdin, so the whole
// body is wrapped in a function that runs with stdin redirected from
// /dev/null: otherwise a stray `cat` could swallow the rest of the script.
//
// Output format: sections delimited by `@@@ <name>` lines, terminated by
// `@@@ end`. Each section body is the raw output of read-only commands. Every
// command is guarded so a failure prints nothing and the script continues.
// Sections whose tool is absent (docker, f2b) are omitted entirely.
const Script = `#!/bin/sh
# bastion stats probe: read-only, one shot, POSIX sh.
export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin"
sec() { printf '@@@ %s\n' "$1"; }
has() { command -v "$1" >/dev/null 2>&1; }

main() {
SUDO=""
if [ "$(id -u 2>/dev/null)" != "0" ] && has sudo && sudo -n true 2>/dev/null; then SUDO="sudo -n"; fi

sec hostname
hostname 2>/dev/null || cat /proc/sys/kernel/hostname 2>/dev/null || true

sec uptime
cat /proc/uptime 2>/dev/null || true

sec loadavg
cat /proc/loadavg 2>/dev/null || true

sec ncpu
nproc 2>/dev/null || grep -c '^processor' /proc/cpuinfo 2>/dev/null || true

sec stat
grep '^cpu' /proc/stat 2>/dev/null || true

sec meminfo
cat /proc/meminfo 2>/dev/null || true

sec df
df -P -k 2>/dev/null || true

sec df_inodes
df -P -i 2>/dev/null || true

sec netdev
cat /proc/net/dev 2>/dev/null || true

sec conns
if [ -r /proc/net/tcp ]; then
  cat /proc/net/tcp /proc/net/tcp6 2>/dev/null | awk '$4=="01"' 2>/dev/null | wc -l 2>/dev/null | tr -d ' ' || true
else
  ss -s 2>/dev/null || true
fi

sec listen
$SUDO ss -Hltnup 2>/dev/null || $SUDO netstat -ltnup 2>/dev/null || true

sec ps_cpu
ps -eo pid,user,%cpu,%mem,comm --sort=-%cpu 2>/dev/null | head -6 || true

sec ps_mem
ps -eo pid,user,%cpu,%mem,comm --sort=-%mem 2>/dev/null | head -6 || true

sec failed
if has systemctl; then systemctl --failed --no-legend --plain 2>/dev/null || true; fi

if has docker; then
  sec docker
  docker ps --format '{{.Names}}	{{.Image}}	{{.Status}}' 2>/dev/null \
    || { [ -n "$SUDO" ] && $SUDO docker ps --format '{{.Names}}	{{.Image}}	{{.Status}}' 2>/dev/null; } || true
fi

sec last
last -n 10 -w -F 2>/dev/null | head -10 || true

sec who
who 2>/dev/null || true

if has fail2ban-client; then
  sec f2b
  fail2ban-client status sshd 2>/dev/null \
    || { [ -n "$SUDO" ] && $SUDO fail2ban-client status sshd 2>/dev/null; } || true
fi

sec updates
if has apt-get; then
  # Count what an upgrade would really install: "apt list --upgradable" also
  # lists phased and held packages that no upgrade touches, so the number
  # would never reach zero.
  L=$(apt-get -s -o Debug::NoLocking=1 --with-new-pkgs upgrade 2>/dev/null | grep '^Inst ' 2>/dev/null)
  T=$(printf '%s\n' "$L" | grep -c . 2>/dev/null)
  S=$(printf '%s\n' "$L" | grep -ci security 2>/dev/null)
  echo "${T:-0} ${S:-0}"
elif has dnf; then
  T=$(dnf -q check-update 2>/dev/null | grep -c '^[^ ]*\.[^ ]* ' 2>/dev/null)
  S=$(dnf -q check-update --security 2>/dev/null | grep -c '^[^ ]*\.[^ ]* ' 2>/dev/null)
  echo "${T:-0} ${S:-0}"
elif has yum; then
  T=$(yum -q check-update 2>/dev/null | grep -c '^[^ ]*\.[^ ]* ' 2>/dev/null)
  echo "${T:-0} 0"
elif has apk; then
  T=$(apk version -l '<' 2>/dev/null | grep -vc '^Installed' 2>/dev/null)
  echo "${T:-0} 0"
fi

sec reboot
if [ -f /var/run/reboot-required ]; then echo 1; else echo 0; fi

sec temp
for f in /sys/class/thermal/thermal_zone*/temp; do
  if [ -r "$f" ]; then cat "$f" 2>/dev/null; break; fi
done

sec kernel
uname -r 2>/dev/null || true

sec tz
date '+%Z %z' 2>/dev/null || true

sec time
date -u '+%s' 2>/dev/null || true

sec ssh_failed
if has journalctl; then
  $SUDO journalctl -u ssh -u sshd --since=-24h -q --no-pager 2>/dev/null | grep -c 'Failed password' 2>/dev/null || echo 0
elif [ -e /var/log/auth.log ]; then
  $SUDO grep -c 'Failed password' /var/log/auth.log 2>/dev/null || echo 0
elif [ -e /var/log/secure ]; then
  $SUDO grep -c 'Failed password' /var/log/secure 2>/dev/null || echo 0
else
  echo 0
fi

sec end
}
main </dev/null
`
