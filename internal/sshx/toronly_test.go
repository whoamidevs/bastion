package sshx

import (
	"context"
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/transport"
)

// In Tor-only mode, and for a route that no longer exists, nothing may be
// dialled: the "server" must not see a single connection.
func TestConnectRefusesRoutesAroundTor(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan struct{}, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
			got <- struct{}{}
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	sv := inventory.Server{ID: "x", Host: host, Port: p, User: "root", AskPassword: true}

	socksProxy := inventory.Route{Name: "office", Hops: []inventory.Hop{{Kind: inventory.HopSocks5, Addr: ln.Addr().String()}, {Kind: inventory.HopTor}}}
	cases := []struct {
		name    string
		rt      inventory.Route
		torOnly bool
	}{
		{"direct, tor-only", inventory.Direct, true},
		{"proxy before tor, tor-only", socksProxy, true},
		{"missing route", inventory.MissingRoute("gone"), false},
	}
	for _, c := range cases {
		_, err := Connect(context.Background(), sv, Config{Route: c.rt, TorOnly: c.torOnly, Timeout: 2 * time.Second})
		var re *transport.RouteError
		if !errors.As(err, &re) {
			t.Errorf("%s: want RouteError, got %v", c.name, err)
		}
	}
	select {
	case <-got:
		t.Fatal("a connection reached the server")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestRouteTorShape(t *testing.T) {
	tor := inventory.Hop{Kind: inventory.HopTor}
	jump := inventory.Hop{Kind: inventory.HopJump, Addr: "j:22"}
	socks := inventory.Hop{Kind: inventory.HopSocks5, Addr: "p:1080"}
	cases := []struct {
		hops        []inventory.Hop
		first, last bool
		prefixLen   int
	}{
		{[]inventory.Hop{{Kind: inventory.HopDirect}}, false, false, 0},
		{[]inventory.Hop{tor}, true, true, 1},
		{[]inventory.Hop{tor, jump}, true, false, 1},
		{[]inventory.Hop{socks, tor}, false, true, 0},
		{[]inventory.Hop{{Kind: inventory.HopDirect}, tor, socks}, true, false, 3},
	}
	for i, c := range cases {
		r := inventory.Route{Hops: c.hops}
		if r.TorFirst() != c.first || r.TorLast() != c.last || len(r.TorPrefix()) != c.prefixLen {
			t.Errorf("case %d: first=%v last=%v prefix=%d", i, r.TorFirst(), r.TorLast(), len(r.TorPrefix()))
		}
	}
}
