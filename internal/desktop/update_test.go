package desktop

import (
	"context"
	"testing"

	"bastion/internal/config"
	"bastion/internal/playbook"
)

// Closing Bastion in the middle of changes or a transfer would break them.
func TestUpdateWaitsForWork(t *testing.T) {
	a := &App{runs: map[string]*runState{}}
	if err := a.updateBlocker(); err != nil {
		t.Fatal(err)
	}
	a.applying = map[string]string{"s": "fail2ban"}
	if a.updateBlocker() == nil {
		t.Fatal("a playbook is being applied")
	}
	a.applying = nil
	a.runs["r"] = &runState{serverID: "s", playbook: &playbook.Playbook{Title: "SSH"}, run: &playbook.Run{Watchdog: "systemd"}}
	if a.updateBlocker() == nil {
		t.Fatal("a run waits for confirmation")
	}
	a.runs = nil
	a.xfers = map[string]map[uint64]context.CancelFunc{"s": {1: nil}}
	if a.updateBlocker() == nil {
		t.Fatal("a file is being transferred")
	}
}

// In Tor-only mode nothing may go to GitHub directly: without Tor there is no client.
func TestUpdateClientTorOnly(t *testing.T) {
	a := &App{settings: config.Settings{TorOnly: true, TorSocks: "127.0.0.1:1"}}
	if c, err := a.updateClient(context.Background(), 0); err == nil {
		t.Fatalf("got a client without Tor: %+v", c)
	}
}
