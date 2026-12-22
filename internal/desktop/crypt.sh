#!/bin/sh
# Bastion: encrypted storage for this server's data.
#
# By hand, over SSH and without Bastion:
#   bastion-vault open      asks for the password, opens the storage, starts Docker
#   bastion-vault close     stops Docker and closes it
#   bastion-vault status
#
# The password is never written to this server. Never type it into the hosting
# company's web console: what is typed there can be recorded.
#
# Layout: a LUKS2 file (vault.img) with ext4 inside, mounted on $MNT. The folders
# in DIRS live in $MNT/data/<path> and are bind-mounted back to where programs
# expect them. PHASE says how far moving them got, so a reboot or a lost
# connection in the middle never leaves the data in doubt:
#   created    the storage exists, nothing is moved
#   copying    being copied; the originals are in use
#   switching  copied and compared; folders are being swapped, Docker is held
#   done       the storage is in use
#   leaving    copied back; folders are being swapped back
#
# With MODE=parts only the chosen sites live here. Their folders are replaced by
# links into the storage instead of mounts, and Docker itself is not held: while
# the storage is closed the links lead nowhere, Docker refuses to start exactly
# these containers and everything else works. held lists the containers this
# script stopped and has to start again.
#
# Every removal names its variable as ${X:?}: an empty one stops the script.
export LC_ALL=C DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
umask 077

SELF=/usr/local/sbin/bastion-vault
ETC=/etc/bastion
CONF=$ETC/vault.conf
SWAPS=$ETC/swap.list
VAR=/var/lib/bastion-vault
IMG=$VAR/vault.img
MAP=bastion-vault
DEV=/dev/mapper/$MAP
MNT=/srv/bastion-vault
KEEP=$MNT/.bastion
SUF=.bastion-plain
UNITD=/etc/systemd/system
UNITS="docker.service docker.socket containerd.service"
DIRS=""
PHASE=""
MODE=""
[ -f "$CONF" ] && . "$CONF"

has() { command -v "$1" >/dev/null 2>&1; }
die() { echo "!! $*" >&2; exit 1; }
say() { echo "== $*"; }
mounted() { mountpoint -q "$1" 2>/dev/null; }
parts() { [ "$MODE" = parts ]; }
linked() { [ "$(readlink "$1" 2>/dev/null)" = "$MNT/data$1" ]; }
# Does the folder live in the storage right now?
inside() { if parts; then linked "$1" && [ -d "$1" ]; else mounted "$1"; fi; }
kb() { df -Pk "$1" 2>/dev/null | awk 'NR==2{print $4}'; }
save() {
  mkdir -p "$ETC"
  printf "DIRS='%s'\nPHASE='%s'\nMODE='%s'\n" "$DIRS" "$PHASE" "$MODE" > "$CONF.tmp" && mv "$CONF.tmp" "$CONF"
  sync
}
phase() { PHASE=$1; save; }
getkey() { IFS= read -r KEY || [ -n "$KEY" ] || die "Пароль не передан."; [ -n "$KEY" ] || die "Пароль пустой."; }
install_pkgs() { # deb names; rpm names
  if has apt-get; then
    apt-get install -y -q --no-install-recommends $1 >/dev/null 2>&1 </dev/null || { apt-get update -q >/dev/null 2>&1; apt-get install -y -q --no-install-recommends $1 >&2 </dev/null; } || die "Не удалось установить: $1."
  elif has dnf; then dnf install -y -q $2 >&2 </dev/null || die "Не удалось установить: $2."
  else die "На этом сервере нет apt или dnf: установите вручную $1."; fi
}

# ---------------------------------------------------------------- information

docker_root() { r=$(docker info --format '{{.DockerRootDir}}' 2>/dev/null); if [ -n "$r" ]; then echo "$r"; elif [ -d /var/lib/docker ]; then echo /var/lib/docker; fi; }
live_restore() { docker info --format '{{.LiveRestoreEnabled}}' 2>/dev/null | grep -q true; }

# Folders worth moving, one per line.
candidates() {
  if has docker; then
    R=$(docker_root); [ -n "$R" ] && [ -d "$R" ] && echo "$R"
    [ -d /var/lib/containerd ] && systemctl cat containerd.service >/dev/null 2>&1 && echo /var/lib/containerd
  fi
  [ -d /data/coolify ] && echo /data/coolify
}

# Every folder of every container: container, folder, kind.
mounts() {
  docker ps -aq --no-trunc 2>/dev/null | xargs -r docker inspect --type container --format '{{$n := .Name}}{{range .Mounts}}{{$n}}	{{.Source}}	{{.Type}}{{println}}{{end}}' 2>/dev/null | sed -n 's#^/##p'
}

# Folders with the containers' own data: volumes and folders of the server, but
# nothing that belongs to the system, to Docker or to Coolify itself.
data_dirs() {
  R=$(docker_root)
  mounts | awk -F'\t' '$3=="bind"||$3=="volume"{print $2}' | sort -u | while IFS= read -r d; do
    case "$d" in
      "$R"/volumes/*/_data) ;;
      "$R"|"$R"/*|/var/lib/containerd|/var/lib/containerd/*) continue;;
      /data/coolify/services/*/*|/data/coolify/applications/*/*|/data/coolify/databases/*/*) ;;
      /data/coolify|/data/coolify/*) continue;;
      */.ssh|*/.ssh/*|*/.docker|*/.docker/*) continue;;
      /home/*/*|/root/*|/var/lib/*|/var/www|/var/www/*) ;;
      /home/*|/var/*) continue;;
      /*/*) ;;
      *) continue;;
    esac
    [ -d "$d" ] && [ -z "$(system_dir "$d")" ] && echo "$d"
  done
}
system_dir() {
  case "$1/" in /bin/*|/boot/*|/dev/*|/etc/*|/lib*/*|/proc/*|/run/*|/sbin/*|/sys/*|/usr/*|/var/run/*|/var/log/*|/var/lib/dpkg/*|/var/lib/apt/*|/var/lib/systemd/*|"$VAR"/*|"$MNT"/*) echo 1;; esac
}

# Why a folder cannot be moved, or nothing.
obstacle() {
  [ -z "$(system_dir "$1")" ] || { echo "$1 — системная папка."; return; }
  [ -L "$1" ] && { echo "$1 — это ссылка на другую папку."; return; }
  mounted "$1" && { echo "$1 уже лежит на отдельном диске."; return; }
  case "$1" in *[!A-Za-z0-9/._-]*) echo "В пути $1 есть необычные символы."; return;; esac
  s=$(awk -v d="$1/" 'index($2,d)==1 && $3!="overlay" && $3!="nsfs" && $3!="tmpfs" && $3!="proc" && $3!="fuse.overlayfs" {print $2; exit}' /proc/mounts)
  [ -n "$s" ] && echo "Внутри $1 подключён другой диск ($s)."
}

cmd_info() {
  [ -d /run/systemd/system ] && echo "systemd=1"
  has apt-get && echo "pkg=apt"; has dnf && echo "pkg=dnf"
  echo "container=$(systemd-detect-virt -c 2>/dev/null | grep -v '^none$')"
  { [ -d /sys/module/dm_crypt ] || modprobe -n dm_crypt >/dev/null 2>&1; } && { [ -e /dev/loop-control ] || modprobe -n loop >/dev/null 2>&1; } && echo "kernel=1"
  echo "mem_kb=$(awk '/^MemTotal/{print $2}' /proc/meminfo)"
  echo "free_kb=$(kb /var/lib)"
  if has docker; then
    echo "docker=1"
    live_restore && echo "live_restore=1"
    case "$(readlink -f "$(command -v docker)")" in *snap*) echo "docker_snap=1";; esac
  fi
  grep -qsE '^[^/]*Automatic-Reboot "?true' /etc/apt/apt.conf.d/* && echo "autoreboot=1"
  st=none
  if [ -f "$IMG" ]; then
    st=closed; mounted "$MNT" && st=open
    echo "img_kb=$(($(stat -c %s "$IMG") / 1024))"
    if [ $st = open ]; then
      df -Pk "$MNT" | awk 'NR==2{print "vault_free_kb="$4}'
      echo "files=$(ls -A "$MNT/files" 2>/dev/null | wc -l)"
    fi
  fi
  echo "state=$st"
  echo "phase=$PHASE"
  echo "mode=$MODE"
  if has docker; then
    docker ps -aq 2>/dev/null | xargs -r docker inspect --type container --format 'ct={{.Name}}	{{.State.Running}}	{{with index .Config.Labels "com.docker.compose.project"}}{{.}}{{end}}	{{with index .Config.Labels "coolify.resourceName"}}{{.}}{{end}}' 2>/dev/null
    mounts | sed 's/^/src=/'
  fi
  if [ "$st" = none ]; then
    for d in $(candidates); do printf 'dir=%s\t%s\t%s\n' "$d" "$(du -xsk "$d" 2>/dev/null | cut -f1)" "$(obstacle "$d")"; done
    has docker && data_dirs | while IFS= read -r d; do printf 'data=%s\t%s\t%s\n' "$d" "$(du -xsk "$d" 2>/dev/null | cut -f1)" "$(obstacle "$d")"; done
  else
    for d in $DIRS; do printf 'dir=%s\t0\t\n' "$d"; [ -d "$d$SUF" ] && echo "plain=1"; done
    has docker && echo "docker_active=$(systemctl is-active docker 2>/dev/null)"
  fi
  [ -s "$VAR/expect_kb" ] && echo "expect_kb=$(cat "$VAR/expect_kb")"
  [ -s "$VAR/missing" ] && echo "missing=$(tr '\n' ' ' < "$VAR/missing")"
  swap_list | while read -r path size used enc; do printf 'swap=%s\t%s\t%s\t%s\n' "$path" "$size" "$used" "$enc"; done
  if [ -s "$SWAPS" ]; then if [ -f "$UNITD/bastion-swap.service" ]; then echo "swap_mode=encrypt"; else echo "swap_mode=off"; fi; fi
  if [ -f "$UNITD/bastion-backup.timer" ]; then
    echo "backup=1"
    echo "backup_time=$(sed -n 's/^OnCalendar=\*-\*-\* //p' "$UNITD/bastion-backup.timer")"
    [ -f "$ETC/backup.where" ] && echo "backup_where=$(cat "$ETC/backup.where")"
    [ -f "$VAR/backup.ok" ] && echo "backup_ok=$(cat "$VAR/backup.ok")"
  fi
  cmd_jobs
}

# The state of background work and the end of its log.
cmd_jobs() {
  for j in vault backup; do
    [ -f "$VAR/$j.state" ] || continue
    s=$(head -n 1 "$VAR/$j.state")
    case "$s" in running*)
      on=0; systemctl is-active --quiet "bastion-$j-job" 2>/dev/null && on=1
      [ $j = backup ] && [ "$(systemctl show -p ActiveState --value bastion-backup.service 2>/dev/null)" = activating ] && on=1
      # It may have finished between the two looks.
      [ $on = 1 ] || { s=$(head -n 1 "$VAR/$j.state"); case "$s" in running*) s="broken${s#running}";; esac; };;
    esac
    echo "job=$j $s"
    tail -n 40 "$VAR/$j.log" 2>/dev/null | cut -c1-300 | sed "s/^/log=$j /"
  done
  mounted "$MNT" && df -Pk "$MNT" | awk 'NR==2{print "vault_used_kb="$3}'
  return 0
}

# ---------------------------------------------------------------- background work

# Moved into place whole, so that nobody reads it half-written.
state() { mkdir -p "$VAR"; echo "$2" > "$VAR/$1.state.tmp" && mv "$VAR/$1.state.tmp" "$VAR/$1.state"; }

cmd_start() { # job name, command and its arguments
  j=$1; shift
  systemctl is-active --quiet "bastion-$j-job" && die "Предыдущая работа ещё не закончилась."
  systemctl reset-failed "bastion-$j-job" 2>/dev/null
  state "$j" "running $1"; : > "$VAR/$j.log"
  systemd-run --quiet --unit="bastion-$j-job" /bin/sh "$SELF" job "$j" "$@" >&2 || { state "$j" "fail $1"; die "Не удалось запустить работу в фоне."; }
}

cmd_job() {
  j=$1; c=$2; shift 2
  state "$j" "running $c"
  if ( "do_$c" "$@" ) > "$VAR/$j.log" 2>&1; then state "$j" "ok $c"; else state "$j" "fail $c"; exit 1; fi
}

# ---------------------------------------------------------------- Docker

# Is Docker tied to the folders being moved?
docker_here() { [ -n "$DIRS" ] && has docker; }

# Containers whose data is in DIRS.
on_dirs() { mounts | awk -F'\t' -v dirs="$DIRS" 'BEGIN{n=split(dirs,d," ")} {for(i=1;i<=n;i++) if($2==d[i]||index($2,d[i] "/")==1){print $1; next}}' | sort -u; }
# And the rest of the same sites: a bot has no use for running without its database.
members() {
  on_dirs > "$VAR/on"
  docker ps -aq | xargs -r docker inspect --type container --format '{{.Name}}	{{with index .Config.Labels "com.docker.compose.project"}}{{.}}{{end}}' 2>/dev/null | sed 's#^/##' > "$VAR/all"
  awk -F'\t' 'pass==1{on[$1]=1} pass==2&&($1 in on)&&$2!=""{p[$2]=1} pass==3&&(($1 in on)||($2 in p)){print $1}' pass=1 "$VAR/on" pass=2 "$VAR/all" pass=3 "$VAR/all" | sort -u
}
# Stops whatever works with the folders: the chosen sites, or all of Docker.
halt() {
  has docker || return 0
  if ! parts; then stop_docker; return; fi
  members > "$VAR/ours"; running | comm -12 - "$VAR/ours" > "$VAR/now"
  touch "$VAR/held"; sort -u "$VAR/held" "$VAR/now" > "$VAR/held.tmp" && mv "$VAR/held.tmp" "$VAR/held" || return 1
  sync
  [ ! -s "$VAR/now" ] || xargs docker stop -t 30 < "$VAR/now" >/dev/null 2>&1
  [ -z "$(running | comm -12 - "$VAR/ours")" ]
}
# And starts it again. In parts mode fails if Docker refuses a container.
revive() {
  has docker || return 0
  if ! parts; then start_docker && wait_docker; return; fi
  wait_docker || return 1
  for try in 1 2; do # a container may lean on the network of another one
    : > "$VAR/refused"
    [ -s "$VAR/held" ] || return 0
    while read -r x; do
      docker inspect --type container "$x" >/dev/null 2>&1 </dev/null || continue # replaced by a newer one meanwhile
      docker start "$x" >/dev/null 2>"$VAR/err" </dev/null || { echo "$x" >> "$VAR/refused"; [ $try = 1 ] || echo "$x: $(tail -n 1 "$VAR/err")"; }
    done < "$VAR/held"
    [ -s "$VAR/refused" ] || { rm -f "${VAR:?}/held"; return 0; }
    sleep 3
  done
  return 1
}
stop_docker() {
  has docker || return 0
  systemctl stop docker.socket docker.service >/dev/null 2>&1
  systemctl is-active --quiet docker.service && return 1
  systemctl stop containerd.service >/dev/null 2>&1
  return 0
}
start_docker() {
  has docker || return 0
  systemctl daemon-reload
  systemctl reset-failed $UNITS 2>/dev/null
  systemctl start containerd.service 2>/dev/null
  systemctl start docker.socket 2>/dev/null
  systemctl start docker.service
}
wait_docker() { n=0; until docker info >/dev/null 2>&1; do n=$((n+1)); [ $n -gt 90 ] && return 1; sleep 1; done; }
running() { docker ps --format '{{.Names}}' 2>/dev/null | sort; }
# Containers that ran before and do not run now.
wait_containers() {
  n=0
  while :; do
    running > "$VAR/after"
    comm -23 "$VAR/before" "$VAR/after" > "$VAR/missing"
    [ -s "$VAR/missing" ] || return 0
    n=$((n+1)); [ $n -gt 60 ] && return 1
    sleep 2
  done
}

# Docker must not start on empty folders while the storage is closed: it would
# begin a new, empty life there. After= keeps the storage until Docker stops.
hold() {
  for u in $UNITS; do
    w=""; a=""
    if parts; then a=" $(systemd-escape -p --suffix=mount "$MNT")"; else
    for x in $DIRS; do
      w="$w
ConditionPathIsMountPoint=$x"
      a="$a $(systemd-escape -p --suffix=mount "$x")"
    done; fi
    mkdir -p "$UNITD/$u.d"
    printf '# Bastion: goes together with the encrypted storage\n[Unit]\nAfter=%s%s\n' "$a" "$w" > "$UNITD/$u.d/bastion-vault.conf"
    chmod 755 "$UNITD/$u.d"; chmod 644 "$UNITD/$u.d/bastion-vault.conf"
  done
  systemctl daemon-reload
}
unhold() {
  for u in $UNITS; do rm -f "${UNITD:?}/${u:?}.d/bastion-vault.conf"; rmdir "${UNITD:?}/${u:?}.d" 2>/dev/null; done
  systemctl daemon-reload
}

# ---------------------------------------------------------------- the storage

bind_all() {
  for d in $DIRS; do
    mounted "$d" && continue
    [ -d "$MNT/data$d" ] || { echo "!! В хранилище нет $d." >&2; return 1; }
    # Something wrote here while the storage was closed: keep it aside.
    if [ -d "$d" ] && [ -n "$(ls -A "$d" 2>/dev/null)" ]; then mv "$d" "$d.bastion-stray-$(date +%s)" || return 1; fi
    mkdir -p "$d"; mount --bind "$MNT/data$d" "$d" || return 1
  done
}
unbind_all() { for d in $DIRS; do while mounted "$d"; do umount "$d" 2>/dev/null || return 1; done; done; }

# A folder that came to life where the link or the original should be.
aside() { [ -d "$1" ] && [ ! -L "$1" ] || return 0; rmdir "${1:?}" 2>/dev/null || mv "$1" "$1.bastion-stray-$(date +%s)"; }

# Swaps every original folder for the one in the storage. Safe to repeat.
switch_in() {
  if parts; then
    for d in $DIRS; do
      linked "$d" && continue
      [ -d "$MNT/data$d" ] || { echo "!! В хранилище нет $d." >&2; return 1; }
      if [ -e "$d$SUF" ]; then aside "$d" || return 1; else mv "$d" "$d$SUF" || return 1; fi
      ln -s "$MNT/data$d" "$d" || return 1
    done
    sync; return 0
  fi
  for d in $DIRS; do
    mounted "$d" && continue
    [ -e "$d$SUF" ] || mv "$d" "$d$SUF" || return 1
  done
  bind_all
}
# And back. Safe to repeat.
switch_out() {
  if parts; then
    for d in $DIRS; do
      [ -e "$d$SUF" ] || continue
      if linked "$d"; then rm -f "${d:?}" || return 1; else aside "$d" || return 1; fi
      mv "$d$SUF" "$d" || return 1
    done
    sync; return 0
  fi
  unbind_all || return 1
  for d in $DIRS; do
    [ -e "$d$SUF" ] || continue
    [ -d "$d" ] && { rmdir "${d:?}" || return 1; }
    mv "$d$SUF" "$d" || return 1
  done
}

open_dev() {
  [ -e "$DEV" ] && return 0
  modprobe dm_crypt 2>/dev/null; modprobe loop 2>/dev/null
  printf '%s' "$KEY" | cryptsetup open --type luks2 --key-file - "$IMG" "$MAP"
}
check_key() { printf '%s' "$KEY" | cryptsetup open --test-passphrase --type luks2 --key-file - "$IMG" 2>/dev/null || { echo "!! Пароль не подошёл." >&2; exit 2; }; }

# Where a folder goes. The way to it stays passable for programs that are not root.
place() {
  mkdir -p "$MNT/data$1" || return 1
  x=$1; while x=${x%/*}; [ -n "$x" ]; do chmod 711 "$MNT/data$x"; done
  chmod 711 "$MNT" "$MNT/data"
}

cmd_setup_parts() { MODE=parts; cmd_setup "$@"; }
cmd_setup() { # size in GB; folders to move
  G=$1; shift
  getkey
  [ -e "$IMG" ] && die "Хранилище на этом сервере уже есть."
  [ -d /run/systemd/system ] || die "Нужен systemd: без него Docker нельзя удержать до ввода пароля."
  for d in "$@"; do
    [ -d "$d" ] || die "Папки $d нет."
    o=$(obstacle "$d"); [ -z "$o" ] || die "$o"
    [ ! -e "$d$SUF" ] || die "Рядом уже есть $d$SUF: проверьте и уберите эту папку."
    for x in "$@"; do case "$x" in "$d"/*) die "Папка $x лежит внутри $d: выберите что-то одно.";; esac; done
  done
  [ "$(kb /var/lib)" -gt $((G * 1048576 + 2097152)) ] || die "На диске не хватает места: нужно ${G} ГБ и ещё 2 ГБ про запас."
  { has cryptsetup && has rsync; } || install_pkgs "cryptsetup-bin rsync" "cryptsetup rsync"
  mkdir -p "$VAR"; chmod 700 "$VAR"
  undo() { umount "$MNT" 2>/dev/null; [ ! -e "$DEV" ] || cryptsetup close "$MAP"; rm -f "${IMG:?}" "${CONF:?}"; }
  fallocate -l "${G}G" "$IMG" || { rm -f "${IMG:?}"; die "Не удалось занять место под хранилище."; }
  printf '%s' "$KEY" | cryptsetup luksFormat --batch-mode --type luks2 --cipher aes-xts-plain64 --key-size 512 --pbkdf argon2id --pbkdf-memory 262144 --iter-time 2000 --key-file - "$IMG" || { undo; die "Не удалось создать шифрованный раздел."; }
  open_dev || { undo; die "Шифрованный раздел создан, но не открылся: похоже, хостинг не разрешает шифрование дисков."; }
  { mkfs.ext4 -q -m 0 -i 8192 "$DEV" && mkdir -p "$MNT" && mount -o noatime "$DEV" "$MNT"; } || { undo; die "Не удалось подготовить хранилище."; }
  mkdir -p "$MNT/data" "$MNT/files" "$KEEP"
  DIRS="$*"; rm -f "${VAR:?}/missing" "${VAR:?}/held"
  if [ -n "$DIRS" ]; then phase created; else phase done; fi
}

do_migrate() {
  mounted "$MNT" || die "Хранилище закрыто."
  # A chosen site may have started on its old folder again after a reboot, so
  # parts look at every folder anew; what is already switched stays switched.
  case "$PHASE" in created|copying) ;; switching) parts || { switch_and_start; return; };; *) die "Переносить нечего.";; esac
  if ! parts && has docker && live_restore; then die "В Docker включён live-restore: контейнеры не остановятся вместе с ним. Выключите его в /etc/docker/daemon.json."; fi
  TODO=""; for d in $DIRS; do { parts && { linked "$d" || [ -e "$d$SUF" ]; }; } || TODO="$TODO $d"; done
  t=0; for d in $TODO; do o=$(obstacle "$d"); [ -z "$o" ] || die "$o"; t=$((t + $(du -xsk "$d" | cut -f1))); done
  echo $t > "$VAR/expect_kb"
  [ $((t + t / 20 + 524288)) -lt $(( $(kb "$MNT") + $(du -xsk "$MNT/data" | cut -f1) )) ] || die "Данные не помещаются в хранилище: увеличьте его."
  [ "$PHASE" = switching ] || phase copying
  say "Копирую данные. Сайты пока работают как обычно"
  for d in $TODO; do
    place "$d"
    # Files change under a working server; the second pass settles it.
    rsync -aHAXSx --numeric-ids --delete "$d/" "$MNT/data$d/" >/dev/null 2>&1
  done
  touch "$VAR/held"; running | sort -u - "$VAR/held" > "$VAR/before"
  was=$(systemctl is-active docker 2>/dev/null)
  back() {
    if parts; then say "Запускаю сайты снова, ничего не изменилось"; revive
    else say "Возвращаю Docker в работу, ничего не изменилось"; [ "$was" = active ] && start_docker; fi
    [ "$PHASE" = switching ] || phase copying
    die "$1"
  }
  if docker_here; then
    if parts; then say "Останавливаю выбранные сайты, остальные работают"; halt || back "Не все контейнеры остановились."
    else say "Останавливаю Docker: сайты временно недоступны"; halt || back "Docker не остановился."; fi
  fi
  for d in $TODO; do
    # What a stopped Docker leaves mounted is only in the way.
    awk -v d="$d/" 'index($2,d)==1{print $2}' /proc/mounts | sort -r | while read -r m; do umount "$m" 2>/dev/null; done
    m=$(awk -v d="$d/" 'index($2,d)==1{print $2; exit}' /proc/mounts); [ -z "$m" ] || back "Внутри $d что-то ещё используется: $m."
  done
  say "Докопирую то, что изменилось за это время"
  for d in $TODO; do rsync -aHAXSx --numeric-ids --delete "$d/" "$MNT/data$d/" || back "Копирование $d не удалось."; done
  say "Сверяю копию с оригиналом"
  for d in $TODO; do
    x=$(rsync -aHAXSxn --numeric-ids --delete --itemize-changes "$d/" "$MNT/data$d/" 2>&1 | head -n 5)
    [ -z "$x" ] || { echo "$x"; back "Копия $d отличается от оригинала: кто-то продолжает туда писать."; }
  done
  # A deploy could have started a new container on the old folder meanwhile.
  if parts && [ -n "$(on_dirs > "$VAR/on"; running | comm -12 - "$VAR/on")" ]; then back "Пока шёл перенос, один из выбранных сайтов запустили заново. Повторите, когда деплой закончится."; fi
  sync
  phase switching
  switch_and_start
}

switch_and_start() {
  if docker_here; then hold; fi
  say "Подключаю хранилище на место старых папок"
  if ! switch_in; then
    switch_out || die "Папки не удалось поменять местами и вернуть обратно: ими кто-то пользуется. Данные целы, нажмите «Продолжить»."
    unhold; phase copying; revive; die "Папки не удалось поменять местами. Вернул всё как было."
  fi
  if docker_here; then
    if parts; then say "Запускаю сайты"; else say "Запускаю Docker"; fi
    # Going back is only right while nobody has written to the new place: one
    # container that started there may already have.
    if ! revive && ! { parts && [ -n "$(running | comm -12 - "$VAR/held")" ]; }; then
      if parts; then say "Docker не запустил сайты на новом месте, возвращаю как было"
      else journalctl -u docker -n 15 --no-pager -o cat 2>/dev/null; say "Docker не запустился на новом месте, возвращаю как было"; fi
      halt
      switch_out || die "Docker не запустился, и вернуть папки не удалось: ими кто-то пользуется. Данные целы, нажмите «Продолжить»."
      unhold; phase copying; revive
      die "Docker не запустился из хранилища. Вернул всё как было, данные на месте."
    fi
    phase done
    say "Жду, пока поднимутся контейнеры"
    wait_containers || say "Поднялись не все: $(tr '\n' ' ' < "$VAR/missing")"
  fi
  phase done
  say "Готово: данные лежат в зашифрованном хранилище"
}

cmd_open() {
  [ -f "$IMG" ] || die "Хранилища на этом сервере нет."
  if [ -t 0 ]; then
    printf 'Пароль хранилища: ' >&2; stty -echo; IFS= read -r KEY; stty echo; echo >&2
  else getkey; fi
  shut=0
  if ! mounted "$MNT"; then
    shut=1
    if [ -e "$DEV" ]; then check_key; fi
    e=$(open_dev 2>&1) || { case "$e" in *"No key available"*) echo "!! Пароль не подошёл." >&2; exit 2;; esac; die "Хранилище не открылось: $e"; }
    KEY=""
    e2fsck -p "$DEV" >/dev/null 2>&1; [ $? -lt 4 ] || { cryptsetup close "$MAP"; die "Файлы в хранилище повреждены: нужна проверка вручную (e2fsck $DEV)."; }
    mkdir -p "$MNT"; mount -o noatime "$DEV" "$MNT" || { cryptsetup close "$MAP"; die "Хранилище не подключилось."; }
  fi
  case "$PHASE" in
    switching) cmd_start vault migrate;;
    leaving) cmd_start vault leave;;
    copying) if parts && [ -s "$VAR/held" ]; then cmd_start vault resume; fi;;
    done)
      if parts; then
        if docker_here && { [ $shut = 1 ] || [ -s "$VAR/held" ]; }; then cmd_start vault resume; fi
      else bind_all || die "Папки из хранилища не подключились."
      if docker_here; then systemctl daemon-reload; systemctl reset-failed $UNITS 2>/dev/null; systemctl start --no-block containerd.service docker.socket docker.service; fi; fi
      # A copy missed while the storage was closed is made now.
      if [ -f "$UNITD/bastion-backup.timer" ] && [ -z "$(find "$VAR/backup.ok" -mmin -1560 2>/dev/null)" ]; then systemctl start --no-block bastion-backup.service; fi
      ;;
  esac
  return 0
}

# The chosen sites after the storage was closed: those this script stopped, and
# those Docker itself could not start (it remembers why).
do_resume() {
  wait_docker || die "Docker не отвечает."
  say "Запускаю сайты из хранилища"
  members > "$VAR/ours"; running | comm -12 - "$VAR/ours" > "$VAR/now"
  touch "$VAR/held"
  on_dirs | xargs -r docker inspect --type container --format '{{if and (not .State.Running) .State.Error (ne .HostConfig.RestartPolicy.Name "no")}}{{.Name}}{{end}}' 2>/dev/null | sed -n 's#^/##p' | sort -u - "$VAR/held" > "$VAR/held.tmp" && mv "$VAR/held.tmp" "$VAR/held"
  [ -s "$VAR/held" ] || { say "Готово: сайты уже работают"; return 0; }
  docker ps -a --format '{{.Names}}' | sort > "$VAR/all"
  sort -u "$VAR/held" "$VAR/now" | comm -12 - "$VAR/all" > "$VAR/before"
  revive || echo "-- Docker запустил не все контейнеры"
  # The rest of these sites ran all this time without their database.
  [ ! -s "$VAR/now" ] || xargs docker restart -t 10 < "$VAR/now" >/dev/null 2>&1
  wait_containers || say "Поднялись не все: $(tr '\n' ' ' < "$VAR/missing")"
  say "Готово: сайты работают"
}

# Locks the device. A container that sees the whole disk of the server keeps its
# own view of the storage even after it is unmounted here; restarting drops it.
lock_dev() {
  [ -e "$DEV" ] || return 0
  cryptsetup close "$MAP" 2>/dev/null && return 0
  no=$(cat "/sys/class/block/$(basename "$(readlink -f "$DEV")")/dev")
  grep -ls " $no " /proc/[0-9]*/mountinfo 2>/dev/null | cut -d/ -f3 | while read -r x; do grep -oE '[0-9a-f]{64}' "/proc/$x/cgroup" 2>/dev/null | head -n 1; done | sort -u | xargs -r docker restart -t 10 >/dev/null 2>&1
  n=0; until cryptsetup close "$MAP" 2>/dev/null; do n=$((n+1)); [ $n -gt 10 ] && return 1; sleep 1; done
}

cmd_close() {
  systemctl is-active --quiet bastion-vault-job && die "Сначала дождитесь конца работы с хранилищем."
  mounted "$MNT" || { [ ! -e "$DEV" ] || cryptsetup close "$MAP"; return 0; }
  systemctl stop bastion-backup.service bastion-backup-job.service 2>/dev/null
  if docker_here && [ "$PHASE" = done ]; then
    if parts; then halt || { revive >/dev/null; die "Сайты не остановились. Оставил хранилище открытым."; }
    else stop_docker || die "Docker не остановился."; fi
  fi
  sync
  if ! { { parts || unbind_all; } && umount "$MNT"; }; then
    who=$(fuser -vm "$MNT" 2>&1 | awk 'NR>2{print $NF}' | sort -u | head -n 5 | tr '\n' ' ')
    if [ "$PHASE" = done ] && { parts || bind_all; } && docker_here; then revive >/dev/null; fi
    die "Хранилище кем-то занято${who:+: $who}. Оставил его открытым."
  fi
  lock_dev || die "Хранилище отключено, но не закрылось."
}

cmd_grow() { # new size in GB
  getkey
  mounted "$MNT" || die "Сначала откройте хранилище."
  old=$(stat -c %s "$IMG"); new=$(($1 * 1073741824))
  [ $new -gt $old ] || die "Новый размер должен быть больше прежнего."
  [ "$(kb "$VAR")" -gt $(((new - old) / 1024 + 2097152)) ] || die "На диске не хватает места: оставьте хотя бы 2 ГБ про запас."
  check_key
  fallocate -l "$new" "$IMG" || { truncate -s "$old" "$IMG"; die "Не удалось занять место."; }
  losetup -c "$(cryptsetup status "$MAP" | awk '$1=="device:"{print $2}')" || die "Диск не увидел новый размер."
  printf '%s' "$KEY" | cryptsetup resize --key-file - "$MAP" || die "Шифрованный раздел не увеличился."
  resize2fs "$DEV" >/dev/null 2>&1 || die "Файловая система не увеличилась."
}

cmd_passwd() { # stdin: old, new
  getkey; OLD=$KEY; check_key; getkey
  printf '%s' "$KEY" | { exec 3<&0; printf '%s' "$OLD" | cryptsetup luksChangeKey --batch-mode --pbkdf argon2id --pbkdf-memory 262144 --iter-time 2000 --key-file - "$IMG" /dev/fd/3; } || die "Пароль не сменился, действует прежний."
}

do_purge() {
  [ "$PHASE" = done ] || die "Перенос ещё не закончен."
  for d in $DIRS; do inside "$d" || die "Хранилище закрыто: сначала откройте его и проверьте сайты."; done
  for d in $DIRS; do
    [ -d "$d$SUF" ] || continue
    grep -q " $d$SUF/" /proc/mounts && die "Старая копия $d ещё используется."
    say "Удаляю старую открытую копию $d"
    rm -rf --one-file-system "${d:?}${SUF:?}" || die "Не всё удалось удалить."
  done
  rm -f "${VAR:?}/missing"
  say "Отдаю освободившееся место диску, чтобы оно очистилось"
  fstrim -v "$(df -P "$VAR" | awk 'NR==2{print $6}')" 2>&1 || say "Этот диск не умеет очищать место сам"
  say "Готово"
}

do_leave() {
  up=0
  case "$PHASE" in
    leaving) ;;
    done)
      [ -n "$DIRS" ] || die "Возвращать нечего."
      for d in $DIRS; do inside "$d" || die "Сначала откройте хранилище."; done
      if ! parts && has docker && live_restore; then die "В Docker включён live-restore: контейнеры не остановятся вместе с ним."; fi
      running > "$VAR/before"
      need=0; for d in $DIRS; do a=$(du -xsk "$MNT/data$d" | cut -f1); b=0; [ -d "$d$SUF" ] && b=$(du -xsk "$d$SUF" | cut -f1); [ "$a" -gt "$b" ] && need=$((need + a - b)); done
      [ "$(kb /var/lib)" -gt $((need + 1048576)) ] || die "На диске не хватает места, чтобы вернуть данные."
      say "Копирую данные обратно. Сайты пока работают как обычно"
      for d in $DIRS; do mkdir -p "$d$SUF"; rsync -aHAXSx --numeric-ids --delete "$MNT/data$d/" "$d$SUF/" >/dev/null 2>&1; done
      if parts; then say "Останавливаю сайты из хранилища, остальные работают"; else say "Останавливаю Docker: сайты временно недоступны"; fi
      if docker_here; then halt || { revive; die "Не всё остановилось. Данные остались в хранилище."; }; fi
      say "Докопирую то, что изменилось за это время"
      for d in $DIRS; do
        rsync -aHAXSx --numeric-ids --delete "$MNT/data$d/" "$d$SUF/" || { revive; die "Копирование $d не удалось. Всё осталось в хранилище."; }
      done
      sync; phase leaving;;
    *) die "Возвращать нечего.";;
  esac
  if docker_here; then halt; fi
  switch_out || die "Папки не удалось вернуть на место: кто-то ими пользуется. Данные целы, нажмите «Продолжить»."
  unhold
  if has docker; then if parts; then say "Запускаю сайты"; else say "Запускаю Docker"; fi; revive && wait_containers && up=1; else up=1; fi
  DIRS=""; MODE=""; phase done
  # The copy in the storage goes only when everything works without it.
  if [ $up = 1 ] && mounted "$MNT"; then rm -rf --one-file-system "${MNT:?}/data"; mkdir -p "$MNT/data"; fi
  say "Готово: данные снова лежат на диске без шифрования"
}

cmd_destroy() {
  systemctl is-active --quiet bastion-vault-job && die "Сначала дождитесь конца работы с хранилищем."
  case "$PHASE" in done) [ -z "$DIRS" ] || die "В хранилище лежат рабочие данные: сначала верните их на место.";; switching|leaving) die "Перенос не закончен: сначала продолжите его.";; esac
  if parts && [ -s "$VAR/held" ]; then revive >/dev/null; fi
  cmd_backup_off
  umount "$MNT" 2>/dev/null; mounted "$MNT" && die "Хранилище кем-то занято."
  lock_dev || die "Хранилище не закрылось."
  [ -f "$IMG" ] && cryptsetup erase --batch-mode "$IMG" 2>/dev/null
  rm -f "${IMG:?}" "${CONF:?}"
  for f in expect_kb missing before after held on all ours now refused err vault.state vault.log; do rm -f "${VAR:?}/${f:?}"; done
  rmdir "${MNT:?}" 2>/dev/null
  return 0
}

# ---------------------------------------------------------------- swap

crypted() { b=$(readlink -f "$1"); case "$(cat "/sys/block/${b##*/}/dm/uuid" 2>/dev/null)" in CRYPT-*) return 0;; esac; return 1; }
# path, size KB, used KB, 1 if encrypted. Compressed memory (zram) never
# reaches the disk and is left out.
swap_list() {
  awk 'NR>1{print $1,$3,$4}' /proc/swaps | while read -r p s u; do
    case "$p" in /dev/zram*) continue;; esac
    e=0; x=$p; [ -f "$p" ] && x=$(df -P "$p" | awk 'NR==2{print $1}')
    crypted "$x" && e=1
    echo "$p $s $u $e"
  done
}
# A name that means the same disk after a reboot.
stable() {
  [ -f "$1" ] && { echo "$1"; return; }
  b=$(readlink -f "$1"); n=$(cat "/sys/block/${b##*/}/dm/name" 2>/dev/null); [ -n "$n" ] && { echo "/dev/mapper/$n"; return; }
  for l in /dev/disk/by-partuuid/*; do [ "$(readlink -f "$l")" = "$b" ] && { echo "$l"; return; }; done
}
cmd_swap() { # encrypt | off | restore
  mkdir -p "$ETC"
  if [ "$1" = restore ]; then
    [ -s "$SWAPS" ] || die "Возвращать нечего."
    if [ -f "$UNITD/bastion-swap.service" ]; then
      systemctl disable --now bastion-swap.service >/dev/null 2>&1
      for m in /dev/mapper/bastion-swap*; do [ -e "$m" ] && { systemctl enable bastion-swap.service >/dev/null 2>&1; die "Памяти не хватает, чтобы сейчас отключить подкачку. Освободите память и попробуйте снова."; }; done
      rm -f "${UNITD:?}/bastion-swap.service"; systemctl daemon-reload
    fi
    while read -r p u; do [ -e "$p" ] || continue; mkswap ${u:+-U "$u"} "$p" >/dev/null && swapon "$p"; done < "$SWAPS"
    sed -i 's/^#bastion-swap# //' /etc/fstab; systemctl daemon-reload
    rm -f "${SWAPS:?}"; return 0
  fi
  [ -s "$SWAPS" ] && die "Подкачка уже защищена. Сначала верните её как было."
  L=$(swap_list | awk '$4==0'); [ -n "$L" ] || die "Открытой подкачки на сервере нет."
  [ "$1" = encrypt ] && { has cryptsetup || install_pkgs cryptsetup-bin cryptsetup; }
  used=$(echo "$L" | awk '{s+=$3} END{print s}'); av=$(awk '/^MemAvailable/{print $2}' /proc/meminfo)
  [ "$av" -gt $((used + 131072)) ] || die "Сейчас памяти не хватает, чтобы обойтись без подкачки. Освободите память и попробуйте снова."
  : > "$SWAPS.tmp"
  echo "$L" | while read -r p s u e; do
    x=$(stable "$p"); [ -n "$x" ] || { echo "!! Не могу надёжно запомнить раздел $p." >&2; exit 1; }
    echo "$x $(blkid -p -s UUID -o value "$p" 2>/dev/null)" >> "$SWAPS.tmp"
  done || { rm -f "${SWAPS:?}.tmp"; exit 1; }
  echo "$L" | while read -r p s u e; do swapoff "$p" || exit 1; done || { swapon -a; rm -f "${SWAPS:?}.tmp"; die "Подкачку не удалось отключить."; }
  mv "$SWAPS.tmp" "$SWAPS"
  cp -p /etc/fstab /etc/fstab.bastion-bak
  awk '$1!~/^#/ && $3=="swap"{print "#bastion-swap# " $0; next} {print}' /etc/fstab.bastion-bak > "$ETC/fstab.new" && [ -s "$ETC/fstab.new" ] && cat "$ETC/fstab.new" > /etc/fstab
  rm -f "${ETC:?}/fstab.new"
  systemctl daemon-reload
  # Overwrite what memory left there. /proc/swaps counts one page less.
  echo "$L" | while read -r p s u e; do dd if=/dev/zero of="$p" bs=1024k count=$(((s + 1023) / 1024)) conv=notrunc,fsync 2>/dev/null; done
  [ "$1" = off ] && return 0
  cat > "$UNITD/bastion-swap.service" <<U
[Unit]
Description=Bastion: swap encrypted with a new random key on every start
After=local-fs.target
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh $SELF swap-on
ExecStop=/bin/sh $SELF swap-off
[Install]
WantedBy=multi-user.target
U
  chmod 644 "$UNITD/bastion-swap.service"
  systemctl daemon-reload
  systemctl enable --now bastion-swap.service >/dev/null 2>&1 || { journalctl -u bastion-swap -n 5 --no-pager -o cat >&2; ( cmd_swap restore ); die "Шифрованная подкачка не включилась. Вернул как было."; }
}
cmd_swap_on() {
  n=0
  while read -r p u; do
    n=$((n+1)); [ -e "$p" ] || continue
    [ -e "/dev/mapper/bastion-swap$n" ] || cryptsetup open --type plain --cipher aes-xts-plain64 --key-size 512 --key-file /dev/urandom "$p" "bastion-swap$n" || exit 1
    mkswap "/dev/mapper/bastion-swap$n" >/dev/null && swapon "/dev/mapper/bastion-swap$n" || exit 1
  done < "$SWAPS"
}
cmd_swap_off() {
  for m in /dev/mapper/bastion-swap*; do [ -e "$m" ] || continue; swapoff "$m" 2>/dev/null; cryptsetup close "${m##*/}"; done
}

# ---------------------------------------------------------------- copies elsewhere

SSHKEY=$KEEP/backup_key
R() {
  set -a; . "$KEEP/restic.env"; set +a
  export RESTIC_CACHE_DIR="$KEEP/cache"
  if [ -n "$SFTP_CMD" ]; then restic -o "sftp.command=$SFTP_CMD" "$@"; else restic "$@"; fi
}
q() { printf '%s' "$1" | sed "s/'/'\\\\''/g; 1s/^/'/; \$s/\$/'/"; }

cmd_backup_key() {
  mounted "$MNT" || die "Сначала откройте хранилище: ключи от копий лежат в нём."
  mkdir -p "$KEEP"
  [ -f "$SSHKEY" ] || ssh-keygen -q -t ed25519 -N "" -C "bastion-backup" -f "$SSHKEY" </dev/null || die "Ключ не создался."
  cat "$SSHKEY.pub"
}

# stdin: kind, password, time, then s3: url, key, secret, region | sftp: host, port, user, path
cmd_backup_set() {
  mounted "$MNT" || die "Сначала откройте хранилище: пароли от копий лежат в нём."
  IFS= read -r kind; IFS= read -r pass; IFS= read -r at
  IFS= read -r a; IFS= read -r b; IFS= read -r c; IFS= read -r d
  [ -n "$pass" ] || die "Нужен пароль для копий."
  has restic || install_pkgs restic restic
  mkdir -p "$KEEP"; [ -f "$KEEP/restic.env" ] && cp -p "$KEEP/restic.env" "$KEEP/restic.env.old"
  case "$kind" in
    s3) { echo "RESTIC_REPOSITORY=$(q "s3:$a")"; echo "AWS_ACCESS_KEY_ID=$(q "$b")"; echo "AWS_SECRET_ACCESS_KEY=$(q "$c")"; [ -z "$d" ] || echo "AWS_DEFAULT_REGION=$(q "$d")"; echo "SFTP_CMD="; } > "$KEEP/restic.env"; where=$a;;
    sftp) [ -f "$SSHKEY" ] || die "Сначала создайте ключ для копий."
      { echo "RESTIC_REPOSITORY=$(q "sftp:$c@$a:$d")"; echo "SFTP_CMD=$(q "ssh -i $SSHKEY -p $b -o BatchMode=yes -o ConnectTimeout=20 -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=$KEEP/known_hosts $c@$a -s sftp")"; } > "$KEEP/restic.env"; where="$c@$a:$d";;
    *) die "Неизвестный вид места для копий.";;
  esac
  echo "RESTIC_PASSWORD=$(q "$pass")" >> "$KEEP/restic.env"
  fail() { rm -f "${KEEP:?}/restic.env"; [ ! -f "$KEEP/restic.env.old" ] || mv "$KEEP/restic.env.old" "$KEEP/restic.env"; die "$1"; }
  if ! e=$(timeout 60 /bin/sh "$SELF" restic cat config 2>&1 </dev/null); then
    case "$e" in *"wrong password"*) fail "Там уже есть копии, и пароль к ним другой.";; esac
    e=$(timeout 60 /bin/sh "$SELF" restic init 2>&1 </dev/null) || fail "Место для копий не отвечает: $(echo "$e" | grep -v '^ *$' | tail -n 1)"
  fi
  rm -f "${KEEP:?}/restic.env.old"
  printf '%s\n' "$where" > "$ETC/backup.where"
  cat > "$UNITD/bastion-backup.service" <<U
[Unit]
Description=Bastion: encrypted copy to another place
ConditionPathIsMountPoint=$MNT
After=network-online.target
Wants=network-online.target
[Service]
Type=oneshot
Nice=15
IOSchedulingClass=idle
ExecStart=/bin/sh $SELF job backup backup
U
  cat > "$UNITD/bastion-backup.timer" <<U
[Unit]
Description=Bastion: encrypted copy every day
[Timer]
OnCalendar=*-*-* $at
RandomizedDelaySec=10m
Persistent=true
[Install]
WantedBy=timers.target
U
  chmod 644 "$UNITD/bastion-backup.service" "$UNITD/bastion-backup.timer"
  rm -f "${VAR:?}/backup.ok"
  systemctl daemon-reload; systemctl enable --now bastion-backup.timer >/dev/null 2>&1 || die "Расписание копий не включилось."
}
cmd_backup_now() {
  mounted "$MNT" || die "Сначала откройте хранилище."
  [ "$(systemctl show -p ActiveState --value bastion-backup.service)" != activating ] || die "Копия уже делается."
  state backup "running backup"; : > "$VAR/backup.log"
  systemctl start --no-block bastion-backup.service || die "Копирование не запустилось."
}
cmd_backup_off() {
  systemctl disable --now bastion-backup.timer >/dev/null 2>&1; systemctl stop bastion-backup.service bastion-backup-job.service 2>/dev/null
  rm -f "${UNITD:?}/bastion-backup.service" "${UNITD:?}/bastion-backup.timer" "${ETC:?}/backup.where"
  for f in backup.ok backup.state backup.log; do rm -f "${VAR:?}/${f:?}"; done
  if mounted "$MNT"; then rm -f "${KEEP:?}/restic.env"; rm -rf "${KEEP:?}/cache" "${KEEP:?}/dumps"; fi
  systemctl daemon-reload; return 0
}

# Databases are copied through their own dump tools: a copy of files that are
# being written may not start.
dump_dbs() {
  D=$KEEP/dumps; rm -rf "${KEEP:?}/dumps"; mkdir -p "$D"
  has docker || return 0
  docker ps --format '{{.Names}} {{.Image}}' | while read -r n i; do
    case "$i" in
      *exporter*|*express*|*adminer*|*pgadmin*|*pgbouncer*) continue;;
      *postgres*|*postgis*|*pgvector*|*timescale*) c='PGPASSWORD="$POSTGRES_PASSWORD" pg_dumpall -U "${POSTGRES_USER:-postgres}"';;
      *mariadb*|*mysql*|*percona*) c='x=$(command -v mariadb-dump || command -v mysqldump); MYSQL_PWD="${MARIADB_ROOT_PASSWORD:-$MYSQL_ROOT_PASSWORD}" "$x" -uroot --all-databases --single-transaction --routines --events';;
      *mongo*) c='if [ -n "$MONGO_INITDB_ROOT_USERNAME" ]; then mongodump --quiet --archive -u "$MONGO_INITDB_ROOT_USERNAME" -p "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin; else mongodump --quiet --archive; fi';;
      *) continue;;
    esac
    if timeout 1800 docker exec "$n" sh -c "$c" > "$D/$n.part" 2> "$D/err" < /dev/null && [ -s "$D/$n.part" ]; then mv "$D/$n.part" "$D/$n.dump"; echo "   слепок базы $n готов"
    else rm -f "${D:?}/${n:?}.part"; echo "-- База $n: слепок не сделан, скопированы только её файлы ($(tail -n 1 "$D/err"))"; fi
  done
  rm -f "${D:?}/err"
}
do_backup() {
  mounted "$MNT" || die "Хранилище закрыто."
  [ -f "$KEEP/restic.env" ] || die "Копии не настроены."
  say "Снимаю слепки баз данных"; dump_dbs
  say "Шифрую и отправляю"
  set -- "$MNT/files" "$KEEP/dumps"
  r=$(docker_root); [ -n "$r" ] && [ -d "$r/volumes" ] && set -- "$@" "$r/volumes"
  [ -d /data/coolify ] && set -- "$@" /data/coolify
  # Folders of single sites: a link would be copied as a link.
  if parts; then set -- "$@" "$MNT/data"; else for d in $DIRS; do case "$d" in "$r"|/var/lib/containerd|/data/coolify) ;; *) set -- "$@" "$d";; esac; done; fi
  R unlock >/dev/null 2>&1
  R backup --quiet --tag bastion --host "$(hostname)" "$@"; rc=$?
  [ $rc = 0 ] || [ $rc = 3 ] || die "Копия не отправлена."
  [ $rc = 3 ] && echo "-- Часть файлов прочитать не удалось"
  say "Убираю старые копии"
  R forget --quiet --tag bastion --host "$(hostname)" --group-by host --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --prune >/dev/null || echo "-- Старые копии убрать не удалось"
  if [ ! -f "$VAR/backup.ok" ] || [ "$(date +%u)" = 7 ]; then say "Проверяю, что копии целы"; R check --quiet || die "Копия отправлена, но проверка нашла ошибки."; fi
  date +%s > "$VAR/backup.ok"
  say "Готово"
}
cmd_backup_list() { mounted "$MNT" || die "Сначала откройте хранилище."; timeout 100 /bin/sh "$SELF" restic snapshots --json --tag bastion --no-lock || die "Место для копий не отвечает."; }
do_fetch() { # snapshot id
  mounted "$MNT" || die "Хранилище закрыто."
  say "Узнаю размер копии"
  n=$(R stats --json --no-lock --mode restore-size "$1" | sed -n 's/.*"total_size":\([0-9]*\).*/\1/p'); [ -n "$n" ] || die "Копия не найдена."
  [ $((n / 1024 + 1048576)) -lt "$(kb "$MNT")" ] || die "В хранилище не хватает места: нужно $((n / 1073741824 + 2)) ГБ. Увеличьте его."
  t=$MNT/restored/$1; mkdir -p "$t"
  say "Скачиваю и расшифровываю"
  R restore "$1" --target "$t" --no-lock || die "Копия восстановлена не полностью."
  say "Готово: файлы лежат в $t"
}

# ---------------------------------------------------------------- better kept elsewhere

cmd_personal() {
  T=""; has timeout && T="timeout 60"
  P=""; for d in /root /home /srv /opt /var/www /data /var/lib/docker/volumes /mnt /media "$MNT/files"; do [ -d "$d" ] && P="$P $d"; done
  $T find $P -xdev \( -name node_modules -o -name .git -o -name .cache \) -prune -o -type f \( \
    -iname 'wallet.dat' -o -iname '*.wallet' -o -name 'UTC--20*' -o -path '*/.electrum/wallets/*' -o -path '*/.config/solana/id.json' \
    -o -iname '*.kdbx' -o -iname '*.kdb' -o -iname '*.1pif' -o -iname 'bitwarden*export*' \
    -o -iname 'password*.txt' -o -iname 'passwords*.*sv' -o -name 'парол*' -o -name 'Парол*' -o -iname 'seed*phrase*' -o -iname 'mnemonic*.txt' -o -iname '*recovery*phrase*' \
    -o -name '*паспорт*' -o -name '*Паспорт*' -o -iname '*passport*.pdf' -o -iname '*passport*.jp*g' -o -name '*СНИЛС*' -o -name '*снилс*' \
    -o -path '*/.aws/credentials' -o -path '*/.gnupg/private-keys-v1.d/*' \) -print 2>/dev/null | head -n 200 | while IFS= read -r f; do
    case "$f" in
      *.aws/*) k=cloud;; *.gnupg/*) k=gpg;;
      *[Pp]assport*|*аспорт*|*нилс*|*НИЛС*) k=document;;
      *[Ww]allet*|*UTC--*|*solana*|*[Ss]eed*|*[Mm]nemonic*|*hrase*) k=wallet;;
      *) k=password;;
    esac
    printf '%s\t%s\n' "$k" "$f"
  done
  # Keys to other servers that open without a password.
  for f in /root/.ssh/* /home/*/.ssh/*; do
    [ -f "$f" ] && head -n 1 "$f" 2>/dev/null | grep -q 'PRIVATE KEY' || continue
    ssh-keygen -y -P "" -f "$f" >/dev/null 2>&1 < /dev/null && printf 'sshkey\t%s\n' "$f"
  done
  return 0
}

cmd_status() {
  [ -f "$IMG" ] || { echo "Хранилища нет."; return; }
  if mounted "$MNT"; then echo "Хранилище открыто."; df -h "$MNT"; else echo "Хранилище закрыто: bastion-vault open"; fi
}

[ "$(id -u)" = 0 ] || die "Нужны права root."
c=$1; [ $# -gt 0 ] && shift
case "$c" in
  info|jobs|setup|start|job|open|close|grow|passwd|destroy|swap|personal|status) "cmd_$c" "$@";;
  setup-parts) cmd_setup_parts "$@";;
  swap-on) cmd_swap_on;; swap-off) cmd_swap_off;;
  backup-key) cmd_backup_key;; backup-set) cmd_backup_set;; backup-now) cmd_backup_now;; backup-off) cmd_backup_off;; backup-list) cmd_backup_list;;
  restic) R "$@";;
  *) echo "bastion-vault open | close | status" >&2; exit 64;;
esac
