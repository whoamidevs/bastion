package transport

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"bastion/internal/inventory"
)

func TestParseBridges(t *testing.T) {
	ok := "\n Bridge obfs4 192.0.2.5:443 AAAA cert=x iat-mode=0\n192.0.2.6:9001\r\nwebtunnel [2001:db8::1]:443 BBBB url=https://e.example/x\n"
	got, err := ParseBridges(ok)
	want := []string{"obfs4 192.0.2.5:443 AAAA cert=x iat-mode=0", "192.0.2.6:9001", "webtunnel [2001:db8::1]:443 BBBB url=https://e.example/x"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%q %v", got, err)
	}
	// Bridge lines become torrc lines: nothing else may get in with them.
	for _, bad := range []string{"", "  \n", "hello", "ClientTransportPlugin x exec /bin/sh", "obfs4 192.0.2.5:443 a\rSocksPort 1", "evil 192.0.2.5:443"} {
		if got, err := ParseBridges(bad); err == nil {
			t.Errorf("%q accepted: %q", bad, got)
		}
	}
}

func fakeBundle(t *testing.T) *OwnTor {
	dir := t.TempDir()
	js := `{"bridges":{"snowflake":["snowflake 192.0.2.3:80 AA"],"obfs4":["obfs4 192.0.2.4:80 BB"]}}`
	if err := os.WriteFile(filepath.Join(dir, "pt_config.json"), []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	return &OwnTor{dir: dir, data: t.TempDir()}
}

func vias(p []attempt) string {
	var s []string
	for _, a := range p {
		s = append(s, a.via)
	}
	return strings.Join(s, ",")
}

func TestOwnTorPlan(t *testing.T) {
	o := fakeBundle(t)
	p, err := o.plan(BridgesAuto, "")
	if err != nil || vias(p) != ",obfs4+snowflake" {
		t.Fatalf("auto: %q %v", vias(p), err)
	}
	// What worked last time goes first.
	_ = os.WriteFile(o.lastFile(), []byte("obfs4+snowflake"), 0o600)
	if p, _ = o.plan(BridgesAuto, ""); vias(p) != "obfs4+snowflake," {
		t.Fatalf("after obfs4: %q", vias(p))
	}
	// Chosen bridges never fall back to a direct connection.
	if p, _ = o.plan("snowflake", ""); vias(p) != "snowflake" {
		t.Fatalf("snowflake: %q", vias(p))
	}
	if _, err = o.plan("nope", ""); err == nil {
		t.Fatal("unknown kind accepted")
	}
	rc := torrc(p[0])
	if !strings.Contains(rc, "UseBridges 1\n") || !strings.Contains(rc, "Bridge snowflake 192.0.2.3:80 AA\n") {
		t.Fatal(rc)
	}
	if strings.Contains(torrc(attempt{}), "Bridge") {
		t.Fatal("bridges in a direct start")
	}
}

// With BASTION_TOR_DIR set it starts the real Tor and asks the Tor Project
// whether the request came through the network. BASTION_TOR_BRIDGES picks the mode.
func TestOwnTorLive(t *testing.T) {
	if os.Getenv("BASTION_TOR_DIR") == "" {
		t.Skip("BASTION_TOR_DIR is not set")
	}
	// A folder no 8-bit code page of an English Windows can spell, with a space.
	o := FindOwnTor(filepath.Join(t.TempDir(), "Иван Петров", "Tor"))
	if o == nil {
		t.Fatal("no tor in BASTION_TOR_DIR")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	t0 := time.Now()
	err := o.Ensure(ctx, os.Getenv("BASTION_TOR_BRIDGES"), "", func(s TorStatus) { t.Logf("%4.1fs %d%% %s", time.Since(t0).Seconds(), s.Percent, s.Via) })
	if err != nil {
		t.Fatal(err)
	}
	defer o.Stop()
	socks := OwnTorSocks()
	if socks == "" || ResolveTorSocks(DefaultTorSocks) != socks {
		t.Fatalf("own Tor at %q is not used", socks)
	}
	tc, err := DialTorControl(ctx, ControlAddrFor(DefaultTorSocks, ""))
	if err != nil {
		t.Fatalf("control: %v", err)
	}
	if cc := tc.Country("8.8.8.8"); cc != "US" {
		t.Errorf("country base: %q", cc)
	}
	tc.Close()
	hc, err := HTTPClient([]inventory.Hop{{Kind: inventory.HopTor}}, Options{TorSocks: DefaultTorSocks, ConnectTimeout: time.Minute, TorOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var body string
	for i := 0; i < 3 && body == ""; i++ {
		r, err := hc.Get("https://check.torproject.org/api/ip")
		if err != nil {
			t.Log(err)
			continue
		}
		if r.StatusCode == http.StatusOK {
			b, _ := io.ReadAll(r.Body)
			body = string(b)
		}
		r.Body.Close()
	}
	if !strings.Contains(body, `"IsTor":true`) {
		t.Fatalf("not through Tor: %q", body)
	}
	o.Stop()
	if OwnTorSocks() != "" || listening(socks) {
		t.Fatal("Tor still runs after Stop")
	}
}
