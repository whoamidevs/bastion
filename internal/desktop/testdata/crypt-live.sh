#!/usr/bin/env bash
# Runs crypt.sh for real: makes the storage, moves Docker into it, pretends to
# reboot, breaks things halfway, swaps, copies to S3 and SFTP and back. It
# rearranges the whole machine, so only a throwaway CI runner may run it.
#   sudo --preserve-env=GITHUB_ACTIONS bash internal/desktop/testdata/crypt-live.sh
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
  for _ in $(seq 300); do s=$(v jobs | sed -n "s/^job=$1 //p"); case "$s" in running*) sleep 2;; *) break;; esac; done
  v jobs | grep "^log=$1" | tail -n 14
  [ "${s%% *}" = "$2" ] && ok "$3" || no "$3 (state: $s)"
}
same_up() { diff <(cat /tmp/up) <(docker ps --format '{{.Names}}' | sort); }
P1='first pass-word 1'; P2="second'pass \"word\" \$2"

echo "### containers with data"
docker volume create pgdata >/dev/null; docker volume create mydata >/dev/null
docker run -q -d --name pg --restart always -e POSTGRES_PASSWORD="p'w" -v pgdata:/var/lib/postgresql/data postgres:16-alpine >/dev/null
docker run -q -d --name my --restart always -e MARIADB_ROOT_PASSWORD=rootpw -v mydata:/var/lib/mysql mariadb:11 >/dev/null
docker run -q -d --name web --restart always -p 8088:80 nginx:alpine >/dev/null
mkdir -p /opt/site/data; echo SECRET-SITE > /opt/site/data/f
docker run -q -d --name site --restart always -v /opt/site/data:/data nginx:alpine >/dev/null
mkdir -p /data/coolify/source; [ -f /data/coolify/source/.env ] || echo 'APP_KEY=secret' > /data/coolify/source/.env
chown 9999:0 /data/coolify/source/.env; chmod 640 /data/coolify/source/.env
sleep 25
docker exec pg psql -U postgres -c 'create table t(x int); insert into t select generate_series(1,1000)' >/dev/null
docker ps --format '{{.Names}}' | sort > /tmp/up; cat /tmp/up | tr '\n' ' '; echo
env0=$(stat -c '%u:%g %a' /data/coolify/source/.env; md5sum < /data/coolify/source/.env)

echo "### info"; v info | grep -v '^log' | tee /tmp/info
dirs="$(sed -n 's/^dir=\([^\t]*\)\t.*/\1/p' /tmp/info) $(sed -n 's/^data=\(\/opt[^\t]*\)\t.*/\1/p' /tmp/info)"; need=$(awk -F'\t' '/^dir=/{s+=$2} END{print int(s/1048576)+3}' /tmp/info)
echo "need ${need} GB: $dirs"

echo "### create"
t "setup refuses an impossible size" not v setup 90000 $dirs <<< "$P1"
t "nothing left behind" test ! -e /var/lib/bastion-vault/vault.img
s0=$SECONDS; t "setup" v setup "$need" $dirs <<< "$P1"; echo "took $((SECONDS-s0)) s"
t "password not on disk" not grep -rqsF "$P1" /etc/bastion /var/lib/bastion-vault/vault.state /var/lib/bastion-vault/vault.log $S
t "start moving" v start vault migrate
curl -sf -o /dev/null localhost:8088 && ok "site answers during the first copy" || echo "-- copy was too fast to check"
job vault ok "moved"
t "docker folder is in the storage" mountpoint -q /var/lib/docker
t "same containers" same_up
t "database intact" test "$(docker exec pg psql -U postgres -tAc 'select count(*) from t')" = 1000
t "owner, rights and contents kept" test "$env0" = "$(stat -c '%u:%g %a' /data/coolify/source/.env; md5sum < /data/coolify/source/.env)"
t "the folder outside Docker moved too" mountpoint -q /opt/site/data; t "and its site reads it" docker exec site grep -q SECRET-SITE /data/f
t "old copy still there" test -d /var/lib/docker.bastion-plain
t "purge" v start vault purge; job vault ok "old copy deleted"
t "old copy gone" test ! -e /var/lib/docker.bastion-plain
t "containers still up" same_up

echo "### like a reboot"
t "close" v close
t "device closed" test ! -e /dev/mapper/bastion-vault
systemctl start docker.socket docker.service containerd 2>/dev/null
t "docker does not start while closed" not systemctl is-active -q docker
t "containerd does not start either" not systemctl is-active -q containerd
t "nothing readable left in /data/coolify" test -z "$(ls -A /data/coolify)"
t "nor in the folder outside Docker" test -z "$(ls -A /opt/site/data)"
v open <<< "wrong password 9"; [ $? = 2 ] && ok "wrong password says so" || no "wrong password says so"
t "still closed" not mountpoint -q /srv/bastion-vault
s0=$SECONDS; t "open" v open <<< "$P1"; echo "took $((SECONDS-s0)) s"
for _ in $(seq 60); do same_up >/dev/null 2>&1 && break; sleep 2; done
t "sites are back by themselves" same_up
t "open again changes nothing" v open <<< "$P1"

echo "### password and size"
v passwd <<< "nope nope nope"$'\n'"$P2"; [ $? = 2 ] && ok "old password is checked" || no "old password is checked"
t "change password" v passwd <<< "$P1"$'\n'"$P2"
a=$(df -Pk /srv/bastion-vault | awk 'NR==2{print $2}')
v grow $((need+1)) <<< "$P1"; [ $? = 2 ] && ok "the former password no longer works" || no "the former password no longer works"
t "grow" v grow $((need+1)) <<< "$P2"
t "really bigger" test "$(df -Pk /srv/bastion-vault | awk 'NR==2{print $2}')" -gt $((a+900000))
t "containers did not notice" same_up

echo "### swap"
swapoff /dev/zram0 2>/dev/null # compressed memory never reaches the disk and is not our business
swapon --show; [ -n "$(swapon --noheadings)" ] || { fallocate -l 512M /swapfile; chmod 600 /swapfile; mkswap /swapfile >/dev/null; swapon /swapfile; echo '/swapfile none swap sw 0 0' >> /etc/fstab; }
cp /etc/fstab /tmp/fstab0; swapon --noheadings --raw --show=NAME,SIZE | sort > /tmp/swap0
t "encrypt swap" v swap encrypt
v info | grep '^swap'
t "every swap is encrypted" not grep -qP '^swap=.*\t0$' <(v info)
t "fstab no longer turns the open one on" not awk '$1!~/^#/ && $3=="swap"{f=1} END{exit !f}' /etc/fstab
t "swap service survives a restart" systemctl restart bastion-swap
t "encrypted again" grep -qP '^swap=.*\t1$' <(v info)
t "restore swap" v swap restore
t "fstab as before" diff /tmp/fstab0 /etc/fstab
t "swap as before" diff /tmp/swap0 <(swapon --noheadings --raw --show=NAME,SIZE | sort)
t "turn swap off" v swap off
t "no swap left" test -z "$(swapon --noheadings)"
t "restore again" v swap restore

echo "### copies: SFTP"
id bk >/dev/null 2>&1 || useradd -m -s /bin/bash bk
mkdir -p /run/sshd; systemctl start ssh 2>/dev/null || /usr/sbin/sshd
t "key" v backup-key; install -d -o bk -m 700 /home/bk/.ssh; v backup-key > /home/bk/.ssh/authorized_keys; chown bk /home/bk/.ssh/authorized_keys; chmod 600 /home/bk/.ssh/authorized_keys
BP="copy'pass word 1"
t "set up sftp" v backup-set <<< "sftp"$'\n'"$BP"$'\n'"03:30"$'\n'"127.0.0.1"$'\n'"22"$'\n'"bk"$'\n'"copies/web"
echo hello > /srv/bastion-vault/files/note.txt
t "copy now" v backup-now; job backup ok "copy sent"
t "all databases dumped" test "$(ls /srv/bastion-vault/.bastion/dumps/ | grep -cE '^(pg|my)\.dump$')" = 2
t "nothing readable at the other place" not grep -rqsE 'APP_KEY|hello|PostgreSQL database' /home/bk/copies
t "passwords are only in the storage" not grep -rqsF "$BP" /etc /var/lib/bastion-vault/backup.log /var/lib/bastion-vault/backup.state
id1=$(v backup-list | grep -o '"id":"[0-9a-f]*"' | tail -n 1 | cut -d'"' -f4); echo "copy $id1"
t "bring a copy back" v start backup fetch "$id1"; job backup ok "copy fetched"
R=/srv/bastion-vault/restored/$id1
t "file came back" test "$(cat $R/srv/bastion-vault/files/note.txt)" = hello
t "dump is whole" grep -q 'PostgreSQL database cluster dump complete' $R/srv/bastion-vault/.bastion/dumps/pg.dump
t "Coolify settings came back" cmp $R/data/coolify/source/.env /data/coolify/source/.env
v backup-set <<< "sftp"$'\n'"other password 12"$'\n'"03:30"$'\n'"127.0.0.1"$'\n'"22"$'\n'"bk"$'\n'"copies/web" 2>/tmp/e && no "wrong copy password is refused" || { cat /tmp/e; ok "wrong copy password is refused"; }
t "former settings still work" v backup-list

echo "### copies: S3"
docker run -q -d --name s3 -p 9000:7070 -e ROOT_ACCESS_KEY=minio -e ROOT_SECRET_KEY="mini'o12345" versity/versitygw posix /tmp || docker run -q -d --name s3 -p 9000:9000 -e MINIO_ROOT_USER=minio -e MINIO_ROOT_PASSWORD="mini'o12345" quay.io/minio/minio server /data
for _ in $(seq 30); do curl -s -o /dev/null localhost:9000 && break; sleep 1; done
t "set up S3" v backup-set <<< "s3"$'\n'"$BP"$'\n'"04:00"$'\n'"http://127.0.0.1:9000/copies"$'\n'"minio"$'\n'"mini'o12345"$'\n'
t "copy to S3" v backup-now; job backup ok "copy in S3"
v info | grep '^backup'
t "copies off" v backup-off
docker logs s3 2>&1 | tail -n 3; docker rm -f s3 >/dev/null

echo "### files better kept elsewhere"
echo x > /root/wallet.dat; echo x > /root/passwords.txt; echo x > "/root/скан паспорта.jpg"; v personal
t "found" test "$(v personal | grep -cE '^(wallet|password|document)'$'\t')" -ge 3

echo "### moving back"
t "start" v start vault leave; job vault ok "moved back"
t "no longer in the storage" not mountpoint -q /var/lib/docker
t "same containers after moving back" same_up
t "database intact after moving back" test "$(docker exec pg psql -U postgres -tAc 'select count(*) from t')" = 1000
t "docker is free again" test ! -e /etc/systemd/system/docker.service.d/bastion-vault.conf
t "destroy" v destroy
t "storage gone" test ! -e /var/lib/bastion-vault/vault.img

echo "### a failure in the middle comes back by itself"
t "setup 2" v setup "$need" $dirs <<< "$P1"
mkdir -p /etc/systemd/system/docker.service.d
printf '[Service]\nExecStartPre=/bin/sh -c "! mountpoint -q /var/lib/docker"\n' > /etc/systemd/system/docker.service.d/zz-test.conf; systemctl daemon-reload
t "start 2" v start vault migrate; job vault fail "docker refused to start there"
t "everything as it was" same_up
t "not mounted" not mountpoint -q /var/lib/docker
rm /etc/systemd/system/docker.service.d/zz-test.conf; systemctl daemon-reload

echo "### power lost between the folders"
systemctl stop docker.socket docker containerd
for d in $dirs; do rsync -aHAXSx --numeric-ids --delete "$d/" "/srv/bastion-vault/data$d/"; done
sed -i "s/^PHASE=.*/PHASE='switching'/" /etc/bastion/vault.conf
first=$(echo $dirs | cut -d' ' -f1); mv "$first" "$first.bastion-plain"
umount /srv/bastion-vault; cryptsetup close bastion-vault
cp /tmp/up /var/lib/bastion-vault/before
t "open after power loss" v open <<< "$P1"; job vault ok "finished by itself"
t "containers after power loss" same_up
echo; [ $bad = 0 ] && echo "ALL PASS" || echo "$bad FAILED"; exit $bad
