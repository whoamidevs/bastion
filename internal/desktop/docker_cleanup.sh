# Bastion: Docker cleanup.
# Go puts the call (scan, or clean with its lists) after these functions, so
# the shell has read everything before the first command runs.
export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
LOCK=/run/bastion-docker-clean
SHA='sha256:[0-9a-f]\{64\}'
sec() { printf '@@@ %s\n' "$1"; }
die() { echo "!! $*" >&2; exit 1; }
fail() { printf 'fail=%s\n' "$*"; }
# What was deleted is counted piece by piece: the free space on the disk also
# moves with everything else the server is writing meanwhile.
freed() { echo "freed=$1"; }
kb() { du -sk "$1" 2>/dev/null | cut -f1; }
last() { grep -v -e '^$' -e "^Run 'docker" -e "^See 'docker" "$1" | tail -n 1 | cut -c1-300; }

busy() { [ -s $LOCK ] && kill -0 "$(cat $LOCK)" 2>/dev/null; }

# registry_of <container>: sets ROOT (where the images lie on this disk) and
# CFG when the container is a Docker registry that keeps them in a folder.
registry_of() {
  ROOT=""
  # Swarm would start another copy as soon as this one stops.
  [ -z "$(docker inspect --type container --format '{{index .Config.Labels "com.docker.swarm.service.name"}}' "$1" 2>/dev/null)" ] || return 1
  CFG=$(docker inspect --type container --format '{{json .Config.Cmd}}' "$1" 2>/dev/null | grep -o '/etc/[a-z/]*/config\.ya\{0,1\}ml' | head -n 1)
  case "$CFG" in */registry/*|*/distribution/*) ;; *) return 1;; esac
  for m in $(docker inspect --type container --format '{{range .Mounts}}{{println .Source}}{{end}}' "$1"); do
    [ -d "$m/docker/registry/v2/repositories" ] && { ROOT="$m/docker/registry/v2"; return 0; }
  done
  return 1
}

# Digests of every image that has a container, running or not.
used_digests() {
  docker ps -aq --no-trunc | xargs -r docker inspect --type container --format '{{.Image}}' 2>/dev/null | sort -u |
    while read -r i; do echo "$i"; docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$i" 2>/dev/null; done |
    grep -o "$SHA" | sort -u
}

# Digests on stdin -> the files that hold them, from inside ROOT.
blob_files() { sed -n 's#^sha256:\(..\)\(.*\)$#blobs/sha256/\1/\1\2/data#p' | while read -r f; do [ -f "$f" ] && echo "$f"; done; }

scan() {
  busy && sec busy
  # The size report names an image by one tag only; the others come from here.
  sec names
  docker images --no-trunc --format '{{.ID}}	{{.Repository}}:{{.Tag}}' 2>/dev/null
  sec images
  docker system df -v --format '{{range .Images}}{{.ID}}	{{.Repository}}	{{.Tag}}	{{.UniqueSize}}	{{.Containers}}	{{.CreatedSince}}{{println}}{{end}}' 2>/dev/null || echo "!!"
  sec cache
  docker system df --format '{{.Type}}	{{.Reclaimable}}' 2>/dev/null | sed -n 's/^Build Cache	//p'
  sec usednames
  docker ps -aq --no-trunc | xargs -r docker inspect --type container --format '{{.Config.Image}}' 2>/dev/null | sort -u
  sec useddigests
  used_digests
  for c in $(docker ps --format '{{.Names}}'); do
    registry_of "$c" || continue
    ( cd "$ROOT" || exit 0
      sec "registry $c"
      sec tags
      find repositories -path '*/_manifests/tags/*/current/link' -exec stat -c '%Y %n' {} +
      sec links
      find repositories -path '*/_manifests/tags/*/current/link' -exec grep -H "$SHA" {} +
      sec revisions
      find repositories -path '*/_manifests/revisions/sha256/*/link'
      sec refs
      # Digests are cut to 16 characters: these lists travel over Tor too.
      find repositories -path '*/_manifests/revisions/sha256/*/link' | sed 's#.*/sha256/\([0-9a-f]*\)/link$#sha256:\1#' | sort -u | blob_files |
        xargs -r grep -oH "$SHA" | sed 's#^blobs/sha256/../\(.\{16\}\)[0-9a-f]*/data:sha256:\(.\{16\}\).*#\1 \2#' | sort -u
      sec blobs
      [ -d blobs/sha256 ] && find blobs/sha256 -name data -exec stat -c '%s %n' {} + | sed 's#^\([0-9]*\) .*/\([0-9a-f]\{16\}\)[0-9a-f]*/data$#\1 \2#'
    )
  done
  sec end
}

# drop_untagged <repository>: forgets every image no tag leads to. A tag often
# points at an index, and the images inside it have no tags of their own; the
# registry's own --delete-untagged deletes those and breaks the kept versions.
drop_untagged() (
  cd "$ROOT/repositories/$1/_manifests/revisions/sha256" || exit 1
  # A list cut short by a full disk would delete parts of the kept versions,
  # so every one of them has to be written whole.
  ls | sort > "$TMP/all" || exit 1
  cd "$ROOT" || exit 1
  { find "repositories/$1/_manifests/tags" -path '*/current/link' -exec grep -ho "$SHA" {} +; cat "$TMP/used"; } | cut -d: -f2 | sort -u | comm -12 - "$TMP/all" > "$TMP/next" || exit 1
  [ -s "$TMP/next" ] || exit 1
  : > "$TMP/keep"
  while [ -s "$TMP/next" ]; do
    sort -u "$TMP/keep" "$TMP/next" > "$TMP/keep2" && mv "$TMP/keep2" "$TMP/keep" || exit 1
    sed 's/^/sha256:/' "$TMP/next" | blob_files | xargs -r grep -oh "$SHA" | cut -d: -f2 | sort -u | comm -12 - "$TMP/all" | comm -23 - "$TMP/keep" > "$TMP/next2" || exit 1
    mv "$TMP/next2" "$TMP/next" || exit 1
  done
  comm -23 "$TMP/all" "$TMP/keep" | while read -r x; do
    [ ${#x} = 64 ] && rm -rf "${ROOT:?}/repositories/${1:?}/_manifests/revisions/sha256/${x:?}"
  done
)

# The first repository with a version whose description is lost or empty. The
# registry's collector says nothing about it and deletes the version's layers.
damaged() (
  cd "$ROOT" || exit
  find repositories -path '*/_manifests/revisions/sha256/*/link' | while read -r f; do
    d=${f%/link}; d=${d##*/}
    [ -s "blobs/sha256/$(printf %.2s "$d")/$d/data" ] || { f=${f#repositories/}; echo "${f%%/_manifests/*}"; break; }
  done
)

# collect: lets the registry delete the layers nothing refers to any more.
collect() {
  bad=$(damaged)
  [ -z "$bad" ] || { fail "Место не освобождено: в хранилище образов повреждена одна из версий $bad, и сборщик удалил бы остальные её части. Загрузите её заново или оставьте меньше версий."; return; }
  docker run --rm --network none --volumes-from "$c" --env-file "$TMP/env" ${usr:+--user "$usr"} --entrypoint registry "$img" garbage-collect "$CFG" >"$TMP/gc" 2>&1
  code=$?
  if [ $code = 125 ]; then
    # Not a byte left on the disk for one more container. The registry's own
    # needs none; it is stopped again below, to forget the deleted layers.
    start_registry
    docker exec "$c" registry garbage-collect "$CFG" >"$TMP/gc" 2>&1; code=$?
    STOPPED=$c; docker stop -t 30 "$c" >/dev/null 2>&1
  fi
  [ $code = 0 ] || fail "Версии убраны из списка, но место не освободилось: $(last "$TMP/gc")"
}

# registry <container> <repositories> <repository:tag ...>
registry() {
  c=$1
  registry_of "$c" || { fail "Хранилище образов $c не найдено."; return; }
  docker ps --format '{{.Image}}' | grep -q coolify-helper && { fail "Coolify сейчас собирает сайт, поэтому хранилище образов не тронуто. Повторите, когда сборка закончится."; return; }
  img=$(docker inspect --type container --format '{{.Image}}' "$c")
  usr=$(docker inspect --type container --format '{{.Config.User}}' "$c")
  docker inspect --type container --format '{{range .Config.Env}}{{println .}}{{end}}' "$c" | grep '^REGISTRY_' > "$TMP/env"
  # Never empty: the registry's own image is in use.
  used_digests > "$TMP/used" && [ -s "$TMP/used" ] || { fail "Не удалось узнать, какие образы используются, поэтому хранилище образов не тронуто."; return; }
  # Stopped for the whole time: a push in the middle would lose its layers, and
  # a running registry goes on believing that deleted layers are still there.
  STOPPED=$c
  if docker stop -t 30 "$c" >/dev/null 2>"$TMP/err"; then
    was=$(kb "$ROOT")
    for t in $3; do
      r=${t%:*}; g=${t##*:}
      rm -rf "${ROOT:?}/repositories/${r:?}/_manifests/tags/${g:?}"
    done
    for r in $2; do drop_untagged "$r" || fail "Не удалось разобрать версии $r."; done
    collect
    now=$(kb "$ROOT"); [ "${was:-0}" -gt "${now:-0}" ] && [ -n "$now" ] && freed $(((was - now) * 1024))
  else
    fail "Хранилище образов не остановилось: $(last "$TMP/err")"
  fi
  start_registry
}

start_registry() {
  [ -n "$STOPPED" ] || return 0
  for i in 1 2 3; do
    docker start "$STOPPED" >/dev/null 2>"$TMP/err" && { STOPPED=""; return 0; }
    sleep 2
  done
  fail "Хранилище образов $STOPPED не запустилось, запустите его вручную: $(last "$TMP/err")"
  STOPPED=""
}

clean_begin() {
  # Finishes on its own even if the connection to Bastion is lost.
  trap '' HUP PIPE
  docker info >/dev/null 2>&1 || die "Docker не отвечает."
  systemctl is-active --quiet bastion-vault-job 2>/dev/null && die "Сейчас идёт перенос данных в зашифрованное хранилище. Очистите место, когда он закончится."
  # In memory: the disk may be full, that is what the cleanup is for.
  TMP=$(mktemp -d /run/bastion-clean.XXXXXX 2>/dev/null || mktemp -d) || die "Не удалось создать временную папку: возможно, на диске совсем нет места."
  if busy; then rm -rf "${TMP:?}"; die "Очистка уже идёт. Подождите, пока она закончится."; fi
  echo $$ > $LOCK
  STOPPED=""
  trap 'start_registry; rm -rf "${TMP:?}"; rm -f $LOCK' EXIT
  trap 'exit 1' INT TERM
}

# clean_image <bytes> <tag ...>: the bytes are free once every tag is gone.
clean_image() {
  n=$1; shift
  for x in "$@"; do docker rmi "$x" >/dev/null 2>"$TMP/err" || { fail "$x: $(last "$TMP/err")"; n=0; }; done
  freed "$n"
}
clean_cache() {
  if docker builder prune -af >"$TMP/out" 2>"$TMP/err"; then echo "freed_cache=$(sed -n 's/^Total.*:[[:space:]]*//p' "$TMP/out" | tail -n 1)"
  else fail "Кеш сборки: $(last "$TMP/err")"; fi
}
