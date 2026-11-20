package transport

import (
	"net"
	"testing"
)

func TestResolveTorSocksKeepsCustom(t *testing.T) {
	if got := ResolveTorSocks("127.0.0.1:9999"); got != "127.0.0.1:9999" {
		t.Fatalf("custom endpoint changed to %s", got)
	}
}

func TestListening(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	addr := ln.Addr().String()
	if !listening(addr) {
		t.Fatalf("%s should be listening", addr)
	}
	ln.Close()
	if listening(addr) {
		t.Fatalf("%s should be closed", addr)
	}
}
