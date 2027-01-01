package config

import "testing"

// The first setup must not come back once it was finished or skipped.
func TestSetupDoneIsRemembered(t *testing.T) {
	t.Setenv("BASTION_HOME", t.TempDir())
	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Load(p)
	if err != nil || s.SetupDone {
		t.Fatalf("a new install: done = %v, err = %v; want the setup to show", s.SetupDone, err)
	}
	s.SetupDone = true
	if err := Save(p, s); err != nil {
		t.Fatal(err)
	}
	if s, err = Load(p); err != nil || !s.SetupDone {
		t.Fatalf("after the setup: done = %v, err = %v", s.SetupDone, err)
	}
}
