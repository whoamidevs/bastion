package stats

// ubuntuFixture is hand-written Script output for an Ubuntu 24.04 VPS with
// 2 vCPUs, 4 GiB RAM, docker and fail2ban installed, run as a sudo-capable
// user. Counters are chosen so that ubuntuFixture2 (5 s later) yields round
// deltas: CPU 20 % overall, 42.86 % / 0 % per core, eth0 100 000 B/s rx and
// 50 000 B/s tx.
const ubuntuFixture = `@@@ hostname
vps-paris-01
@@@ uptime
276642.17 540012.33
@@@ loadavg
0.42 0.31 0.25 2/312 48211
@@@ ncpu
2
@@@ stat
cpu  100000 500 50000 800000 2000 0 3000 0 0 0
cpu0 50000 250 25000 400000 1000 0 1500 0 0 0
cpu1 50000 250 25000 400000 1000 0 1500 0 0 0
@@@ meminfo
MemTotal:        4015232 kB
MemFree:          512000 kB
MemAvailable:    2800000 kB
Buffers:          100000 kB
Cached:          2000000 kB
SwapCached:            0 kB
Active:          1500000 kB
Inactive:        1400000 kB
SwapTotal:       2097148 kB
SwapFree:        2000000 kB
Dirty:               120 kB
Shmem:              9000 kB
SReclaimable:     150000 kB
SUnreclaim:        60000 kB
@@@ df
Filesystem     1024-blocks     Used Available Capacity Mounted on
tmpfs               401524     1104    400420       1% /run
/dev/vda1         80505336 23456789  57048547      30% /
tmpfs              2007616        0   2007616       0% /dev/shm
tmpfs                 5120        0      5120       0% /run/lock
/dev/vda15          106858     6186    100672       6% /boot/efi
/dev/vdb          51474912 10485760  40989152      21% /data
overlay           80505336 23456789  57048547      30% /var/lib/docker/overlay2/abc123/merged
/dev/loop0           65536    65536         0     100% /snap/core22/1380
tmpfs               401520       12    401508       1% /run/user/1000
@@@ df_inodes
Filesystem        Inodes  IUsed    IFree IUse% Mounted on
tmpfs             501904    744   501160    1% /run
/dev/vda1        5160960 215043  4945917    5% /
tmpfs             501904      1   501903    1% /dev/shm
/dev/vda15             0      0        0     - /boot/efi
/dev/vdb         3276800  90000  3186800    3% /data
@@@ netdev
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 12345678   98765    0    0    0     0          0         0 12345678   98765    0    0    0     0       0          0
  eth0: 1000000000 7654321    3    7    0     0          0      1200 500000000 4321000    0    2    0     0       0          0
docker0:  3400000   21000    0    0    0     0          0         0  7800000   19000    0    0    0     0       0          0
@@@ conns
17
@@@ listen
tcp   LISTEN 0      128          0.0.0.0:22        0.0.0.0:*    users:(("sshd",pid=812,fd=3))
tcp   LISTEN 0      4096       127.0.0.53%lo:53        0.0.0.0:*    users:(("systemd-resolve",pid=601,fd=14))
tcp   LISTEN 0      511          0.0.0.0:443       0.0.0.0:*    users:(("nginx",pid=1402,fd=6),("nginx",pid=1401,fd=6))
tcp   LISTEN 0      128             [::]:22           [::]:*    users:(("sshd",pid=812,fd=4))
tcp   LISTEN 0      4096       127.0.0.1:5432      0.0.0.0:*
udp   UNCONN 0      0            0.0.0.0:68        0.0.0.0:*    users:(("dhclient",pid=640,fd=6))
@@@ ps_cpu
    PID USER     %CPU %MEM COMMAND
   1402 www-data  3.5  1.2 nginx
   2210 postgres  1.1  6.4 postgres
    812 root      0.2  0.1 sshd
      1 root      0.1  0.3 systemd
   3001 dockerd   0.1  2.0 dockerd
@@@ ps_mem
    PID USER     %CPU %MEM COMMAND
   2210 postgres  1.1  6.4 postgres
   3001 dockerd   0.1  2.0 dockerd
   1402 www-data  3.5  1.2 nginx
      1 root      0.1  0.3 systemd
    812 root      0.2  0.1 sshd
@@@ failed
apt-daily.service loaded failed failed Daily apt download activities
snap.lxd.activate.service loaded failed failed Service for snap application lxd.activate
@@@ docker
web	nginx:1.27	Up 3 days
db	postgres:16	Up 3 days (healthy)
@@@ last
admin    pts/0        203.0.113.5      Mon Nov 17 10:00:00 2026   still logged in
admin    pts/1        203.0.113.5      Mon Nov 17 08:00:00 2026 - Mon Nov 17 09:12:00 2026  (01:12)
root     tty1                          Sun Nov 16 07:00:00 2026 - down                      (00:30)
reboot   system boot  6.8.0-45-generic Sun Nov 16 06:58:00 2026   still running

wtmp begins Fri Nov  1 00:00:01 2026
@@@ who
admin    pts/0        2026-11-17 10:00 (203.0.113.5)
admin    pts/2        2026-11-17 10:05 (tmux(4321).%0)
@@@ f2b
Status for the jail: sshd
|- Filter
|  |- Currently failed:	2
|  |- Total failed:	345
|  ` + "`" + `- File list:	/var/log/auth.log
` + "`" + `- Actions
   |- Currently banned:	3
   |- Total banned:	120
   ` + "`" + `- Banned IP list:	198.51.100.7 198.51.100.9 203.0.113.77
@@@ updates
14 5
@@@ reboot
1
@@@ temp
47000
@@@ kernel
6.8.0-45-generic
@@@ tz
UTC +0000
@@@ time
1794045600
@@@ ssh_failed
23
@@@ end
`

// alpineEnvFixture is EnvScript output from an Alpine 3.20 box: busybox
// init + OpenRC, apk, no systemd, no sudo (doas), root login, sshd on 2222.
const alpineEnvFixture = `@@@ os_release
NAME="Alpine Linux"
ID=alpine
VERSION_ID=3.20.3
PRETTY_NAME="Alpine Linux v3.20"
HOME_URL="https://alpinelinux.org/"
@@@ kernel
6.6.52-0-virt
@@@ arch
x86_64
@@@ pkg
apk
@@@ init
init
have-openrc
@@@ firewall
have nft
have iptables
@@@ fail2ban
@@@ docker
@@@ sudo
@@@ id
0
@@@ sshport
2222
@@@ at
@@@ systemd_run
@@@ end
`

// ubuntuEnvFixture is EnvScript output from the same Ubuntu 24.04 box as
// ubuntuFixture, as a non-root user with passwordless sudo.
const ubuntuEnvFixture = `@@@ os_release
PRETTY_NAME="Ubuntu 24.04.1 LTS"
NAME="Ubuntu"
VERSION_ID="24.04"
VERSION="24.04.1 LTS (Noble Numbat)"
VERSION_CODENAME=noble
ID=ubuntu
ID_LIKE=debian
HOME_URL="https://www.ubuntu.com/"
UBUNTU_CODENAME=noble
@@@ kernel
6.8.0-45-generic
@@@ arch
x86_64
@@@ pkg
apt-get
@@@ init
systemd
systemd-running
have-systemctl
@@@ firewall
have ufw
have nft
have iptables
ufw Status: active
@@@ fail2ban
have
@@@ docker
have
@@@ sudo
have
ok
@@@ id
1000
@@@ sshport
22
22
@@@ at
have
@@@ systemd_run
have
@@@ end
`
