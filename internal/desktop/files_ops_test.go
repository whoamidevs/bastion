package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshtest"
	"bastion/internal/sshx"
)

// filesApp connects an App to an in-process SSH/SFTP server that works on a
// temporary folder of this machine, so the Files operations run for real.
func filesApp(t *testing.T) (*App, string) {
	t.Helper()
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root) // macOS: /var → /private/var
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	srv, err := sshtest.Start(sshtest.Options{Password: "pw", Env: []string{"HOME=" + home}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	sc, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{User: "root", Auth: []ssh.AuthMethod{ssh.Password("pw")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sc.Close() })
	a := &App{sessions: map[string]*session{}, journal: journal.Open(filepath.Join(root, "journal.jsonl"))}
	a.sessions["t"] = &session{server: inventory.Server{ID: "t", Name: "test"}, state: "online", client: &sshx.Client{Client: sc}}
	return a, root
}

func mustWrite(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFilesCopyMoveDelete(t *testing.T) {
	a, root := filesApp(t)
	w := filepath.Join(root, "w")
	mustWrite(t, filepath.Join(w, "a.txt"), "A")
	mustWrite(t, filepath.Join(w, "dir", "inner.txt"), "I")

	// Copy into the same folder makes a duplicate, never overwrites.
	if err := a.CopyPaths("t", []string{w + "/a.txt", w + "/dir"}, w); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, filepath.Join(w, "a (копия).txt")) != "A" || mustRead(t, filepath.Join(w, "dir (копия)", "inner.txt")) != "I" {
		t.Fatal("copies missing")
	}
	if err := a.CopyPaths("t", []string{w + "/a.txt"}, w); err != nil {
		t.Fatal(err)
	}
	if !localExists(filepath.Join(w, "a (копия 2).txt")) {
		t.Fatal("second copy should be numbered")
	}
	if err := a.CopyPaths("t", []string{w + "/dir"}, w+"/dir"); err == nil {
		t.Fatal("copying a folder into itself must be refused")
	}

	// Move refuses to overwrite, then moves.
	mustWrite(t, filepath.Join(w, "dir", "a.txt"), "other")
	if err := a.MovePaths("t", []string{w + "/a.txt"}, w+"/dir"); err == nil || !strings.Contains(err.Error(), "уже есть") {
		t.Fatalf("move over an existing name: %v", err)
	}
	if mustRead(t, filepath.Join(w, "dir", "a.txt")) != "other" {
		t.Fatal("existing file was overwritten")
	}
	if err := a.MovePaths("t", []string{w + "/a (копия).txt"}, w+"/dir"); err != nil {
		t.Fatal(err)
	}
	if localExists(filepath.Join(w, "a (копия).txt")) || !localExists(filepath.Join(w, "dir", "a (копия).txt")) {
		t.Fatal("move did not happen")
	}

	if err := a.DeletePaths("t", []string{w + "/dir (копия)", w + "/a (копия 2).txt"}); err != nil {
		t.Fatal(err)
	}
	if localExists(filepath.Join(w, "dir (копия)")) || localExists(filepath.Join(w, "a (копия 2).txt")) {
		t.Fatal("delete did not happen")
	}
	if err := a.DeletePaths("t", []string{"/"}); err == nil {
		t.Fatal("deleting / must be refused")
	}
}

func TestFilesChmodSizeSearchCreate(t *testing.T) {
	a, root := filesApp(t)
	w := filepath.Join(root, "w")
	mustWrite(t, filepath.Join(w, "site", "index.html"), strings.Repeat("x", 5000))
	mustWrite(t, filepath.Join(w, "site", "css", "Main.CSS"), "body{}")

	if err := a.ChmodPaths("t", []string{w + "/site"}, "750", "640", true); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{"site": 0o750, "site/css": 0o750, "site/index.html": 0o640, "site/css/Main.CSS": 0o640} {
		fi, err := os.Stat(filepath.Join(w, p))
		if err != nil || fi.Mode().Perm() != want {
			t.Fatalf("%s: mode %v, want %v (%v)", p, fi.Mode().Perm(), want, err)
		}
	}
	if err := a.ChmodPaths("t", []string{w + "/site"}, "rwx", "", false); err == nil {
		t.Fatal("bad mode must be refused")
	}

	sz, err := a.DirSize("t", w+"/site")
	if err != nil || sz.Bytes < 5000 {
		t.Fatalf("dir size %+v %v", sz, err)
	}

	res, err := a.SearchFiles("t", w, "main.c")
	if err != nil || len(res.Entries) != 1 || res.Entries[0].Path != w+"/site/css/Main.CSS" || res.Entries[0].IsDir {
		t.Fatalf("search: %+v %v", res, err)
	}
	if res, _ := a.SearchFiles("t", w, "CSS"); len(res.Entries) != 2 {
		t.Fatalf("search should find the folder and the file: %+v", res)
	}
	if res, _ := a.SearchFiles("t", w, "*"); len(res.Entries) != 0 {
		t.Fatalf("glob characters must be literal: %+v", res)
	}

	if err := a.CreateFile("t", w+"/new.txt"); err != nil {
		t.Fatal(err)
	}
	if err := a.CreateFile("t", w+"/new.txt"); err == nil {
		t.Fatal("creating over an existing file must be refused")
	}

	l, err := a.ListDir("t", w)
	if err != nil || len(l.Entries) != 2 || l.Entries[0].Name != "site" || l.Entries[0].Owner == "" {
		t.Fatalf("listing: %+v %v", l, err)
	}
}

func TestFilesArchiveRoundTrip(t *testing.T) {
	a, root := filesApp(t)
	w := filepath.Join(root, "w")
	mustWrite(t, filepath.Join(w, "app", "conf.ini"), "k=v")
	mustWrite(t, filepath.Join(w, "-tricky.txt"), "dash")

	arc, err := a.Compress("t", []string{w + "/app", w + "/-tricky.txt"}, "backup")
	if err != nil {
		t.Fatal(err)
	}
	if arc != w+"/backup.tar.gz" {
		t.Fatalf("archive at %s", arc)
	}
	out, err := a.Extract("t", arc)
	if err != nil {
		t.Fatal(err)
	}
	if out != w+"/backup" || mustRead(t, filepath.Join(out, "app", "conf.ini")) != "k=v" || mustRead(t, filepath.Join(out, "-tricky.txt")) != "dash" {
		t.Fatalf("extracted into %s", out)
	}
	// A second extraction never mixes with the first one.
	if out2, err := a.Extract("t", arc); err != nil || out2 != w+"/backup (копия)" {
		t.Fatalf("second extract: %s %v", out2, err)
	}
	if _, err := a.Extract("t", w+"/app/conf.ini"); err == nil {
		t.Fatal("not an archive must be refused")
	}
	if _, err := a.Compress("t", []string{w + "/app/conf.ini", w + "/-tricky.txt"}, ""); err == nil {
		t.Fatal("entries from different folders must be refused")
	}
}

func TestFilesTransferFolders(t *testing.T) {
	a, root := filesApp(t)
	remote := filepath.Join(root, "remote")
	local := filepath.Join(root, "local")
	mustWrite(t, filepath.Join(remote, "proj", "a.txt"), "A")
	mustWrite(t, filepath.Join(remote, "proj", "sub", "b.txt"), "B")
	mustWrite(t, filepath.Join(remote, "single.txt"), "S")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := a.DownloadPaths("t", []string{remote + "/proj", remote + "/single.txt"}, local); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, filepath.Join(local, "proj", "sub", "b.txt")) != "B" || mustRead(t, filepath.Join(local, "single.txt")) != "S" {
		t.Fatal("download incomplete")
	}
	// Downloading again keeps the first copy.
	if _, err := a.DownloadPaths("t", []string{remote + "/single.txt"}, local); err != nil {
		t.Fatal(err)
	}
	if !localExists(filepath.Join(local, "single (копия).txt")) {
		t.Fatal("local file was overwritten")
	}

	up := filepath.Join(remote, "up")
	if err := os.MkdirAll(up, 0o755); err != nil {
		t.Fatal(err)
	}
	n, err := a.UploadPaths("t", up, []string{filepath.Join(local, "proj"), filepath.Join(local, "single.txt")}, false)
	if err != nil || n != 3 {
		t.Fatalf("upload: %d %v", n, err)
	}
	if mustRead(t, filepath.Join(up, "proj", "sub", "b.txt")) != "B" || mustRead(t, filepath.Join(up, "single.txt")) != "S" {
		t.Fatal("upload incomplete")
	}
}

func TestFilesSaveWithBackupAndCheck(t *testing.T) {
	a, root := filesApp(t)
	cfg := filepath.Join(root, "w", "app.json")
	mustWrite(t, cfg, `{"ok": true}`)

	res, err := a.SaveFile("t", cfg, `{"ok": `)
	if err != nil {
		t.Fatal(err)
	}
	if res.CheckOK == nil || *res.CheckOK || res.CheckOutput == "" || res.Check != "проверка JSON" {
		t.Fatalf("broken JSON must fail the check: %+v", res)
	}
	if !strings.HasPrefix(res.Backup, filepath.Join(root, "home", ".bastion-backups")+"/") || mustRead(t, res.Backup) != `{"ok": true}` {
		t.Fatalf("backup: %+v", res)
	}
	if err := a.RestoreBackup("t", res.Backup, cfg); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, cfg) != `{"ok": true}` {
		t.Fatal("restore failed")
	}

	res, err = a.SaveFile("t", cfg, `{"ok": false}`)
	if err != nil || res.CheckOK == nil || !*res.CheckOK {
		t.Fatalf("valid JSON: %+v %v", res, err)
	}

	// A new file has nothing to back up; a file without a known checker is just saved.
	res, err = a.SaveFile("t", filepath.Join(root, "w", "notes.txt"), "hi")
	if err != nil || res.Backup != "" || res.Check != "" {
		t.Fatalf("plain new file: %+v %v", res, err)
	}
	if err := a.RestoreBackup("t", cfg, cfg); err == nil {
		t.Fatal("only Bastion backups may be restored")
	}
}

func TestCheckForKnownConfigs(t *testing.T) {
	cases := map[string]string{
		"/etc/sudoers.d/90-users":            "visudo",
		"/etc/ssh/sshd_config.d/00-x.conf":   "sshd -t",
		"/etc/nginx/sites-available/default": "nginx -t",
		"/etc/fstab":                         "findmnt",
		"/srv/app/Caddyfile":                 "caddy validate",
	}
	for p, want := range cases {
		c := checkFor(p)
		if c == nil || !strings.Contains(c.cmd, want) {
			t.Errorf("%s: %+v", p, c)
		}
	}
	if c := checkFor("/etc/sudoers"); c == nil || !c.restore {
		t.Error("sudoers must be restored automatically when broken")
	}
	if c := checkFor("/home/u/notes.txt"); c != nil {
		t.Errorf("no check expected: %+v", c)
	}
	if b := backupName("/etc/nginx/nginx.conf", fixedTime); b != "etc__nginx__nginx.conf.20261118-201500" {
		t.Error(b)
	}
}

var fixedTime = func() time.Time { t, _ := time.Parse("20060102-150405", "20261118-201500"); return t }()

func TestParseDu(t *testing.T) {
	out := "4\t/var/empty\n1048576\t/var/lib\n2048\t/var/log\n1050628\t/var\n@@@ 1\n"
	u := parseDu("/var", out)
	if u.Total != 1050628*1024 || !u.Partial || len(u.Entries) != 3 || u.Entries[0].Path != "/var/lib" || u.Entries[2].Path != "/var/empty" {
		t.Fatalf("%+v", u)
	}
	if u := parseDu("/", "8\t/\n@@@ 0\n"); u.Total != 8192 || u.Partial || len(u.Entries) != 0 {
		t.Fatalf("root: %+v", u)
	}
}

func TestDiskUsageLive(t *testing.T) {
	a, root := filesApp(t)
	w := filepath.Join(root, "w")
	mustWrite(t, filepath.Join(w, "big", "f"), strings.Repeat("x", 300_000))
	mustWrite(t, filepath.Join(w, "small", "f"), "x")
	u, err := a.DiskUsage("t", w)
	if err != nil || len(u.Entries) != 2 || u.Entries[0].Path != w+"/big" || u.Total < 300_000 {
		t.Fatalf("%+v %v", u, err)
	}
}

// Saving through a symlink edits the target and keeps the link.
func TestWriteFileFollowsSymlink(t *testing.T) {
	a, root := filesApp(t)
	target := filepath.Join(root, "remote", "sites-available", "site")
	mustWrite(t, target, "old")
	link := filepath.Join(root, "remote", "sites-enabled", "site")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../sites-available/site", link); err != nil {
		t.Fatal(err)
	}
	if err := a.WriteFile("t", link, "new"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link was replaced by a file: %v", err)
	}
	if got := mustRead(t, target); got != "new" {
		t.Fatalf("target = %q", got)
	}
}

// A file of many packets survives the trip both ways: pkg/sftp sends its
// pieces ahead of the answers, and none may land in the wrong place.
func TestTransferLargeFileBothWays(t *testing.T) {
	a, root := filesApp(t)
	data := make([]byte, 5<<20+12345)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(root, "big.bin")
	if err := os.WriteFile(local, data, 0o644); err != nil {
		t.Fatal(err)
	}
	remote, err := a.UploadFile("t", filepath.ToSlash(filepath.Join(root, "home")), local)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.FromSlash(remote)); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("uploaded copy differs (%d bytes, %v)", len(got), err)
	}
	back := filepath.Join(root, "back.bin")
	if _, err := a.DownloadFile("t", remote, back); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(back); !bytes.Equal(got, data) {
		t.Fatalf("downloaded copy differs (%d bytes)", len(got))
	}
}

// Cancelling stops a transfer in the middle, in both directions.
func TestTransferCancel(t *testing.T) {
	a, root := filesApp(t)
	c, _, err := a.sftpFor("t")
	if err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(root, "home", "big.bin")
	if err := os.WriteFile(big, make([]byte, 8<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, upload := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		ev := TransferEvent{Total: 8 << 20}
		// The first megabyte passes, then the user presses "cancel".
		stop := &cancelAfter{n: 1 << 20, cancel: cancel}
		if upload {
			src, _ := os.Open(big)
			dst, cerr := c.Create(filepath.ToSlash(big) + ".up")
			if cerr != nil {
				t.Fatal(cerr)
			}
			err = a.copyChunks(ctx, dst, &tapFile{File: src, tap: stop}, &ev)
			src.Close()
			dst.Close()
		} else {
			src, oerr := c.Open(filepath.ToSlash(big))
			if oerr != nil {
				t.Fatal(oerr)
			}
			dst, _ := os.Create(big + ".down")
			err = a.copyChunks(ctx, io.MultiWriter(dst, stop), src, &ev)
			src.Close()
			dst.Close()
		}
		if !errors.Is(err, errCancelled) || !ev.Finished || ev.Done >= ev.Total {
			t.Fatalf("upload=%v: err=%v finished=%v done=%d", upload, err, ev.Finished, ev.Done)
		}
	}
}

// tapFile is a local file whose reads are also shown to tap. It still has
// Stat, so the upload is sent ahead in many pieces, as a real one is.
type tapFile struct {
	*os.File
	tap io.Writer
}

func (f *tapFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	_, _ = f.tap.Write(p[:n])
	return n, err
}

type cancelAfter struct {
	n      int
	cancel context.CancelFunc
}

func (c *cancelAfter) Write(p []byte) (int, error) {
	if c.n -= len(p); c.n <= 0 {
		c.cancel()
	}
	return len(p), nil
}
