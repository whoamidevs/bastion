package desktop

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshtest"
	"bastion/internal/sshx"
)

func TestGenerateKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	a := &App{journal: journal.Open(filepath.Join(home, "j.jsonl"))}

	k, err := a.GenerateKey("bastion_test", "me@test", "")
	if err != nil {
		t.Fatal(err)
	}
	if k.Type != "Ed25519" || k.Encrypted || k.Comment != "me@test" || !strings.HasPrefix(k.FP, "SHA256:") {
		t.Fatalf("%+v", k)
	}
	p := filepath.Join(home, ".ssh", "bastion_test")
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
			t.Fatalf("private key mode %v", st.Mode().Perm())
		}
	}
	b, _ := os.ReadFile(p)
	if _, err := ssh.ParsePrivateKey(b); err != nil {
		t.Fatal(err)
	}
	if _, err := a.GenerateKey("bastion_test", "", ""); err == nil {
		t.Fatal("existing key overwritten")
	}
	if _, err := a.GenerateKey("../evil", "", ""); err == nil {
		t.Fatal("bad name accepted")
	}

	enc, err := a.GenerateKey("bastion_enc", "", "secret phrase")
	if err != nil {
		t.Fatal(err)
	}
	if !enc.Encrypted || enc.FP == "" {
		t.Fatalf("%+v", enc)
	}
	line, fp, err := publicKeyLine(filepath.Join(home, ".ssh", "bastion_enc"))
	if err != nil || fp != enc.FP || !strings.HasPrefix(line, "ssh-ed25519 ") {
		t.Fatalf("%q %q %v", line, fp, err)
	}

	list := a.localKeyList(nil)
	names := map[string]bool{}
	for _, k := range list {
		names[k.Name] = true
	}
	if !names["bastion_test"] || !names["bastion_enc"] {
		t.Fatalf("%+v", list)
	}
}

// TestInstallAndRemoveKey runs the real install script and the key file
// rewrite against an SSH server that executes commands on this machine.
func TestInstallAndRemoveKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	srv, err := sshtest.Start(sshtest.Options{User: me.Username, Password: "pw", Env: []string{"HOME=" + home}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	sc, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{User: me.Username, Auth: []ssh.AuthMethod{ssh.Password("pw")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sc.Close() })
	sv := inventory.Server{ID: "t", Name: "test", User: me.Username}
	c := &sshx.Client{Client: sc, Server: sv}
	a := &App{sessions: map[string]*session{}, journal: journal.Open(filepath.Join(root, "j.jsonl"))}

	f := filepath.Join(home, ".ssh", "authorized_keys")
	mustWrite(t, f, compKeyMine) // no trailing newline on purpose
	file, added, err := a.installKey(c, sv, me.Username, compKeyOther)
	if err != nil {
		t.Fatal(err)
	}
	if !added || file != f {
		t.Fatalf("added=%v file=%q", added, file)
	}
	if got := mustRead(t, f); got != compKeyMine+"\n"+compKeyOther+"\n" {
		t.Fatalf("authorized_keys:\n%s", got)
	}
	// Same key again (even with another comment): nothing added.
	if _, added, err := a.installKey(c, sv, me.Username, strings.Replace(compKeyOther, "deploy@ci", "other", 1)); err != nil || added {
		t.Fatalf("second install: added=%v err=%v", added, err)
	}
	if _, _, err := a.installKey(c, sv, "bad name;rm", compKeyOther); err == nil {
		t.Fatal("bad user accepted")
	}

	other := parseKeysDump("@@k x\t/x\n" + compKeyOther + "\n")[0].FP
	n, err := a.rewriteKeyFile(c, f, other, true)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if got := mustRead(t, f); got != compKeyMine+"\n" {
		t.Fatalf("after removal:\n%s", got)
	}
	backups, _ := filepath.Glob(f + ".bastion-*")
	if len(backups) == 0 {
		t.Fatal("no backup copy left next to the file")
	}
}
