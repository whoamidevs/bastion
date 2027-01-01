package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveCarriesOldFilesOver(t *testing.T) {
	base := t.TempDir()
	t.Setenv("BASTION_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)
	old, dir := filepath.Join(base, "bastion"), filepath.Join(base, "bastion-terminal")
	if runtime.GOOS == "windows" {
		old, dir = filepath.Join(base, OldName), filepath.Join(base, AppName)
	}
	write := func(name, text string) {
		p := filepath.Join(old, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("inventory.yaml", "servers")
	write("state/srv/owned.json", "own")
	write("data/browser.db", "another program's")

	p, err := Resolve()
	if err != nil || p.Dir != dir {
		t.Fatalf("dir %q, %v", p.Dir, err)
	}
	for name, want := range map[string]string{"inventory.yaml": "servers", "state/srv/owned.json": "own"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != want {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "data")); err == nil {
		t.Error("another program's files were copied")
	}
	if _, err := os.Stat(filepath.Join(old, "inventory.yaml")); err != nil {
		t.Error("the original is gone")
	}

	// Once only: what is changed or removed afterwards does not come back.
	if err := os.Remove(p.Inventory); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Inventory); err == nil {
		t.Error("copied a second time")
	}
	if left, _ := filepath.Glob(filepath.Join(base, "*-*")); len(left) > 1 {
		t.Errorf("left behind: %v", left)
	}
}

func TestResolveWithoutOldFiles(t *testing.T) {
	base := t.TempDir()
	t.Setenv("BASTION_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)
	if _, err := Resolve(); err != nil {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(base); len(list) != 1 {
		t.Errorf("expected only the new folder: %v", list)
	}
}
