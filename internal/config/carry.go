package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// CarryOver copies the named files and folders from old to dir, unless dir is
// already there. Only the names given are looked at: another program may keep
// its own files in old. The originals stay. dir appears whole or not at all.
func CarryOver(old, dir string, names ...string) error {
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var found []string
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(old, n)); err == nil {
			found = append(found, n)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if len(found) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), filepath.Base(dir)+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, n := range found {
		if err := copyTree(filepath.Join(old, n), filepath.Join(tmp, n)); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dir)
}

// copyTree copies a file or a folder; links are followed.
func copyTree(from, to string) error {
	st, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		if !st.Mode().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(to, b, 0o600); err != nil {
			return err
		}
		return os.Chtimes(to, st.ModTime(), st.ModTime())
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	list, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range list {
		if e.Name() == "LOCK" { // the page storage's lock: empty, and may be held
			continue
		}
		if err := copyTree(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
