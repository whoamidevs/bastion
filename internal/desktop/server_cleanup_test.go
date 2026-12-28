package desktop

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const junkScan = "@@@ disk\n61000000\t40000000\t18000000\n@@@ junk\n" +
	"item\tcontainers\t3000000\t2\ndet\t2900000\tshop\ndet\t100000\tdb\n" +
	"item\toldlogs\t500000\t12\ndet\t400000\t/var/log/syslog.1\n" +
	"item\tcrash\t0\t0\nitem\tunneeded\t300000\t1\ndet\t300000\tlinux-image-6.8.0-31-generic\n" +
	"@@@ docker\nImages\t12GB\t2GB (16%)\nContainers\t300MB\t0B (0%)\nLocal Volumes\t9GB\t1GB (11%)\nBuild Cache\t1.5GB\t1.5GB\n" +
	"@@@ parts\nimage\t2\t3GB\tshop:1\nimage\t0\t2GB\tshop:0\nvolume\t1\t8GB\tpg-data\nvolume\t0\t1GB\told data\nvolume\t0\t0B\tempty\nlayer\t1\t290MB (virtual 1GB)\tshop\n" +
	"@@@ gone\n900000\t2049:77\tnginx\n@@@ swap\n4194304\t/swapfile\n" +
	"@@@ dockerdirs\n30000000\t/var/lib/docker\n@@@ dirs\n5000\t/var/log\n800000\t/var/lib\n5000000\t/var\n3000000\t/usr/lib\n4000000\t/usr\n40000000\t/\n@@@ end\n"

func TestServerJunk(t *testing.T) {
	v := parseServerJunk(junkScan)
	if v.Used != 40000000*1024 || v.Size != 58000000*1024 || v.NoFolders || v.Busy {
		t.Fatalf("disk: %+v", v)
	}
	var keys []string
	for _, it := range v.Items {
		keys = append(keys, it.Key)
	}
	if strings.Join(keys, " ") != "containers oldlogs unneeded" || len(v.Items[0].Details) != 2 || v.Items[0].Details[0].Name != "shop" {
		t.Fatalf("items: %+v", v.Items)
	}
	if v.Docker != 3_500_000_000 {
		t.Fatalf("docker: %d", v.Docker)
	}
	if len(v.Volumes) != 1 || v.Volumes[0].Name != "old data" || len(v.Held) != 1 || v.Held[0].Name != "nginx" {
		t.Fatalf("volumes %+v, held %+v", v.Volumes, v.Held)
	}
	var uses []string
	for _, u := range v.Uses {
		uses = append(uses, strings.TrimSpace(u.Kind+" "+u.Name))
		if u.Kind == "volumes" && (len(u.Details) != 1 || u.Details[0].Name != "pg-data") {
			t.Fatalf("volumes: %+v", u)
		}
	}
	if got := strings.Join(uses, ", "); got != "images, volumes, docker, swap /swapfile, dir /usr, dir /var/lib, layers" {
		t.Fatalf("uses: %s", got)
	}
	if v := parseServerJunk("@@@ busy\n@@@ dirs\n5\t/usr\n@@@ end\n"); !v.Busy || !v.NoFolders {
		t.Fatalf("cut short: %+v", v)
	}
}

func TestServerCleanupCalls(t *testing.T) {
	calls, what := serverCleanupCalls(ServerCleanupRequest{Keys: []string{"tmp", "journal", "x; reboot", "unneeded"}, Packages: []string{"libfoo1", "$(reboot)"}})
	if strings.Join(calls, "\n") != "clean_journal\nclean_unneeded 'libfoo1'\nclean_tmp" || what != "системный журнал, ненужные пакеты, временные файлы" {
		t.Fatalf("%v, %s", calls, what)
	}
	if calls, _ := serverCleanupCalls(ServerCleanupRequest{Keys: []string{"unneeded"}}); len(calls) != 0 {
		t.Fatalf("packages nobody saw: %v", calls)
	}
}

func TestServerCleanupScript(t *testing.T) {
	for _, sh := range []string{"sh", "dash"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		cmd := exec.Command(sh, "-n")
		cmd.Stdin = strings.NewReader(serverCleanupScript)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %s", sh, out)
		}
	}
	for _, k := range junkKinds {
		if !strings.Contains(serverCleanupScript, "\nclean_"+k.key+"() {") {
			t.Errorf("no clean_%s", k.key)
		}
	}
	for _, bad := range []string{"volume rm", "volume prune", "system prune", "docker rm"} {
		if strings.Contains(serverCleanupScript, bad) {
			t.Errorf("the cleanup must never run %q", bad)
		}
	}
}

// TestServerCleanupLive plants junk next to things that must stay on a throwaway
// CI machine and cleans it through the calls the screen makes.
func TestServerCleanupLive(t *testing.T) {
	a, id, connect := liveCI(t)
	defer connect().Close()
	sh := func(cmd string) string { t.Helper(); return liveSh(t, cmd) }
	sh(`sudo bash -c '
fill() { mkdir -p "$(dirname "$1")"; head -c "$2" /dev/urandom > "$1"; }
for f in syslog.1 kern.log.2.gz "my app/access log.log.1" nginx/access.log-20260101 auth.log.1 auth.log.2.gz mysql/mysql-bin.1 audit/audit.log.1; do fill "/var/log/$f" 3000000; touch -d "3 days ago" "/var/log/$f"; done
fill /var/log/fresh.log.1 3000000
fill /var/log/huge.log 130000000
fill /var/crash/x.crash 3000000; fill /var/cache/apt/archives/x.deb 3000000
fill /root/.npm/_cacache/a/b 3000000; fill /root/precious/pip/data 3000000; rm -rf /root/.cache/pip; mkdir -p /home/evil; ln -sfn /root/precious /home/evil/.cache
fill /tmp/fresh-file 3000000'`)
	sh(`docker run -d --name talk alpine:3.22 sh -c 'head -c 9000000 /dev/urandom | base64; while :; do echo alive; sleep 1; done'; sleep 4`)
	sh(`docker volume create lonely >/dev/null; docker run --rm -v lonely:/v alpine:3.22 sh -c 'head -c 5000000 /dev/urandom > /v/x'`)
	scan := func() (ServerJunk, map[string]JunkItem) {
		t.Helper()
		start := time.Now()
		v, err := a.ServerCleanupScan(id)
		t.Logf("the scan took %v", time.Since(start).Round(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]JunkItem{}
		for _, it := range v.Items {
			m[it.Key] = it
			t.Logf("%s: %d MB, %d: %+v", it.Key, it.Bytes/1e6, it.Count, it.Details)
		}
		t.Logf("size %d used %d docker %d volumes %+v held %+v no folders %v uses %+v", v.Size/1e6, v.Used/1e6, v.Docker/1e6, v.Volumes, v.Held, v.NoFolders, v.Uses)
		return v, m
	}
	v, m := scan()
	for _, k := range []string{"containers", "oldlogs", "biglogs", "crash", "packages", "caches"} {
		if m[k].Bytes < 2_900_000 {
			t.Errorf("%s not found: %+v", k, m[k])
		}
	}
	if len(v.Volumes) != 1 || v.Volumes[0].Name != "lonely" || v.Used == 0 || len(v.Uses) == 0 {
		t.Errorf("volumes %+v, uses %+v", v.Volumes, v.Uses)
	}
	req := ServerCleanupRequest{}
	for k, it := range m {
		req.Keys = append(req.Keys, k)
		if k == "unneeded" {
			for _, d := range it.Details {
				req.Packages = append(req.Packages, d.Name)
			}
		}
	}
	res, err := a.ServerCleanup(id, req)
	t.Logf("%+v, %v", res, err)
	if err != nil || len(res.Errors) > 0 || res.Freed < 150_000_000 {
		t.Fatalf("cleanup: %+v, %v", res, err)
	}
	sh(`sudo bash -ec '
for f in auth.log.1 auth.log.2.gz mysql/mysql-bin.1 audit/audit.log.1 fresh.log.1; do test -s "/var/log/$f" || { echo "lost $f"; exit 1; }; done
for f in syslog.1 kern.log.2.gz "my app/access log.log.1" nginx/access.log-20260101; do test ! -e "/var/log/$f" || { echo "left $f"; exit 1; }; done
test -f /var/log/huge.log; test ! -s /var/log/huge.log
test -s /root/precious/pip/data; test ! -e /root/.npm/_cacache; test -s /tmp/fresh-file; test ! -e /var/crash/x.crash
test ! -e /run/bastion-server-clean; ! ls -d /run/bastion-clean.* /run/bastion-scan.*'`)
	// The container never noticed: it goes on writing and its log can be read.
	sh(`timeout 10 docker logs --tail 1 talk | grep alive`)
	sh(`test "$(timeout 10 docker logs --tail 500 talk | wc -l)" = 500`)
	sh(`docker volume inspect lonely >/dev/null; sudo systemctl is-active systemd-journald; logger bastion-check; sleep 1; test -n "$(sudo journalctl -t runner -n 5 -g bastion-check)"`)
	if _, m := scan(); m["containers"].Bytes+m["biglogs"].Bytes+m["crash"].Bytes+m["caches"].Bytes > 0 {
		t.Errorf("left after the cleanup: %+v", m)
	}
}

// BASTION_JUNK_SCAN is a file with the scan's output from a real server.
func TestServerJunkRealScan(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("BASTION_JUNK_SCAN"))
	if err != nil {
		t.Skip("set BASTION_JUNK_SCAN")
	}
	t.Logf("%+v", parseServerJunk(string(b)))
}
