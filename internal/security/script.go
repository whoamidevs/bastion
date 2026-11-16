package security

// Script is the single read-only POSIX sh collector executed on the server
// (`sh -s` with the script on stdin). It prints every fact the checks need in
// sections delimited by `@@@ <name>` lines and terminates with `@@@ end`.
//
// Conventions:
//   - sections that need root print `__NOSUDO__` when neither root nor
//     non-interactive sudo is available; the matching checks become "unknown";
//   - sections for a tool that is not installed print `__MISSING__`;
//   - the script never modifies anything and never prompts (sudo -n only);
//   - it is written for dash/busybox sh, GNU and busybox coreutils; missing
//     tools degrade into empty sections, never into a non-zero exit.
const Script = `#!/bin/sh
# Bastion security audit collector. Read-only; never prompts.
LC_ALL=C; export LC_ALL
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH; export PATH

sec() { printf '\n@@@ %s\n' "$1"; }
have() { command -v "$1" >/dev/null 2>&1; }

ROOT=0; SUDO=""
if [ "$(id -u 2>/dev/null)" = "0" ]; then
  ROOT=1
elif have sudo && sudo -n true >/dev/null 2>&1; then
  ROOT=1; SUDO="sudo -n"
fi
# asroot CMD... runs CMD as root (stderr dropped) or prints the __NOSUDO__ marker.
asroot() { if [ "$ROOT" = 1 ]; then $SUDO "$@" 2>/dev/null; else echo __NOSUDO__; fi; }
svc_active() { # svc_active NAME -> prints active|inactive|unknown
  if have systemctl; then
    s=$(systemctl is-active "$1" 2>/dev/null); [ -n "$s" ] && echo "$s" || echo inactive
  elif have rc-service; then
    if rc-service "$1" status >/dev/null 2>&1; then echo active; else echo inactive; fi
  else echo unknown; fi
}
svc_enabled() { # svc_enabled UNIT -> prints enabled|disabled|unknown
  if have systemctl; then
    s=$(systemctl is-enabled "$1" 2>/dev/null); [ -n "$s" ] && echo "$s" || echo disabled
  else echo unknown; fi
}

sec meta
echo "root=$ROOT"
echo "user=$(id -un 2>/dev/null)"
echo "ssh_connection=$SSH_CONNECTION"
echo "hostname=$(hostname 2>/dev/null)"
echo "kernel=$(uname -r 2>/dev/null)"

sec os-release
cat /etc/os-release 2>/dev/null

sec sshd-T
if have sshd; then
  if [ "$ROOT" = 1 ]; then $SUDO sshd -T 2>/dev/null || echo __FAILED__; else echo __NOSUDO__; fi
else echo __MISSING__; fi

sec sshd-config
# Debian/Ubuntu include sshd_config.d/*.conf at the top of sshd_config, so the
# drop-ins win (first occurrence wins in sshd); print them first.
for f in /etc/ssh/sshd_config.d/*.conf /etc/ssh/sshd_config; do
  [ -f "$f" ] || continue
  echo "### $f"
  if [ -r "$f" ]; then cat "$f" 2>/dev/null; else asroot cat "$f"; fi
done

sec listening
if have ss; then
  if [ "$ROOT" = 1 ]; then $SUDO ss -lntupH 2>/dev/null || ss -lntuH 2>/dev/null; else ss -lntuH 2>/dev/null; fi
elif have netstat; then
  netstat -lntu 2>/dev/null | grep -E '^(tcp|udp)'
else echo __MISSING__; fi

sec authorized-keys
# user uid dir_mode file_mode key_count — for every account that has one.
if [ "$ROOT" = 1 ]; then
  $SUDO sh -c '
    while IFS=: read -r u _ uid _ _ home _; do
      [ -n "$home" ] && [ -d "$home" ] || continue
      f="$home/.ssh/authorized_keys"
      [ -f "$f" ] || continue
      n=$(grep -cvE "^[[:space:]]*(#|$)" "$f" 2>/dev/null)
      dm=$(stat -c %a "$home/.ssh" 2>/dev/null)
      fm=$(stat -c %a "$f" 2>/dev/null)
      echo "$u $uid ${dm:-?} ${fm:-?} ${n:-0}"
    done < /etc/passwd' 2>/dev/null
else
  echo __NOSUDO__
fi

sec pam-sshd
cat /etc/pam.d/sshd 2>/dev/null
echo "### modules"
ls /lib/security/pam_google_authenticator.so /lib64/security/pam_google_authenticator.so \
   /usr/lib/security/pam_google_authenticator.so /usr/lib64/security/pam_google_authenticator.so \
   /usr/lib/*/security/pam_google_authenticator.so 2>/dev/null

sec ufw
if have ufw; then asroot ufw status verbose; else echo __MISSING__; fi

sec firewalld
if have firewall-cmd; then
  echo "service=$(svc_active firewalld)"
  echo "### state"; asroot firewall-cmd --state
  echo "### list-all"; asroot firewall-cmd --list-all
else echo __MISSING__; fi

sec nft
if have nft; then asroot nft list ruleset; else echo __MISSING__; fi

sec iptables
if have iptables; then
  asroot iptables -S
  echo "### ip6tables"
  have ip6tables && asroot ip6tables -S
else echo __MISSING__; fi

sec fail2ban
if have fail2ban-client || have fail2ban-server; then
  echo installed=yes
  echo "active=$(svc_active fail2ban)"
  echo "### status"
  if have fail2ban-client; then asroot fail2ban-client status; fi
  echo "### jail-conf"
  for f in /etc/fail2ban/jail.local /etc/fail2ban/jail.d/*.conf /etc/fail2ban/jail.d/*.local; do
    [ -f "$f" ] || continue
    echo "## $f"
    grep -A8 '^\[sshd\]' "$f" 2>/dev/null
  done
else
  echo installed=no
fi

sec updates
if have apt-get; then
  echo pkg=apt
  echo "unattended_installed=$(dpkg-query -W -f='${Status}' unattended-upgrades 2>/dev/null)"
  echo "### periodic"
  cat /etc/apt/apt.conf.d/20auto-upgrades 2>/dev/null
  apt-config dump 2>/dev/null | grep -E '^APT::Periodic::(Unattended-Upgrade|Update-Package-Lists) '
  echo "timer=$(svc_enabled apt-daily-upgrade.timer)"
  echo "### pending"
  sim=$(apt-get -s -o Debug::NoLocking=1 upgrade 2>/dev/null)
  if [ -n "$sim" ]; then
    echo "upgradable=$(printf '%s\n' "$sim" | grep -c '^Inst ')"
    echo "security=$(printf '%s\n' "$sim" | grep '^Inst ' | grep -ci 'security')"
  else
    echo "upgradable=?"
    echo "security=?"
  fi
elif have dnf || have yum; then
  echo pkg=dnf
  if rpm -q dnf-automatic >/dev/null 2>&1; then echo unattended_installed=yes; else echo unattended_installed=no; fi
  echo "timer=$(svc_enabled dnf-automatic.timer)"
  echo "timer_install=$(svc_enabled dnf-automatic-install.timer)"
  echo "### pending"
  if have dnf; then
    n=$(dnf -q -C updateinfo list security 2>/dev/null | grep -cvE '^(Last metadata|$)')
    echo "security=${n:-?}"
  else
    echo "security=?"
  fi
elif have apk; then
  echo pkg=apk
  echo unattended_installed=n/a
  echo "### pending"
  n=$(apk version -l '<' 2>/dev/null | grep -vc '^Installed')
  echo "upgradable=${n:-?}"
  echo "security=?"
else
  echo pkg=unknown
fi
echo "### reboot"
if [ -f /var/run/reboot-required ] || [ -f /run/reboot-required ]; then echo reboot_required=yes; else echo reboot_required=no; fi
if have needs-restarting; then needs-restarting -r >/dev/null 2>&1; echo "needs_restarting_rc=$?"; fi

sec sudoers
asroot sh -c 'cat /etc/sudoers /etc/sudoers.d/* 2>/dev/null'

sec passwd
cat /etc/passwd 2>/dev/null

sec shadow-empty
# Names of accounts whose password field is empty (passwordless login).
asroot awk -F: '$2 == "" { print $1 }' /etc/shadow

sec sysctl
for k in net.ipv4.tcp_syncookies net.ipv4.conf.all.rp_filter net.ipv4.conf.default.rp_filter \
         net.ipv4.icmp_echo_ignore_broadcasts net.ipv4.ip_forward; do
  v=$(sysctl -n "$k" 2>/dev/null)
  [ -n "$v" ] || v=$(cat "/proc/sys/$(echo "$k" | tr . /)" 2>/dev/null)
  echo "$k=$v"
done

sec docker
if have docker || [ -S /var/run/docker.sock ] || [ -d /var/lib/docker ]; then echo docker=yes; else echo docker=no; fi
have podman && echo podman=yes

sec swap
cat /proc/swaps 2>/dev/null
echo "### free"
free -m 2>/dev/null | grep -i '^swap'

sec time
timedatectl show 2>/dev/null || timedatectl 2>/dev/null
echo "### services"
for s in chronyd chrony systemd-timesyncd ntpd ntp openntpd ntpsec; do
  echo "$s=$(svc_active "$s")"
done

sec journald
if have journalctl; then
  grep -hE '^[[:space:]]*SystemMaxUse' /etc/systemd/journald.conf /etc/systemd/journald.conf.d/*.conf 2>/dev/null
  echo "### usage"
  journalctl --disk-usage 2>/dev/null
else echo __MISSING__; fi

sec coredumps
echo "core_pattern=$(sysctl -n kernel.core_pattern 2>/dev/null)"
echo "ulimit_c=$(ulimit -c 2>/dev/null)"
grep -hE '^[[:space:]]*Storage' /etc/systemd/coredump.conf /etc/systemd/coredump.conf.d/*.conf 2>/dev/null
grep -hE '^[^#]*hard[[:space:]]+core' /etc/security/limits.conf /etc/security/limits.d/*.conf 2>/dev/null

sec end
exit 0
`
