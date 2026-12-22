#!/usr/bin/env bash
# Runs crypt.sh for real with single sites in the storage: moves them, closes,
# restarts Docker, deploys, breaks things halfway, moves back. It rearranges the
# whole machine, so only a throwaway CI runner may run it.
#   sudo --preserve-env=GITHUB_ACTIONS bash internal/desktop/testdata/crypt-sites-live.sh life|trouble
set -uo pipefail
[ "${GITHUB_ACTIONS:-}" = true ] || { echo 'only for a throwaway CI machine'; exit 1; }
S=/usr/local/sbin/bastion-vault
install -m 755 "$(dirname "$0")/../crypt.sh" $S
bad=0
ok() { echo "PASS $1"; }
no() { echo "FAIL $1"; bad=$((bad+1)); }
t() { local n=$1; shift; if "$@" >/tmp/out 2>&1; then ok "$n"; else no "$n"; tail -n 15 /tmp/out; fi; }
not() { ! "$@"; }
v() { sh $S "$@"; }
job() { # wait for background work, expect a state
  for _ in $(seq 200); do s=$(v jobs | sed -n "s/^job=vault //p"); case "$s" in running*) sleep 1;; *) break;; esac; done
  v jobs | grep "^log=vault" | tail -n 14
  [ "${s%% *}" = "$1" ] && ok "$2" || no "$2 (state: $s)"
}
up() { for c in "$@"; do [ "$(docker inspect -f '{{.State.Running}}' "$c" 2>/dev/null)" = true ] || { echo "$c is down: $(docker inspect -f '{{.State.Error}}' "$c")"; return 1; }; done; }
down() { for c in "$@"; do [ "$(docker inspect -f '{{.State.Running}}' "$c" 2>/dev/null)" = false ] || { echo "$c runs"; return 1; }; done; }
soon() { for _ in $(seq 40); do "$@" >/dev/null 2>&1 && return 0; sleep 0.5; done; "$@"; }
rows() { n=$(docker exec shop-db psql -U postgres -tAc 'select count(*) from t'); [ "$n" = "$1" ] || { echo "rows: $n, wanted $1"; return 1; }; }
pgup() { soon docker exec shop-db pg_isready -q -U postgres && sleep 1 && docker exec shop-db pg_isready -q -U postgres; }
born() { docker inspect -f '{{.State.StartedAt}}' web; }
P='first pass-word 1'
F=/opt/forum/data; M=/opt/mnt/data

echo "### containers"
mkdir -p $F $M /opt/shop /opt/out/data; echo SECRET-FORUM > $F/pub.txt; echo SECRET-MNT > $M/f; chmod 755 /opt/forum $F; chmod 644 $F/pub.txt; chown 1234:1234 $F/pub.txt
cat > /opt/shop/compose.yaml <<'Y'
name: shop
services:
  db: { image: 'postgres:16-alpine', container_name: shop-db, restart: unless-stopped, environment: { POSTGRES_PASSWORD: x }, volumes: ['pg:/var/lib/postgresql/data'] }
  bot: { image: 'alpine:3.22', container_name: shop-bot, restart: unless-stopped, command: 'sleep 1000000' }
volumes: { pg: }
Y
{ docker pull -q postgres:16-alpine & docker pull -q alpine:3.22 & docker pull -q nginx:alpine & wait; } >/dev/null
(cd /opt/shop && docker compose up -d 2>&1 | tail -n 2)
docker run -q -d --name forum --restart always -v $F:/data alpine:3.22 sh -c 'date >> /data/starts; sleep 1000000' >/dev/null
docker run -q -d --name mnt --restart unless-stopped --mount type=bind,src=$M,dst=/data alpine:3.22 sleep 1000000 >/dev/null
docker run -q -d --name forum-old --restart unless-stopped -v $F:/data alpine:3.22 sleep 1000000 >/dev/null; docker stop -t 1 forum-old >/dev/null
docker run -q -d --name web --restart always -p 8088:80 -v webdata:/data nginx:alpine >/dev/null
docker run -q -d --name eye --restart unless-stopped -v /:/host:ro alpine:3.22 sleep 1000000 >/dev/null
pgup; docker exec shop-db psql -U postgres -qc 'create table t(x int); insert into t select generate_series(1,1000)'
D=$(docker volume inspect -f '{{.Mountpoint}}' shop_pg)
own0=$(stat -c '%u:%g %a' $F/pub.txt $D $D/PG_VERSION)
finish() { echo; [ $bad = 0 ] && echo "ALL PASS" || echo "$bad FAILED"; exit $bad; }
web0=$(born); dock0=$(systemctl show -p ActiveEnterTimestampMonotonic docker)

life() {
echo "### info"; v info | grep -E '^(data|mode|state)='
t "folders of the sites are listed" test "$(v info | grep -cE "^data=($D|$F|$M)"$'\t'"[0-9]+"$'\t$')" = 3
t "nothing of the system is offered" not grep -E '^data=/(etc|usr|proc|sys|run|)?(/|'$'\t'')' <(v info)

echo "### create"
t "refuses a system folder" not v setup-parts 3 /etc/ssh <<< "$P"
t "refuses nested folders" not v setup-parts 3 $F /opt/forum <<< "$P"
t "nothing left behind" test ! -e /var/lib/bastion-vault/vault.img
t "setup" v setup-parts 3 "$D" $F $M <<< "$P"
( n=0; while [ ! -e /tmp/stop ]; do curl -sf -m 2 -o /dev/null localhost:8088 || n=$((n+1)); sleep 0.1; done; echo $n > /tmp/missed ) & watcher=$!
t "start moving" v start vault migrate; job ok "moved"
touch /tmp/stop; wait $watcher; t "the other site answered all the time" test "$(cat /tmp/missed)" = 0
t "the other site was not restarted" test "$web0" = "$(born)"
t "docker was not restarted" test "$dock0" = "$(systemctl show -p ActiveEnterTimestampMonotonic docker)"
t "the folders are links now" test -L "$D" -a -L $F -a -L $M
t "sites run" up shop-db shop-bot forum mnt
t "what was stopped stays stopped" down forum-old
pgup; t "database intact" rows 1000
t "owners and rights kept" test "$own0" = "$(stat -L -c '%u:%g %a' $F/pub.txt $D $D/PG_VERSION)"
t "programs that are not root still read" sudo -u nobody cat $F/pub.txt
t "purge" v start vault purge; job ok "old copy deleted"
t "no old copies" test -z "$(ls -d $D.* $F.* $M.* 2>/dev/null)"
sync; t "nothing readable outside the storage" not grep -rqs SECRET- /opt/forum /opt/mnt /opt/shop /var/lib/docker/volumes

echo "### close with somebody watching the whole disk"
docker restart -t 1 eye >/dev/null; t "it sees the storage" docker exec eye test -d /host/srv/bastion-vault/data
t "close" v close
t "device closed" test ! -e /dev/mapper/bastion-vault
t "the watcher works on" soon up eye
t "chosen sites are down" down shop-db shop-bot forum mnt
t "the other site is up and was not touched" test "$web0" = "$(born)"

echo "### Docker restarts while closed"
systemctl restart docker; soon up web
t "the other site is up" up web eye
sleep 3; t "chosen sites are not" down shop-db forum mnt
t "docker refuses to start them" not docker start shop-db
(cd /opt/shop && docker compose up -d --force-recreate) >/tmp/deploy 2>&1; t "a deploy fails too" test $? != 0
t "a container on a closed folder fails" not docker run --rm -v $F:/data alpine:3.22 true
t "no new empty life anywhere" test -z "$(ls -A /srv/bastion-vault)"
t "links are in place" test -L "$D" -a -L $F -a -L $M
v open <<< "wrong password 9"; [ $? = 2 ] && ok "wrong password says so" || no "wrong password says so"
t "open" v open <<< "$P"; job ok "sites started"
# Compose itself removes the old bot when a deploy fails; the next one brings it back.
(cd /opt/shop && docker compose down && docker compose up -d) 2>&1 | tail -n 3
t "sites are back" soon up shop-db shop-bot forum mnt; t "the stopped one is still stopped" down forum-old
pgup; t "database intact" rows 1000

echo "### a reboot nobody prepared for"
systemctl stop docker.socket docker containerd
umount /srv/bastion-vault && cryptsetup close bastion-vault || no "umount"
systemctl start docker; soon up web; sleep 3
t "chosen sites are down" down shop-db forum mnt
t "the bot runs without its database" up shop-bot; bot0=$(docker inspect -f '{{.State.StartedAt}}' shop-bot)
t "open" v open <<< "$P"; job ok "sites started"
t "sites are back" soon up shop-db shop-bot forum mnt; t "the stopped one is still stopped" down forum-old
t "the bot was restarted with its database" test "$bot0" != "$(docker inspect -f '{{.State.StartedAt}}' shop-bot)"
pgup; t "database intact" rows 1000
s0=$(docker inspect -f '{{.State.StartedAt}}' forum); t "open again changes nothing" v open <<< "$P"; sleep 2; t "really nothing" test "$s0" = "$(docker inspect -f '{{.State.StartedAt}}' forum)"

echo "### deploys while open"
docker exec shop-db psql -U postgres -qc 'insert into t values (1)'
(cd /opt/shop && docker compose down && docker compose up -d) >/dev/null 2>&1
pgup; t "database survived a deploy" rows 1001
t "it still lives in the storage" test -L "$D" -a "$(docker inspect -f '{{range .Mounts}}{{.Source}}{{end}}' shop-db)" = "$D"
docker volume rm shop_pg >/dev/null 2>&1; (cd /opt/shop && docker compose rm -sf db >/dev/null 2>&1; docker volume rm shop_pg 2>&1 | tail -n 1; docker compose up -d >/dev/null 2>&1)
pgup; t "deleting the volume does not reach into the storage" rows 1001

echo "### moving back"
t "start" v start vault leave; job ok "moved back"
t "folders are folders again" test -d "$D" -a ! -L "$D" -a ! -L $F -a ! -L $M
t "sites run" soon up shop-db shop-bot forum mnt; t "the stopped one is still stopped" down forum-old
pgup; t "database intact" rows 1001
t "docker is free again" test ! -e /etc/systemd/system/docker.service.d/bastion-vault.conf
docker restart -t 1 eye >/dev/null
t "destroy" v destroy; t "storage gone" test ! -e /var/lib/bastion-vault/vault.img -a ! -e /etc/bastion/vault.conf

}

trouble() {
echo "### Docker refuses the new place"
printf '#!/bin/sh\n[ "$1" = start ] && [ -L %s ] && { echo "no such luck" >&2; exit 1; }\nexec /usr/bin/docker "$@"\n' $M > /usr/local/bin/docker; chmod 755 /usr/local/bin/docker
t "setup 2" v setup-parts 3 "$D" $F $M <<< "$P"; t "start 2" v start vault migrate; job fail "noticed"
rm /usr/local/bin/docker; hash -r
t "folders as they were" test ! -L "$D" -a ! -L $F -a ! -L $M -a -d $F
t "sites run as before" soon up shop-db shop-bot forum mnt; pgup; t "database intact" rows 1000

echo "### Docker refuses only one of them"
printf '#!/bin/sh\n[ "$1" = start ] && [ "$2" = mnt ] && [ -L %s ] && { echo "no such luck" >&2; exit 1; }\nexec /usr/bin/docker "$@"\n' $M > /usr/local/bin/docker; chmod 755 /usr/local/bin/docker
t "start 3" v start vault migrate; for _ in $(seq 200); do [ -L "$D" ] && break; sleep 0.1; done; soon up shop-db; pgup; docker exec shop-db psql -U postgres -qc 'insert into t values (2)'; job ok "the rest moved"
rm /usr/local/bin/docker; hash -r
t "the screen will name it" grep -qx mnt /var/lib/bastion-vault/missing
t "nothing written meanwhile is lost" rows 1001
t "all in the storage" test -L "$D" -a -L $F -a -L $M
t "the refused one starts later" docker start mnt
t "move back" v start vault leave; job ok "moved back"; soon up shop-db shop-bot forum mnt; pgup; t "database intact" rows 1001
t "destroy" v destroy; t "setup 4" v setup-parts 3 "$D" $F $M <<< "$P"
sed -i "s/^PHASE=.*/PHASE='copying'/" /etc/bastion/vault.conf

echo "### power lost with the sites stopped, before the switch"
printf 'forum\nmnt\nshop-bot\nshop-db\n' > /var/lib/bastion-vault/held; xargs docker stop -t 5 < /var/lib/bastion-vault/held >/dev/null
systemctl stop docker.socket docker containerd; umount /srv/bastion-vault && cryptsetup close bastion-vault; systemctl start docker; soon up web
t "open" v open <<< "$P"; job ok "sites started from the old folders"; t "all up" soon up shop-db shop-bot forum mnt

echo "### power lost between the folders"
printf 'forum\nmnt\nshop-bot\nshop-db\n' > /var/lib/bastion-vault/held; xargs docker stop -t 5 < /var/lib/bastion-vault/held >/dev/null
echo late > $M/late
for d in "$D" $F; do mkdir -p "/srv/bastion-vault/data$d"; rsync -aHAXSx --numeric-ids --delete "$d/" "/srv/bastion-vault/data$d/"; done
sed -i "s/^PHASE=.*/PHASE='switching'/" /etc/bastion/vault.conf
mv "$D" "$D.bastion-plain"; ln -s "/srv/bastion-vault/data$D" "$D"; mv $F $F.bastion-plain
systemctl stop docker.socket docker containerd; umount /srv/bastion-vault && cryptsetup close bastion-vault; systemctl start docker; soon up web; sleep 2
ls -ld $F 2>&1
t "open" v open <<< "$P"; job ok "finished by itself"
t "all in the storage" test -L "$D" -a -L $F -a -L $M
t "the late change is there too" grep -q late $M/late
t "sites run" soon up shop-db shop-bot forum mnt; pgup; t "database intact" rows 1001
t "the forum has its own files" grep -q SECRET-FORUM $F/pub.txt
t "the other site never noticed the storage" up web
}
"$1"; finish
