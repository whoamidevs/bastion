# Bastion: server cleanup.
# Go puts the call (scan, or clean with its keys) after these functions, so the
# shell has read everything before the first command runs.
export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin:/snap/bin"
LOCK=/run/bastion-server-clean
JOURNAL_KEEP=204800 # KB of the system journal that always stay
LOG_KEEP=2048 # KB at the end of every container log that stay
TAB=$(printf '\t')
sec() { printf '@@@ %s\n' "$1"; }
die() { echo "!! $*" >&2; exit 1; }
fail() { printf 'fail=%s\n' "$*"; }
freed() { [ "${1:-0}" -gt 0 ] && echo "freed=$(($1 * 1024))"; }
last() { grep -v '^$' "$1" | tail -n 1 | cut -c1-300; }
has() { command -v "$1" >/dev/null 2>&1; }
# lim <seconds> <command>: one slow folder must not hold up all the rest.
lim() { if has timeout; then timeout "$@"; else shift; "$@"; fi; }
busy() { [ -s $LOCK ] && kill -0 "$(cat $LOCK)" 2>/dev/null; }

# Every t_* prints the paths of one kind of junk, separated by NUL. The scan
# measures them and the cleanup deletes them, so both always mean the same.

# Logs already set aside by rotation. Who logged in and from where stays: the
# "Безопасность" tab reads it. "*bin*" are the change logs of MySQL.
t_oldlogs() {
  find /var/log -xdev \( -path /var/log/journal -o -path /var/log/audit -o -path /var/log/pods -o -path /var/log/containers \) -prune -o \
    -type f -mmin +60 \( -name '*.gz' -o -name '*.xz' -o -name '*.bz2' -o -name '*.zst' -o -name '*.old' -o -name '*.[0-9]' -o -name '*.log.[0-9]*' -o -name '*-20[0-9][0-9][0-9][0-9][0-9][0-9]' \) \
    ! -name 'auth.log*' ! -name 'secure*' ! -name 'wtmp*' ! -name 'fail2ban*' ! -name '*bin*' -print0 2>/dev/null
}
# Logs being written right now that have grown huge.
t_biglogs() {
  find /var/log -xdev \( -path /var/log/journal -o -path /var/log/audit -o -path /var/log/pods -o -path /var/log/containers \) -prune -o \
    -type f -size +102400k \( -name '*.log' -o -name syslog -o -name messages -o -name debug -o -name btmp \) \
    ! -name 'auth.log' ! -name 'fail2ban.log' ! -name '*bin*' -print0 2>/dev/null
}
t_crash() { find /var/crash /var/lib/systemd/coredump -xdev -type f -print0 2>/dev/null; }
t_packages() { find /var/cache/apt/archives /var/cache/dnf /var/cache/yum -xdev -type f ! -name lock -print0 2>/dev/null; }
# What npm, pip and the like download again when they need it.
t_caches() {
  for h in /root /home/*; do
    for c in .npm/_cacache .cache/pip .cache/uv .cache/yarn .cache/pnpm .cache/node-gyp .cache/composer .composer/cache .cache/go-build .bun/install/cache .cargo/registry/cache; do
      # A link on the way could lead anywhere: only a folder that is really here.
      [ -d "$h/$c" ] && [ "$(readlink -f "$h/$c")" = "$h/$c" ] && printf '%s\0' "$h/$c"
    done
  done
}
t_tmp() {
  find /tmp /var/tmp -xdev \( -name 'systemd-private-*' -o -name 'snap-private-tmp' -o -name 'bastion*' \) -prune -o -type f -mtime +10 -atime +10 -ctime +10 -print0 2>/dev/null
}

# item <key> <KB> <count>, and lines about what is in it.
item() { printf 'item\t%s\t%s\t%s\n' "$1" "${2:-0}" "${3:-0}"; }
measure() {
  "t_$1" | lim 60 xargs -0 -r du -sk 2>/dev/null | sort -rn |
    awk -F'\t' -v k="$1" '{ s += $1; n++; if (n <= 8) d = d "det\t" $1 "\t" $2 "\n" } END { printf "item\t%s\t%d\t%d\n%s", k, s, n, d }'
}

# Containers whose log is a plain file: KB that can go, path, name.
container_logs() {
  has docker || return 0
  docker ps -aq --no-trunc 2>/dev/null | xargs -r docker inspect --type container --format '{{.HostConfig.LogConfig.Type}}	{{.LogPath}}	{{.Name}}' 2>/dev/null |
    while IFS="$TAB" read -r kind p name; do
      [ "$kind" = json-file ] && [ -f "$p" ] || continue
      case "$p" in */containers/*-json.log) ;; *) continue;; esac
      kb=$(du -ck "$p" "$p".* 2>/dev/null | tail -n 1 | cut -f1)
      [ "${kb:-0}" -ge 5120 ] && printf '%s\t%s\t%s\n' "$((kb - LOG_KEEP))" "$p" "${name#/}"
    done | sort -rn
}
journal_kb() { [ -d /var/log/journal ] && du -sk /var/log/journal 2>/dev/null | cut -f1; }
snaps_off() { has snap && lim 20 snap list --all 2>/dev/null | awk '$NF ~ /disabled/ && $3 ~ /^x?[0-9]+$/ { print $1, $3 }'; }
unneeded() { has apt-get && lim 60 apt-get -s autoremove 2>/dev/null | sed -n 's/^Remv \([^ ]*\).*/\1/p' | sort -u; }

# The slow parts of the scan. They run side by side, each into a file of its own.
slow_docker() { lim 120 docker system df --format '{{.Type}}	{{.Size}}	{{.Reclaimable}}' 2>/dev/null; }
slow_parts() { lim 120 docker system df -v --format '{{range .Images}}image	{{.Containers}}	{{.UniqueSize}}	{{.Repository}}:{{.Tag}}{{println}}{{end}}{{range .Volumes}}volume	{{.Links}}	{{.Size}}	{{.Name}}{{println}}{{end}}{{range .Containers}}layer	1	{{.Size}}	{{.Names}}{{println}}{{end}}' 2>/dev/null; }
# The size of Docker is taken as a whole, everything else folder by folder.
slow_dockerdirs() { for d in "$R" /var/lib/containerd; do [ -d "$d" ] && lim 90 nice du -xsk "$d" 2>/dev/null; done; }
# Several folders at a time, so that one huge folder does not hide the others.
# The line about / comes only when every folder has been counted.
slow_dirs() {
  root=$(stat -c %d /)
  for d in /* /var/*; do
    [ "$d" = /var ] || [ "$d" = "$R" ] || [ -L "$d" ] || [ ! -d "$d" ] || [ "$(stat -c %d "$d")" != "$root" ] || printf '%s\0' "$d"
  done | lim 90 xargs -0 -r -n 1 -P 4 nice du -xsk --exclude="$R" --exclude=/var/lib/docker --exclude=/var/lib/containerd 2>/dev/null
  case $? in 124|137|143) ;; *) printf '0\t/\n';; esac
}

scan() {
  TMP=$(mktemp -d /run/bastion-scan.XXXXXX 2>/dev/null || mktemp -d) || die "Не удалось создать временную папку: возможно, на диске совсем нет места."
  trap 'rm -rf "${TMP:?}"' EXIT
  trap 'exit 1' HUP INT TERM
  R=""
  has docker && R=$(lim 20 docker info --format '{{.DockerRootDir}}' 2>/dev/null)
  slow="dockerdirs dirs"
  [ -n "$R" ] && slow="docker parts $slow"
  R=${R:-/var/lib/docker}
  for k in $slow; do "slow_$k" > "$TMP/$k" & done
  busy && sec busy
  sec disk
  df -kP / 2>/dev/null | tail -n 1 | awk '{ print $2 "\t" $3 "\t" $4 }'
  sec junk
  container_logs | awk -F'\t' '{ s += $1; n++; d = d "det\t" $1 "\t" $3 "\n" } END { printf "item\tcontainers\t%d\t%d\n%s", s, n, d }'
  j=$(journal_kb); j=$((${j:-0} - JOURNAL_KEEP)); [ $j -gt 0 ] && item journal $j 1
  measure oldlogs; measure biglogs; measure crash; measure packages; measure caches; measure tmp
  snaps_off | while read -r n r; do
    printf '%s\t%s\n' "$(du -k "/var/lib/snapd/snaps/${n}_$r.snap" 2>/dev/null | cut -f1)" "$n"
  done | awk -F'\t' '{ s += $1; n++; d = d "det\t" $1 + 0 "\t" $2 "\n" } END { printf "item\tsnaps\t%d\t%d\n%s", s, n, d }'
  p=$(unneeded)
  if [ -n "$p" ]; then
    # shellcheck disable=SC2086
    dpkg-query -W -f '${Installed-Size}\t${Package}\n' $p 2>/dev/null | sort -rn | awk -F'\t' '{ s += $1; n++; d = d "det\t" $1 + 0 "\t" $2 "\n" } END { printf "item\tunneeded\t%d\t%d\n%s", s, n, d }'
  fi

  sec gone
  # Deleted files a program still holds open: the space comes back only when
  # the program is restarted.
  lim 30 find /proc/[0-9]*/fd -lname '/* (deleted)' ! -lname '/memfd:*' ! -lname '/dev/*' ! -lname '/run/*' ! -lname '/SYSV*' ! -lname '/proc/*' 2>/dev/null | while read -r f; do
    s=$(stat -L -c '%b %d:%i' "$f" 2>/dev/null) || continue
    [ "${s%% *}" -ge 20480 ] || continue
    q=${f#/proc/}; printf '%s\t%s\t%s\n' "$((${s%% *} / 2))" "${s#* }" "$(cat "/proc/${q%%/*}/comm" 2>/dev/null)"
  done | sort -u -t "$TAB" -k2,2
  sec swap
  awk 'NR > 1 && $2 == "file" { print $3 "\t" $1 }' /proc/swaps 2>/dev/null
  wait
  for k in $slow; do sec "$k"; cat "$TMP/$k"; done
  sec end
}

clean_begin() {
  # Finishes on its own even if the connection to Bastion is lost.
  trap '' HUP PIPE
  systemctl is-active --quiet bastion-vault-job 2>/dev/null && die "Сейчас идёт перенос данных в зашифрованное хранилище. Очистите место, когда он закончится."
  busy && die "Очистка уже идёт. Подождите, пока она закончится."
  # In memory: the disk may be full, that is what the cleanup is for.
  TMP=$(mktemp -d /run/bastion-clean.XXXXXX 2>/dev/null || mktemp -d) || die "Не удалось создать временную папку: возможно, на диске совсем нет места."
  echo $$ > $LOCK
  trap 'rm -rf "${TMP:?}"; rm -f $LOCK' EXIT
  trap 'exit 1' INT TERM
}

# drop <key> <command ...>: counts what the paths took and runs the command on them.
drop() {
  k=$1; shift
  # find also "fails" over a folder that is not there: the exit code says nothing.
  "t_$k" > "$TMP/list"
  [ -s "$TMP/list" ] || return 0
  # A list cut short in the middle of a path would name some other folder.
  [ -z "$(tail -c 1 "$TMP/list" | tr -d '\0')" ] || { fail "Не удалось составить список файлов."; return; }
  was=$(xargs -0 -r du -sk < "$TMP/list" 2>/dev/null | awk '{ s += $1 } END { print s + 0 }')
  xargs -0 -r "$@" < "$TMP/list" 2>"$TMP/err" || fail "$(last "$TMP/err")"
  now=$(xargs -0 -r du -sk < "$TMP/list" 2>/dev/null | awk '{ s += $1 } END { print s + 0 }')
  freed $((was - now))
}
clean_oldlogs() { drop oldlogs rm -f --; }
# Emptied, not deleted: the program goes on writing into the same file.
clean_biglogs() { drop biglogs truncate -s 0 --; }
clean_crash() { drop crash rm -f --; }
clean_packages() { drop packages rm -f --; }
clean_caches() { drop caches rm -rf --one-file-system --; }
clean_tmp() { drop tmp rm -f --; }
# The old part of the log is cut out and leaves a hole, the size stays the same.
# Docker remembers how long the file was: after a plain "truncate" every
# "docker logs --tail", Coolify's and ours too, hangs until the next restart.
clean_containers() {
  container_logs > "$TMP/logs"
  while IFS="$TAB" read -r _ p name; do
    was=$(du -ck "$p" "$p".* 2>/dev/null | tail -n 1 | cut -f1)
    rm -f "$p".*
    cut=$((($(stat -c %s "$p") / 4096 - LOG_KEEP / 4) * 4096))
    [ $cut -le 0 ] || fallocate -p -o 0 -l $cut "$p" 2>"$TMP/err" || fail "$name: $(last "$TMP/err")"
    now=$(du -k "$p" | cut -f1); freed $((was - ${now:-was}))
  done < "$TMP/logs"
}
clean_journal() {
  was=$(journal_kb)
  journalctl --rotate >/dev/null 2>&1
  journalctl --vacuum-size="${JOURNAL_KEEP}K" >/dev/null 2>"$TMP/err" || fail "Системный журнал: $(last "$TMP/err")"
  now=$(journal_kb); freed $((${was:-0} - ${now:-0}))
}
clean_snaps() {
  snaps_off > "$TMP/snaps"
  while read -r n r; do
    kb=$(du -k "/var/lib/snapd/snaps/${n}_$r.snap" 2>/dev/null | cut -f1)
    if snap remove "$n" --revision="$r" >/dev/null 2>"$TMP/err" </dev/null; then freed "${kb:-0}"; else fail "$n: $(last "$TMP/err")"; fi
  done < "$TMP/snaps"
}
# clean_unneeded <packages the user saw>
clean_unneeded() {
  now=$(unneeded | tr '\n' ' ')
  [ -n "$now" ] || return 0
  for p in $now; do
    case " $1 " in *" $p "*) ;; *) fail "Список ненужных пакетов изменился, поэтому они не тронуты. Посчитайте заново."; return;; esac
  done
  # shellcheck disable=SC2086
  kb=$(dpkg-query -W -f '${Installed-Size}\n' $now 2>/dev/null | awk '{ s += $1 } END { print s + 0 }')
  if DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 apt-get -y -q -o DPkg::Lock::Timeout=60 autoremove >/dev/null 2>"$TMP/err" </dev/null; then freed "$kb"
  else fail "Ненужные пакеты: $(last "$TMP/err")"; fi
}
