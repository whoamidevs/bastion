package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/ssh"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// TestCryptReboot goes the whole way on a throwaway virtual machine, through
// the same calls the screen makes, and really reboots it. BASTION_CRYPT_VM is
// its SSH address, BASTION_CRYPT_KEY the key of a user with sudo. Docker with a
// container named web on port 80 must be there.
func TestCryptReboot(t *testing.T) {
	addr := os.Getenv("BASTION_CRYPT_VM")
	if addr == "" {
		t.Skip("set BASTION_CRYPT_VM to a throwaway virtual machine")
	}
	keyring.MockInit()
	pem, err := os.ReadFile(os.Getenv("BASTION_CRYPT_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.ParsePrivateKey(pem)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	st, err := inventory.Open(filepath.Join(dir, "inventory.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sv, err := st.Upsert(inventory.Server{ID: "vm", Name: "vm", Host: "127.0.0.1", User: "ubuntu"})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{sessions: map[string]*session{}, store: st, journal: journal.Open(filepath.Join(dir, "journal.jsonl"))}
	id := sv.ID
	connect := func() {
		t.Helper()
		var last error
		for t0 := time.Now(); time.Since(t0) < 4*time.Minute; time.Sleep(3 * time.Second) {
			sc, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "ubuntu", Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
			if last = err; err == nil {
				a.sessions[id] = &session{server: sv, state: "online", client: &sshx.Client{Client: sc, Server: sv}}
				return
			}
		}
		t.Fatal("the machine does not answer: ", last)
	}
	run := func(cmd string) string {
		t.Helper()
		c, err := a.client(id)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		r, _ := c.Run(ctx, c.Sudo(cmd))
		return strings.TrimSpace(r.Stdout + r.Stderr)
	}
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		t.Log("ok: ", what)
	}
	info := func() CryptInfo {
		t.Helper()
		v, err := a.EncryptInfo(id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	wait := func() {
		t.Helper()
		for i := 0; i < 200; i++ {
			v, err := a.EncryptJobs(id)
			if err != nil {
				t.Fatal(err)
			}
			switch v.Job.State {
			case "running":
				time.Sleep(3 * time.Second)
				continue
			case "ok":
				return
			}
			t.Fatalf("%+v", v.Job)
		}
		t.Fatal("took too long")
	}
	site := func(up bool) {
		t.Helper()
		got := ""
		for i := 0; i < 40; i++ {
			got = run("curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1/")
			if (got == "200") == up {
				t.Log("ok:  site up =", up)
				return
			}
			time.Sleep(2 * time.Second)
		}
		t.Fatalf("site up = %v wanted, got %q", up, got)
	}
	reboot := func() {
		t.Helper()
		before := run("cat /proc/sys/kernel/random/boot_id")
		t0 := time.Now()
		run("nohup sh -c 'sleep 1; systemctl reboot' >/dev/null 2>&1 &")
		time.Sleep(8 * time.Second)
		for {
			connect()
			if now := run("cat /proc/sys/kernel/random/boot_id"); now != "" && now != before {
				break
			}
			if time.Since(t0) > 5*time.Minute {
				t.Fatal("did not reboot")
			}
			time.Sleep(2 * time.Second)
		}
		t.Logf("ok:  rebooted, SSH answers after %s", time.Since(t0).Round(time.Second))
	}

	if os.Getenv("BASTION_CRYPT_PARTS") != "" {
		connect()
		cryptPartsReboot(t, a, id, run, must, info, wait, reboot)
		return
	}
	connect()
	site(true)
	v := info()
	t.Logf("%+v", v)
	if v.State != "none" || v.Problem != "" || len(v.Dirs) == 0 {
		t.Fatal("not a fresh machine")
	}
	var dirs []string
	var kb int64
	for _, d := range v.Dirs {
		dirs, kb = append(dirs, d.Path), kb+d.SizeKB
	}
	pass, _ := a.EncryptSuggest()
	must("create and move", a.EncryptCreate(id, pass, int(kb/1048576)+3, dirs, false, false))
	wait()
	site(true)
	must("encrypt swap", a.EncryptSwap(id, "encrypt"))
	must("delete the old copy", a.EncryptPurge(id))
	wait()

	reboot()
	v = info()
	if v.State != "closed" || v.DockerState == "active" {
		t.Fatalf("after a reboot: storage %s, docker %s", v.State, v.DockerState)
	}
	if len(v.Swap) != 1 || !v.Swap[0].Encrypted {
		t.Fatalf("swap after a reboot: %+v", v.Swap)
	}
	t.Log("system:", run("systemctl is-system-running; systemctl --failed --no-legend"))
	t.Log("last shutdown:", run("journalctl -b -1 --no-pager -o cat | grep -iE 'failed unmounting|umount|not unmounted|still busy|timed out' | head"))
	site(false)
	if err := a.EncryptOpen(id, "some other password", false); err == nil {
		t.Fatal("a wrong password opened it")
	}
	must("open and remember", a.EncryptOpen(id, pass, true))
	site(true)
	// The password goes to the search through stdin too: sudo writes commands
	// to the system log, and the search would find itself.
	c, err := a.client(id)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	r, err := c.RunInput(ctx, c.Sudo("cat > /run/pat; grep -rlsF -f /run/pat /etc /root /home /tmp /var/log /var/tmp /usr/local; find /var/lib/bastion-vault -type f ! -name vault.img -exec grep -lF -f /run/pat {} +; journalctl --no-pager -o cat | grep -cF -f /run/pat; rm -f /run/pat"), []byte(pass+"\n"))
	if err != nil || strings.TrimSpace(r.Stdout) != "0" {
		t.Errorf("the password was left on the server: %v %s", err, r.Stdout)
	}

	reboot()
	must("open with the remembered password", a.EncryptOpen(id, "", false))
	site(true)
	must("move back", a.EncryptLeave(id))
	wait()
	site(true)
	must("destroy", a.EncryptDestroy(id))
	reboot()
	site(true)
	if v = info(); v.State != "none" || v.DockerState == "inactive" {
		t.Fatalf("%+v", v)
	}
}

// cryptPartsReboot: only one site of the machine goes into the storage. "web"
// on port 80 stays outside, "blog" on 8081 with /opt/blog and "db" with a volume
// are inside, "eye" watches the whole disk.
func cryptPartsReboot(t *testing.T, a *App, id string, run func(string) string, must func(string, error), info func() CryptInfo, wait, reboot func()) {
	code := func(port string) string {
		return run("curl -s -m 3 -o /dev/null -w '%{http_code}' http://127.0.0.1:" + port + "/")
	}
	soon := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 60; i++ {
			if ok() {
				t.Log("ok: ", what)
				return
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("%s: %s", what, run("docker ps -a; docker inspect -f '{{.Name}} {{.State.Error}}' blog db web"))
	}
	works := func() bool {
		return code("80") == "200" && code("8081") == "200" && run("docker exec db psql -U postgres -tAc 'select count(*) from t'") == "1000"
	}
	soon("everything works", works)
	v := info()
	var dirs []string
	for _, s := range v.Sites {
		t.Logf("%+v", s)
		if s.Name == "blog" || s.Name == "db" {
			for _, d := range s.Dirs {
				dirs = append(dirs, d.Path)
			}
		}
	}
	if len(dirs) != 2 {
		t.Fatal(dirs)
	}
	pass, _ := a.EncryptSuggest()
	must("create and move", a.EncryptCreate(id, pass, 3, dirs, true, false))
	wait()
	soon("everything works from the storage", works)
	must("delete the old copy", a.EncryptPurge(id))
	wait()
	for i := 0; i < 2; i++ {
		reboot()
		soon("the other site is up without the password", func() bool { return code("80") == "200" })
		time.Sleep(3 * time.Second)
		if v = info(); v.State != "closed" || v.Mode != "parts" {
			t.Fatalf("%+v", v)
		}
		if code("8081") == "200" || run("docker inspect -f '{{.State.Running}}' db") != "false" {
			t.Fatal("the chosen sites run while the storage is closed")
		}
		if out := run("grep -rls SECRET-BLOG /opt /var/lib/docker/volumes"); out != "" {
			t.Fatal("readable: ", out)
		}
		must("open", a.EncryptOpen(id, pass, false))
		soon("everything works after the password", works)
		wait()
	}
	must("close", a.EncryptClose(id))
	if v = info(); v.State != "closed" || code("80") != "200" || code("8081") == "200" {
		t.Fatalf("after closing: %+v", v)
	}
	must("open", a.EncryptOpen(id, pass, false))
	soon("everything works again", works)
	wait()
	must("move back", a.EncryptLeave(id))
	wait()
	soon("everything works from the old folders", works)
	must("destroy", a.EncryptDestroy(id))
	reboot()
	soon("everything works after a reboot without the storage", works)
	if v = info(); v.State != "none" {
		t.Fatalf("%+v", v)
	}
}
