package transport

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"golang.org/x/net/proxy"
)

func TestSplitQuoted(t *testing.T) {
	if got := splitQuoted(`COOKIEFILE="/home/\320\230\320\262\320\260\320\275 1/c"`); len(got) != 1 || got[0] != "COOKIEFILE=/home/Иван 1/c" {
		t.Fatalf("octal path: %q", got)
	}
	got := splitQuoted(`METHODS=COOKIE,SAFECOOKIE COOKIEFILE="C:\\Users\\a b\\control_auth_cookie"`)
	if len(got) != 2 || got[1] != `COOKIEFILE=C:\Users\a b\control_auth_cookie` {
		t.Fatalf("%q", got)
	}
}

// Live check against a real Tor: BASTION_TOR_SOCKS=127.0.0.1:9062
// BASTION_TOR_CONTROL=127.0.0.1:9063 go test -run TorControlLive ./internal/transport
func TestTorControlLive(t *testing.T) {
	socks, ctl := os.Getenv("BASTION_TOR_SOCKS"), os.Getenv("BASTION_TOR_CONTROL")
	if socks == "" || ctl == "" {
		t.Skip("set BASTION_TOR_SOCKS and BASTION_TOR_CONTROL")
	}
	d, err := proxy.SOCKS5("tcp", socks, &proxy.Auth{User: "bastion-test", Password: "x"}, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	target := "github.com:22"
	c, err := d.Dial("tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tc, err := DialTorControl(ctx, ctl)
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	relays, err := tc.CircuitFor(target, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range relays {
		t.Logf("%-6s %-20s %-15s %s", r.Role, r.Nick, r.IP, r.Country)
	}
	if len(relays) < 3 || relays[0].Role != "guard" || relays[len(relays)-1].Role != "exit" || net.ParseIP(relays[0].IP) == nil {
		t.Fatalf("unexpected circuit %+v", relays)
	}
	if cc := tc.Country("8.8.8.8"); cc != "US" {
		t.Errorf("8.8.8.8 → %q", cc)
	}
}
