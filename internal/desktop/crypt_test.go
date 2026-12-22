package desktop

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"bastion/internal/sshx"
)

func TestParseCryptInfo(t *testing.T) {
	v := parseCryptInfo("systemd=1\npkg=apt\ncontainer=\nkernel=1\nfree_kb=100\ndocker=1\nstate=open\nphase=copying\n" +
		"dir=/var/lib/docker\t2048\t\ndir=/data/coolify\t10\tуже на диске\nswap=/swapfile\t100\t5\t0\nmissing=a b \n" +
		"backup=1\nbackup_where=s3.example.com/x=y\njob=vault running migrate\nlog=vault == Копирую\nlog=vault \njob=backup ok backup\nvault_used_kb=77\n")
	if v.Problem != "" || v.State != "open" || v.Phase != "copying" || !v.Docker || v.UsedKB != 77 {
		t.Fatalf("%+v", v)
	}
	if len(v.Dirs) != 2 || v.Dirs[0].SizeKB != 2048 || v.Dirs[1].Problem == "" {
		t.Errorf("dirs %+v", v.Dirs)
	}
	if len(v.Swap) != 1 || v.Swap[0].Encrypted || len(v.Missing) != 2 || v.BackupWhere != "s3.example.com/x=y" {
		t.Errorf("%+v", v)
	}
	if v.Job.State != "running" || v.Job.Kind != "migrate" || len(v.Job.Lines) != 1 || v.BackupJob.State != "ok" {
		t.Errorf("jobs %+v %+v", v.Job, v.BackupJob)
	}
	for _, bad := range []string{"systemd=1\npkg=apt\nkernel=1\ncontainer=lxc\n", "pkg=apt\nkernel=1\n", "systemd=1\npkg=apt\n", "systemd=1\nkernel=1\n"} {
		if parseCryptInfo(bad).Problem == "" {
			t.Errorf("no problem reported for %q", bad)
		}
	}
}

func TestCryptError(t *testing.T) {
	err := cryptError(sshx.Result{Code: 2, Stderr: "!! Пароль не подошёл.\n"})
	if !strings.Contains(err.Error(), "Пароль не подошёл") {
		t.Error(err)
	}
	err = cryptError(sshx.Result{Code: 1, Stderr: "fallocate failed: x\n!! Не удалось занять место.\n"})
	if !strings.HasPrefix(err.Error(), "Не удалось занять место.") || !strings.Contains(err.Error(), "fallocate failed") {
		t.Error(err)
	}
}

func TestCryptBackupLines(t *testing.T) {
	ok := CryptBackup{Kind: "s3", Password: "correct horse 1", Time: "03:30", Endpoint: "s3.example.com/", Bucket: "/copies/", KeyID: "k", Secret: "s"}
	ls, err := ok.lines()
	if err != nil || ls[3] != "https://s3.example.com/copies" {
		t.Fatal(ls, err)
	}
	ok2 := CryptBackup{Kind: "sftp", Password: "correct horse 1", Time: "23:59", Host: "b.example.com", Port: 23, User: "u1", Path: "copies/web"}
	if _, err := ok2.lines(); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(b *CryptBackup){
		"short password": func(b *CryptBackup) { b.Password = "123" },
		"newline":        func(b *CryptBackup) { b.Password = "correct horse\nx=1" },
		"time":           func(b *CryptBackup) { b.Time = "03:30\nExecStart=x" },
		"host option":    func(b *CryptBackup) { b.Host = "-oProxyCommand=x" },
		"user":           func(b *CryptBackup) { b.User = "u;id" },
		"path":           func(b *CryptBackup) { b.Path = "a b$(id)" },
		"port":           func(b *CryptBackup) { b.Port = 0 },
		"kind":           func(b *CryptBackup) { b.Kind = "ftp" },
	} {
		b := ok2
		f(&b)
		if _, err := b.lines(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	plain := ok
	plain.Endpoint = "http://s3.example.com"
	if _, err := plain.lines(); err == nil {
		t.Error("unencrypted address accepted")
	}
}

func TestCryptCopiesAndPersonal(t *testing.T) {
	c, err := parseCopies(`[{"id":"aa11","time":"2026-12-01T03:30:00.123456789+03:00","paths":["/x"]},{"id":"bb22","time":"2026-12-02T03:30:00Z","paths":["/x"]}]`)
	if err != nil || len(c) != 2 || c[0].ID != "bb22" {
		t.Fatal(c, err)
	}
	p := buildPersonal("sshkey\t/root/.ssh/id\nwallet\t/root/wallet.dat\nwallet\t/root/a b.wallet\n")
	if len(p) != 2 || p[0].Kind != "wallet" || p[0].Paths[1] != "/root/a b.wallet" {
		t.Errorf("%+v", p)
	}
}

func TestOwnCryptUnit(t *testing.T) {
	if !ownCryptUnit("bastion-swap.service", "/bin/sh /usr/local/sbin/bastion-vault swap-on") {
		t.Error("own unit not recognised")
	}
	if ownCryptUnit("bastion-swap.service", "/tmp/x; /usr/local/sbin/bastion-vault swap-on") || ownCryptUnit("evil.service", "/bin/sh /usr/local/sbin/bastion-vault swap-on") {
		t.Error("foreign unit taken for ours")
	}
}

// The script deletes folders as root: every removal must stop on an empty name,
// and the password must never reach a command line.
func TestCryptScriptSafe(t *testing.T) {
	if out, err := exec.Command("/bin/sh", "-n", "crypt.sh").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	rm := regexp.MustCompile(`\b(rm|rmdir) (-\S+ |--\S+ )*("[^"]*"( "[^"]*")*)`)
	bare := regexp.MustCompile(`\$\w|\$\{\w+\}`)
	n := 0
	for _, m := range rm.FindAllStringSubmatch(cryptScript, -1) {
		n++
		if bare.MatchString(m[3]) {
			t.Errorf("unguarded removal: %s", m[0])
		}
	}
	if n < 15 {
		t.Errorf("only %d removals recognised", n)
	}
	for _, ln := range strings.Split(cryptScript, "\n") {
		if strings.Contains(ln, "$KEY") && regexp.MustCompile(`(cryptsetup|echo|say)[^|]*\$KEY`).MatchString(ln) {
			t.Errorf("password on a command line: %s", ln)
		}
	}
}
