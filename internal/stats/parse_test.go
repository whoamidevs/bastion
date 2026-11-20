package stats

import (
	"math"
	"strings"
	"testing"
	"time"
)

// ubuntuFixture2 is ubuntuFixture 5 s later with advanced counters.
func ubuntuFixture2() string {
	r := strings.NewReplacer(
		"cpu  100000 500 50000 800000 2000 0 3000 0 0 0", "cpu  101000 500 50500 806000 2000 0 3000 0 0 0",
		"cpu0 50000 250 25000 400000 1000 0 1500 0 0 0", "cpu0 51000 250 25500 402000 1000 0 1500 0 0 0",
		"cpu1 50000 250 25000 400000 1000 0 1500 0 0 0", "cpu1 50000 250 25000 404000 1000 0 1500 0 0 0",
		"eth0: 1000000000 7654321    3    7    0     0          0      1200 500000000 4321000", "eth0: 1000500000 7654921    3    7    0     0          0      1200 500250000 4321400",
		"@@@ time\n1794045600", "@@@ time\n1794045605",
	)
	return r.Replace(ubuntuFixture)
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestParseUbuntuFixture(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	s, err := parseAt(ubuntuFixture, nil, now)
	if err != nil {
		t.Fatal(err)
	}

	// General.
	if s.Hostname != "vps-paris-01" {
		t.Errorf("hostname = %q", s.Hostname)
	}
	if s.Uptime < 76*time.Hour || s.Uptime > 77*time.Hour {
		t.Errorf("uptime = %v", s.Uptime)
	}
	if s.Load != [3]float64{0.42, 0.31, 0.25} {
		t.Errorf("load = %v", s.Load)
	}
	if s.NCPU != 2 {
		t.Errorf("ncpu = %d", s.NCPU)
	}
	if s.Kernel != "6.8.0-45-generic" || s.TZ != "UTC +0000" {
		t.Errorf("kernel/tz = %q %q", s.Kernel, s.TZ)
	}
	if !s.ServerTime.Equal(time.Unix(1794045600, 0)) {
		t.Errorf("server time = %v", s.ServerTime)
	}
	if s.TempC == nil || *s.TempC != 47 {
		t.Errorf("temp = %v", s.TempC)
	}
	if !s.RebootRequired {
		t.Error("reboot required not set")
	}

	// CPU: no previous sample → 0 and a warning, but jiffies retained.
	if s.CPU.Pct != 0 || len(s.CPU.PerCore) != 2 {
		t.Errorf("cpu first sample = %+v", s.CPU)
	}
	if s.CPU.total != 955500 || s.CPU.busy != 153500 || len(s.CPU.cores) != 2 {
		t.Errorf("jiffies = busy %d total %d cores %d", s.CPU.busy, s.CPU.total, len(s.CPU.cores))
	}
	if !hasWarning(s, "cpu: no previous sample") {
		t.Errorf("missing cpu warning: %v", s.Warnings)
	}

	// Memory.
	m := s.Mem
	if m.Total != 4015232*1024 || m.Free != 512000*1024 || m.Available != 2800000*1024 {
		t.Errorf("mem totals = %+v", m)
	}
	if m.Used != (4015232-2800000)*1024 {
		t.Errorf("mem used = %d", m.Used)
	}
	if m.Buffers != 100000*1024 || m.Cached != (2000000+150000)*1024 {
		t.Errorf("buffers/cached = %d %d", m.Buffers, m.Cached)
	}
	if !near(m.UsedPct, 30.27) {
		t.Errorf("mem used pct = %.2f", m.UsedPct)
	}
	if m.SwapTotal != 2097148*1024 || m.SwapUsed != 97148*1024 || !near(m.SwapPct, 4.63) {
		t.Errorf("swap = %+v", m)
	}

	// Disks: tmpfs, /run/*, /snap/*, docker overlay filtered; three remain.
	if len(s.Disks) != 3 {
		t.Fatalf("disks = %+v", s.Disks)
	}
	root := s.Disks[0]
	if root.Mount != "/" || root.FS != "/dev/vda1" || root.Size != 80505336*1024 || root.Used != 23456789*1024 || root.Avail != 57048547*1024 {
		t.Errorf("root disk = %+v", root)
	}
	if root.UsePct != 30 || root.InodePct != 5 {
		t.Errorf("root pct = %v inode %v", root.UsePct, root.InodePct)
	}
	if s.Disks[1].Mount != "/boot/efi" || s.Disks[1].InodePct != 0 {
		t.Errorf("efi = %+v", s.Disks[1])
	}
	if s.Disks[2].Mount != "/data" || s.Disks[2].UsePct != 21 || s.Disks[2].InodePct != 3 {
		t.Errorf("data = %+v", s.Disks[2])
	}

	// Network: lo skipped, eth0 + docker0.
	if len(s.Ifaces) != 2 || s.Ifaces[0].Name != "eth0" || s.Ifaces[1].Name != "docker0" {
		t.Fatalf("ifaces = %+v", s.Ifaces)
	}
	e := s.Ifaces[0]
	if e.RxBytes != 1000000000 || e.TxBytes != 500000000 || e.RxErr != 3 || e.RxDrop != 7 || e.TxErr != 0 || e.TxDrop != 2 {
		t.Errorf("eth0 = %+v", e)
	}
	if e.RxRate != 0 || e.TxRate != 0 {
		t.Errorf("first sample should have zero rates: %+v", e)
	}
	if s.Conns != 17 {
		t.Errorf("conns = %d", s.Conns)
	}

	// Listening ports with owners.
	if len(s.Listening) != 6 {
		t.Fatalf("listening = %+v", s.Listening)
	}
	ssh := s.Listening[0]
	if ssh.Proto != "tcp" || ssh.Addr != "0.0.0.0" || ssh.Port != 22 || ssh.Process != "sshd" || ssh.PID != 812 {
		t.Errorf("ssh port = %+v", ssh)
	}
	if p := s.Listening[1]; p.Port != 53 || p.Process != "systemd-resolve" || p.PID != 601 || p.Addr != "127.0.0.53%lo" {
		t.Errorf("dns = %+v", p)
	}
	if p := s.Listening[2]; p.Port != 443 || p.Process != "nginx" || p.PID != 1402 {
		t.Errorf("nginx = %+v", p)
	}
	if p := s.Listening[3]; p.Addr != "[::]" || p.Port != 22 {
		t.Errorf("v6 ssh = %+v", p)
	}
	if p := s.Listening[4]; p.Port != 5432 || p.Process != "" || p.PID != 0 {
		t.Errorf("postgres (no owner visible) = %+v", p)
	}
	if p := s.Listening[5]; p.Proto != "udp" || p.Port != 68 || p.Process != "dhclient" {
		t.Errorf("udp = %+v", p)
	}

	// Processes.
	if len(s.TopCPU) != 5 || s.TopCPU[0].PID != 1402 || s.TopCPU[0].User != "www-data" || s.TopCPU[0].CPU != 3.5 || s.TopCPU[0].Mem != 1.2 || s.TopCPU[0].Cmd != "nginx" {
		t.Errorf("top cpu = %+v", s.TopCPU)
	}
	if len(s.TopMem) != 5 || s.TopMem[0].Cmd != "postgres" || s.TopMem[0].Mem != 6.4 {
		t.Errorf("top mem = %+v", s.TopMem)
	}

	// Services and containers.
	if len(s.FailedUnits) != 2 || s.FailedUnits[0].Name != "apt-daily.service" || s.FailedUnits[0].Sub != "failed" || s.FailedUnits[0].Desc != "Daily apt download activities" {
		t.Errorf("failed = %+v", s.FailedUnits)
	}
	if len(s.Containers) != 2 || s.Containers[1].Name != "db" || s.Containers[1].Image != "postgres:16" || s.Containers[1].Status != "Up 3 days (healthy)" {
		t.Errorf("containers = %+v", s.Containers)
	}
	if hasWarning(s, "docker: not available") {
		t.Error("docker reported missing although section present")
	}

	// Logins: reboot and wtmp lines skipped; 3 remain.
	if len(s.Logins) != 3 {
		t.Fatalf("logins = %+v", s.Logins)
	}
	if l := s.Logins[0]; l.User != "admin" || l.TTY != "pts/0" || l.From != "203.0.113.5" || l.When != "Mon Nov 17 10:00:00 2026" || !l.Still {
		t.Errorf("login0 = %+v", l)
	}
	if l := s.Logins[1]; l.Still || l.When != "Mon Nov 17 08:00:00 2026" {
		t.Errorf("login1 = %+v", l)
	}
	if l := s.Logins[2]; l.User != "root" || l.TTY != "tty1" || l.From != "" || l.When != "Sun Nov 16 07:00:00 2026" {
		t.Errorf("login2 (no from) = %+v", l)
	}
	if len(s.Sessions) != 2 || s.Sessions[0].User != "admin" || s.Sessions[0].TTY != "pts/0" || s.Sessions[0].From != "203.0.113.5" || s.Sessions[0].Since != "2026-11-17 10:00" {
		t.Errorf("sessions = %+v", s.Sessions)
	}

	// Security.
	f := s.Fail2ban
	if !f.Available || f.Failed != 2 || f.Banned != 3 || f.TotalBanned != 120 || len(f.IPs) != 3 || f.IPs[2] != "203.0.113.77" {
		t.Errorf("fail2ban = %+v", f)
	}
	if s.Updates.Total != 14 || s.Updates.Security != 5 {
		t.Errorf("updates = %+v", s.Updates)
	}
	if s.SSHFailed24h != 23 {
		t.Errorf("ssh failed = %d", s.SSHFailed24h)
	}
	if hasWarning(s, "truncated") {
		t.Errorf("unexpected truncation warning: %v", s.Warnings)
	}
}

func TestParseDeltas(t *testing.T) {
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	prev, err := parseAt(ubuntuFixture, nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	cur, err := parseAt(ubuntuFixture2(), prev, t0.Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	// busy +1500 of total +7500 → 20 %.
	if !near(cur.CPU.Pct, 20) {
		t.Errorf("cpu pct = %.3f, want 20", cur.CPU.Pct)
	}
	if len(cur.CPU.PerCore) != 2 || !near(cur.CPU.PerCore[0], 42.857) || cur.CPU.PerCore[1] != 0 {
		t.Errorf("per core = %v", cur.CPU.PerCore)
	}
	if hasWarning(cur, "cpu: no previous sample") {
		t.Error("cpu warning present on second sample")
	}
	// eth0: +500 000 B rx, +250 000 B tx over 5 s.
	e := cur.Ifaces[0]
	if e.Name != "eth0" || !near(e.RxRate, 100000) || !near(e.TxRate, 50000) {
		t.Errorf("eth0 rates = %+v", e)
	}
	// docker0 unchanged → 0 rates.
	if d := cur.Ifaces[1]; d.RxRate != 0 || d.TxRate != 0 {
		t.Errorf("docker0 rates = %+v", d)
	}
	if !cur.ServerTime.Equal(time.Unix(1794045605, 0)) {
		t.Errorf("server time = %v", cur.ServerTime)
	}
}

func TestParseDegraded(t *testing.T) {
	// Minimal box: no docker, no fail2ban, ss -s fallback, netstat listen,
	// no @@@ end (connection dropped mid-way).
	raw := `@@@ hostname
tiny
@@@ conns
Total: 50
TCP:   15 (estab 4, closed 2, orphaned 0, timewait 1)
@@@ listen
Active Internet connections (only servers)
Proto Recv-Q Send-Q Local Address           Foreign Address         State       PID/Program name
tcp        0      0 0.0.0.0:22              0.0.0.0:*               LISTEN      812/sshd: /usr/sbin
tcp6       0      0 :::80                   :::*                    LISTEN      1400/nginx
udp        0      0 0.0.0.0:123             0.0.0.0:*                           700/chronyd
@@@ updates
@@@ garbage line without section header
`
	s, err := Parse(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Conns != 4 {
		t.Errorf("conns from ss -s = %d", s.Conns)
	}
	if len(s.Listening) != 3 {
		t.Fatalf("netstat listen = %+v", s.Listening)
	}
	if p := s.Listening[0]; p.Port != 22 || p.PID != 812 || p.Process != "sshd:" {
		t.Errorf("netstat ssh = %+v", p)
	}
	if p := s.Listening[1]; p.Proto != "tcp" || p.Addr != "::" || p.Port != 80 || p.Process != "nginx" || p.PID != 1400 {
		t.Errorf("netstat v6 = %+v", p)
	}
	if p := s.Listening[2]; p.Proto != "udp" || p.Port != 123 || p.Process != "chronyd" {
		t.Errorf("netstat udp = %+v", p)
	}
	for _, w := range []string{"docker: not available", "fail2ban: not available", "truncated", "cpu: /proc/stat unavailable", "updates: package manager"} {
		if !hasWarning(s, w) {
			t.Errorf("missing warning %q in %v", w, s.Warnings)
		}
	}
	if s.Fail2ban.Available {
		t.Error("fail2ban should be unavailable")
	}
	if _, err := Parse("command not found\n", nil); err == nil {
		t.Error("expected error for non-probe output")
	}
}

func TestScriptHasNoBashisms(t *testing.T) {
	for _, sc := range []struct{ name, body string }{{"Script", Script}, {"EnvScript", EnvScript}} {
		// "[[ " / " ]]" are the bash test builtin; bare "[[" is skipped because
		// "[[:space:]]" is a legitimate POSIX character class.
		for _, bad := range []string{"[[ ", " ]]", "declare", "pipefail", "function ", "$'", "&>", "<<<", "echo -e", "source "} {
			if strings.Contains(sc.body, bad) {
				t.Errorf("%s contains bashism %q", sc.name, bad)
			}
		}
		if !strings.HasSuffix(strings.TrimSpace(sc.body), "main </dev/null") {
			t.Errorf("%s must end by running main with stdin from /dev/null", sc.name)
		}
		if !strings.Contains(sc.body, "sec end") {
			t.Errorf("%s does not emit @@@ end", sc.name)
		}
	}
	// Every section the parser knows about is produced by the probe.
	for _, name := range []string{"hostname", "uptime", "loadavg", "ncpu", "stat", "meminfo", "df", "df_inodes", "netdev", "conns", "listen", "ps_cpu", "ps_mem", "failed", "docker", "last", "who", "f2b", "updates", "reboot", "temp", "kernel", "tz", "time", "ssh_failed"} {
		if !strings.Contains(Script, "sec "+name+"\n") {
			t.Errorf("Script lacks section %q", name)
		}
	}
}

func TestFormat(t *testing.T) {
	cases := []struct{ got, want string }{
		{Bytes(0), "0 B"}, {Bytes(1023), "1023 B"}, {Bytes(1536), "1.5 KiB"},
		{Bytes(1610612736), "1.5 GiB"}, {Bytes(4015232 * 1024), "3.8 GiB"},
		{Rate(0), "0 B/s"}, {Rate(100000), "97.7 KB/s"}, {Rate(5 * 1024 * 1024), "5.0 MB/s"},
		{Dur(76*time.Hour + 50*time.Minute), "3d 4h"}, {Dur(4*time.Hour + 12*time.Minute), "4h 12m"},
		{Dur(12*time.Minute + 30*time.Second), "12m"}, {Dur(45 * time.Second), "45s"},
		{Pct(42.345), "42.3%"}, {Pct(0), "0.0%"}, {Pct(100), "100.0%"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q want %q", c.got, c.want)
		}
	}
}

func hasWarning(s *Snapshot, substr string) bool {
	for _, w := range s.Warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func TestParseFailedKeepsLeadingX(t *testing.T) {
	var s Snapshot
	s.parseFailed("× xrdp.service loaded failed failed xrdp daemon\nxinetd.service loaded failed failed xinetd\n")
	if len(s.FailedUnits) != 2 || s.FailedUnits[0].Name != "xrdp.service" || s.FailedUnits[1].Name != "xinetd.service" {
		t.Fatalf("failed = %+v", s.FailedUnits)
	}
}
