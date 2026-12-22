// Command fakesshd is a DEVELOPER tool: a local SSH server that accepts a
// password or key, runs commands through /bin/sh and replays Linux fixtures
// for Bastion's collector scripts so the TUI can be exercised on a Mac without
// a Linux VM. Never use it for anything else.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"

	"bastion/internal/sshtest"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:2222", "listen address")
	pass := flag.String("password", "secret", "accepted password for user root")
	keyFile := flag.String("authorized-key", "", "public key file to accept")
	fixtures := flag.String("fixtures", "internal/sshtest/fixtures", "fixture directory")
	profile := flag.String("profile", "fresh", "security fixture: fresh | hardened")
	fakeRoot := flag.Bool("fake-root", true, "answer `id -u` with 0 so root-only playbooks can be planned")
	hostKeyOut := flag.String("hostkey-out", "", "write the host public key (authorized_keys format) to this file")
	flag.Parse()

	var keys []ssh.PublicKey
	if *keyFile != "" {
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		k, _, _, _, err := ssh.ParseAuthorizedKey(b)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		keys = append(keys, k)
	}
	load := func(name string) string {
		b, err := os.ReadFile(filepath.Join(*fixtures, name))
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture:", err)
			os.Exit(1)
		}
		return string(b)
	}
	statsFx, envFx, secFx := load("stats-ubuntu.txt"), load("env-ubuntu.txt"), load("security-"+*profile+".txt")
	base, _ := os.MkdirTemp("", "bastion-fake-")
	fmt.Fprintln(os.Stderr, "fake /var/backups/bastion →", base)

	hook := func(cmd string, stdin []byte) (string, int, bool) {
		s := string(stdin)
		if out, code, ok := cryptFixture(cmd, stdin); ok {
			return out, code, true
		}
		if out, ok := dockerFixture(s); ok {
			return out, 0, true
		}
		switch {
		case strings.Contains(s, "Bastion security audit collector"):
			return secFx, 0, true
		}
		if out, ok := auditFixture(s); ok {
			return out, 0, true
		}
		switch {
		case strings.Contains(s, "@@@ meminfo") || strings.Contains(s, "sec meminfo") || strings.Contains(s, "meminfo"):
			if strings.Contains(s, "os_release") {
				return envFx, 0, true
			}
			return statsFx, 0, true
		case strings.Contains(s, "os_release"):
			return envFx, 0, true
		}
		if *fakeRoot && strings.TrimSpace(cmd) == "id -u" {
			return "0\n", 0, true
		}
		if strings.Contains(cmd, "journalctl") {
			return fakeJournal, 0, true
		}
		return "", 0, false
	}
	srv, err := sshtest.Start(sshtest.Options{Addr: *addr, Password: *pass, AllowedKeys: keys, Hook: hook,
		Env:     []string{"SSH_CONNECTION=203.0.113.7 51234 10.0.0.1 22"},
		Rewrite: func(c string) string { return strings.ReplaceAll(c, "/var/backups/bastion", base) }})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("fakesshd listening on %s\nhost key %s\nlogin: root / %s\n", srv.Addr, srv.Fingerprint, *pass)
	if *hostKeyOut != "" {
		if err := os.WriteFile(*hostKeyOut, ssh.MarshalAuthorizedKey(srv.HostKey), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
	srv.Close()
}

const fakeJournal = `2026-11-17T10:00:01+0000 web-1 systemd[1]: Started OpenBSD Secure Shell server.
2026-11-17T10:01:12+0000 web-1 sshd[812]: Accepted publickey for root from 203.0.113.7 port 51234 ssh2: ED25519 SHA256:abc
2026-11-17T10:02:40+0000 web-1 sshd[901]: Failed password for invalid user admin from 45.33.12.9 port 40112 ssh2
2026-11-17T10:02:41+0000 web-1 sshd[901]: Failed password for invalid user admin from 45.33.12.9 port 40112 ssh2
2026-11-17T10:03:00+0000 web-1 kernel: [UFW BLOCK] IN=eth0 OUT= SRC=45.33.12.9 DST=10.0.0.1 PROTO=TCP DPT=23
2026-11-17T10:05:17+0000 web-1 systemd[1]: nginx.service: Main process exited, code=exited, status=1/FAILURE
2026-11-17T10:05:17+0000 web-1 systemd[1]: nginx.service: Failed with result 'exit-code'.
2026-11-17T10:06:00+0000 web-1 CRON[1200]: (root) CMD (command -v debian-sa1 > /dev/null && debian-sa1 1 1)
2026-11-17T10:07:33+0000 web-1 unattended-upgrade[1300]: Packages that will be upgraded: openssl libssl3
2026-11-17T10:08:00+0000 web-1 sshd[1400]: warning: /etc/ssh/sshd_config.d/50-cloud-init.conf line 1: PasswordAuthentication yes
`
