package desktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/transport"
)

func TestSeenIsTorFromCircuitAndCheck(t *testing.T) {
	a := &App{}
	rt := inventory.Route{Hops: []inventory.Hop{{Kind: inventory.HopDirect}}} // no Tor prefix: no list download
	info := RouteInfo{SeenIP: "192.0.2.7", Circuit: []transport.TorRelay{{Role: "guard", IP: "198.51.100.1"}, {Role: "exit", IP: "192.0.2.7"}}}
	if v := a.seenIsTor(context.Background(), info, rt, transport.Options{}); v == nil || !*v {
		t.Fatal("circuit exit should confirm")
	}
	yes := true
	info = RouteInfo{SeenIP: "192.0.2.8", ExitIP: "192.0.2.8", IsTor: &yes}
	if v := a.seenIsTor(context.Background(), info, rt, transport.Options{}); v == nil || !*v {
		t.Fatal("check.torproject.org should confirm")
	}
	info = RouteInfo{SeenIP: "203.0.113.9"}
	if v := a.seenIsTor(context.Background(), info, rt, transport.Options{}); v != nil {
		t.Fatal("undecidable without the exit list")
	}
	a.exits.set = map[string]bool{"192.0.2.99": true}
	a.exits.at = time.Now()
	if v := a.seenIsTor(context.Background(), info, rt, transport.Options{}); v == nil || *v {
		t.Fatal("an address missing from the exit list is not Tor")
	}
}

// In Tor-only mode a server that sees a non-Tor address is cut off at once.
func TestNotTorSeenDisconnectsInTorOnly(t *testing.T) {
	a, _ := filesApp(t)
	s := a.sessions["t"]
	c := s.client
	a.notTorSeen(s, c, "203.0.113.9", true)
	if s.client != nil || s.state != "error" || !strings.Contains(s.err, "203.0.113.9") {
		t.Fatalf("state=%s client=%v err=%q", s.state, s.client != nil, s.err)
	}
}

func TestDeleteRouteInUseRefused(t *testing.T) {
	st, err := inventory.Open(t.TempDir() + "/inv.yaml")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: st, sessions: map[string]*session{}}
	if err := st.UpsertRoute(inventory.Route{Name: "office", Hops: []inventory.Hop{{Kind: inventory.HopTor}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Upsert(inventory.Server{Name: "web", Host: "h", User: "u", Route: "office"}); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteRoute("office"); err == nil || !strings.Contains(err.Error(), "web") {
		t.Fatalf("got %v", err)
	}
}
