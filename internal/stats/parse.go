package stats

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNoSections is returned when raw does not look like Script output at all.
var ErrNoSections = errors.New("stats: no sections found in probe output")

// Parse turns raw Script output into a Snapshot. prev (may be nil) supplies
// the jiffies and byte counters needed for CPU percent and network rates.
// Parsing is defensive: unknown or missing sections are ignored and bad lines
// are skipped; problems are reported in Snapshot.Warnings rather than errors.
func Parse(raw string, prev *Snapshot) (*Snapshot, error) {
	return parseAt(raw, prev, time.Now())
}

// parseAt is Parse with an injectable clock (for deterministic rate tests).
func parseAt(raw string, prev *Snapshot, now time.Time) (*Snapshot, error) {
	secs, ended := splitSections(raw)
	if len(secs) == 0 {
		return nil, ErrNoSections
	}
	s := &Snapshot{Time: now}
	if !ended {
		s.warn("probe output truncated (no @@@ end)")
	}

	s.Hostname = firstLine(secs["hostname"])
	s.parseUptime(secs["uptime"])
	s.parseLoad(secs["loadavg"])
	s.NCPU = atoi(firstLine(secs["ncpu"]))
	s.parseStat(secs["stat"], prev)
	s.parseMeminfo(secs["meminfo"])
	s.parseDisks(secs["df"], secs["df_inodes"])
	s.parseNetdev(secs["netdev"], prev)
	s.parseConns(secs["conns"])
	s.parseListen(secs["listen"])
	s.TopCPU = parseProcs(secs["ps_cpu"])
	s.TopMem = parseProcs(secs["ps_mem"])
	if len(s.TopCPU) == 0 && len(s.TopMem) == 0 {
		s.warn("ps: no process data")
	}
	s.parseFailed(secs["failed"])
	if d, ok := secs["docker"]; ok {
		s.parseDocker(d)
	} else {
		s.warn("docker: not available")
	}
	s.parseLast(secs["last"])
	s.parseWho(secs["who"])
	if f, ok := secs["f2b"]; ok {
		s.parseFail2ban(f)
	} else {
		s.warn("fail2ban: not available")
	}
	s.parseUpdates(secs["updates"])
	s.RebootRequired = strings.TrimSpace(secs["reboot"]) == "1"
	if t := firstLine(secs["temp"]); t != "" {
		if v, err := strconv.ParseFloat(t, 64); err == nil {
			c := v / 1000
			s.TempC = &c
		}
	}
	s.Kernel = firstLine(secs["kernel"])
	s.TZ = firstLine(secs["tz"])
	if v := atoi64(firstLine(secs["time"])); v > 0 {
		s.ServerTime = time.Unix(v, 0).UTC()
	}
	s.SSHFailed24h = atoi(firstLine(secs["ssh_failed"]))
	return s, nil
}

func (s *Snapshot) warn(msg string) { s.Warnings = append(s.Warnings, msg) }

// splitSections breaks the probe output into name → body. The second result
// reports whether the terminating "@@@ end" marker was seen.
func splitSections(raw string) (map[string]string, bool) {
	out := map[string]string{}
	var name string
	var body []string
	flush := func() {
		if name != "" {
			out[name] = strings.Join(body, "\n")
		}
		body = body[:0]
	}
	ended := false
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "@@@ ") {
			flush()
			name = strings.TrimSpace(line[4:])
			if name == "end" {
				ended = true
				name = ""
			}
			continue
		}
		if name != "" {
			body = append(body, line)
		}
	}
	flush()
	return out, ended
}

// --- general ---------------------------------------------------------------

func (s *Snapshot) parseUptime(sec string) {
	f := strings.Fields(sec)
	if len(f) == 0 {
		return
	}
	if v, err := strconv.ParseFloat(f[0], 64); err == nil {
		s.Uptime = time.Duration(v * float64(time.Second))
	}
}

func (s *Snapshot) parseLoad(sec string) {
	f := strings.Fields(sec)
	for i := 0; i < 3 && i < len(f); i++ {
		s.Load[i], _ = strconv.ParseFloat(f[i], 64)
	}
}

// parseStat reads the "cpu" lines of /proc/stat and computes utilisation as
// the delta against prev. busy = user+nice+system+irq+softirq+steal,
// idle = idle+iowait.
func (s *Snapshot) parseStat(sec string, prev *Snapshot) {
	for _, line := range lines(sec) {
		f := strings.Fields(line)
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var vals [10]uint64
		for i := 1; i < len(f) && i <= 10; i++ {
			vals[i-1], _ = strconv.ParseUint(f[i], 10, 64)
		}
		idle := vals[3] + vals[4]
		busy := vals[0] + vals[1] + vals[2] + vals[5] + vals[6] + vals[7]
		j := jiffies{busy: busy, total: busy + idle}
		if f[0] == "cpu" {
			s.CPU.busy, s.CPU.total = j.busy, j.total
		} else {
			s.CPU.cores = append(s.CPU.cores, j)
		}
	}
	if s.CPU.total == 0 {
		s.warn("cpu: /proc/stat unavailable")
		return
	}
	if prev == nil || prev.CPU.total == 0 {
		s.warn("cpu: no previous sample, percent unknown")
		s.CPU.PerCore = make([]float64, len(s.CPU.cores))
		return
	}
	s.CPU.Pct = pctDelta(prev.CPU.busy, prev.CPU.total, s.CPU.busy, s.CPU.total)
	s.CPU.PerCore = make([]float64, len(s.CPU.cores))
	for i, c := range s.CPU.cores {
		if i < len(prev.CPU.cores) {
			p := prev.CPU.cores[i]
			s.CPU.PerCore[i] = pctDelta(p.busy, p.total, c.busy, c.total)
		}
	}
}

func pctDelta(prevBusy, prevTotal, busy, total uint64) float64 {
	if total <= prevTotal || busy < prevBusy {
		return 0
	}
	return 100 * float64(busy-prevBusy) / float64(total-prevTotal)
}

func (s *Snapshot) parseMeminfo(sec string) {
	kv := map[string]uint64{}
	for _, line := range lines(sec) {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		if len(f) > 1 && f[1] == "kB" {
			n *= 1024
		}
		kv[strings.TrimSpace(k)] = n
	}
	m := &s.Mem
	m.Total = kv["MemTotal"]
	m.Free = kv["MemFree"]
	m.Available = kv["MemAvailable"]
	m.Cached = kv["Cached"] + kv["SReclaimable"]
	m.Buffers = kv["Buffers"]
	m.SwapTotal = kv["SwapTotal"]
	if m.Total == 0 {
		s.warn("mem: /proc/meminfo unavailable")
		return
	}
	switch {
	case m.Available > 0 && m.Available <= m.Total:
		m.Used = m.Total - m.Available
	default:
		m.Used = m.Total - m.Free - m.Buffers - m.Cached
	}
	m.UsedPct = 100 * float64(m.Used) / float64(m.Total)
	if m.SwapTotal > 0 {
		if sf := kv["SwapFree"]; sf <= m.SwapTotal {
			m.SwapUsed = m.SwapTotal - sf
		}
		m.SwapPct = 100 * float64(m.SwapUsed) / float64(m.SwapTotal)
	}
}

// --- disks -----------------------------------------------------------------

var pseudoFS = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "squashfs": true, "udev": true,
	"efivarfs": true, "none": true, "proc": true, "sysfs": true,
	"cgroup": true, "cgroup2": true, "devpts": true, "mqueue": true,
	"debugfs": true, "tracefs": true, "securityfs": true, "pstore": true,
	"bpf": true, "configfs": true, "fusectl": true, "hugetlbfs": true,
	"ramfs": true, "autofs": true, "binfmt_misc": true, "nsfs": true,
}

func skipDisk(fs, mount string) bool {
	if pseudoFS[fs] {
		return true
	}
	if fs == "overlay" || fs == "shm" {
		// Container layers; keep a genuine overlay root (e.g. inside a container).
		return strings.Contains(mount, "/docker/") || strings.Contains(mount, "/containers/") ||
			strings.Contains(mount, "/containerd/") || strings.Contains(mount, "/podman/")
	}
	for _, p := range []string{"/snap/", "/run/", "/sys/", "/proc/", "/dev/"} {
		if strings.HasPrefix(mount, p) {
			return true
		}
	}
	return false
}

// parseDisks reads `df -P -k` and merges inode percent from `df -P -i`.
func (s *Snapshot) parseDisks(df, dfi string) {
	inodes := map[string]float64{}
	for _, line := range lines(dfi) {
		f := strings.Fields(line)
		// Filesystem Inodes IUsed IFree IUse% Mounted on
		if len(f) < 6 || !strings.HasSuffix(f[4], "%") {
			continue
		}
		p, err := strconv.ParseFloat(strings.TrimSuffix(f[4], "%"), 64)
		if err != nil {
			continue
		}
		inodes[strings.Join(f[5:], " ")] = p
	}
	for _, line := range lines(df) {
		f := strings.Fields(line)
		// Filesystem 1024-blocks Used Available Capacity Mounted on
		if len(f) < 6 || !strings.HasSuffix(f[4], "%") {
			continue
		}
		mount := strings.Join(f[5:], " ")
		if skipDisk(f[0], mount) {
			continue
		}
		size, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		used, _ := strconv.ParseUint(f[2], 10, 64)
		avail, _ := strconv.ParseUint(f[3], 10, 64)
		pct, _ := strconv.ParseFloat(strings.TrimSuffix(f[4], "%"), 64)
		s.Disks = append(s.Disks, Disk{
			Mount: mount, FS: f[0],
			Size: size * 1024, Used: used * 1024, Avail: avail * 1024,
			UsePct: pct, InodePct: inodes[mount],
		})
	}
	if len(s.Disks) == 0 {
		s.warn("disk: no filesystems reported")
	}
}

// --- network ---------------------------------------------------------------

func (s *Snapshot) parseNetdev(sec string, prev *Snapshot) {
	var dt float64
	prevIf := map[string]Iface{}
	if prev != nil {
		dt = s.Time.Sub(prev.Time).Seconds()
		for _, i := range prev.Ifaces {
			prevIf[i.Name] = i
		}
	}
	for _, line := range lines(sec) {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if name == "" || name == "lo" || len(f) < 12 {
			continue
		}
		var v [12]uint64
		bad := false
		for i := range v {
			var err error
			if v[i], err = strconv.ParseUint(f[i], 10, 64); err != nil {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		// rx: bytes packets errs drop fifo frame compressed multicast
		// tx: bytes packets errs drop ...
		ifc := Iface{Name: name, RxBytes: v[0], RxErr: v[2], RxDrop: v[3], TxBytes: v[8], TxErr: v[10], TxDrop: v[11]}
		if p, ok := prevIf[name]; ok && dt > 0 {
			if ifc.RxBytes >= p.RxBytes {
				ifc.RxRate = float64(ifc.RxBytes-p.RxBytes) / dt
			}
			if ifc.TxBytes >= p.TxBytes {
				ifc.TxRate = float64(ifc.TxBytes-p.TxBytes) / dt
			}
		}
		s.Ifaces = append(s.Ifaces, ifc)
	}
}

var reEstab = regexp.MustCompile(`estab(?:lished)?\D+(\d+)`)

// parseConns accepts either a bare count (from /proc/net/tcp) or `ss -s`.
func (s *Snapshot) parseConns(sec string) {
	t := strings.TrimSpace(sec)
	if t == "" {
		return
	}
	if n, err := strconv.Atoi(firstLine(t)); err == nil {
		s.Conns = n
		return
	}
	if m := reEstab.FindStringSubmatch(t); m != nil {
		s.Conns, _ = strconv.Atoi(m[1])
	}
}

var reProc = regexp.MustCompile(`\(\("([^"]*)",pid=(\d+)`)

// parseListen handles `ss -Hltnup` and, as a fallback, `netstat -ltnup`.
func (s *Snapshot) parseListen(sec string) {
	seen := map[string]bool{}
	for _, line := range lines(sec) {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		proto := strings.TrimSuffix(f[0], "6")
		if proto != "tcp" && proto != "udp" {
			continue
		}
		var p Port
		p.Proto = proto
		if _, err := strconv.Atoi(f[1]); err == nil {
			// netstat: Proto Recv-Q Send-Q Local Foreign [State] PID/Program
			p.Addr, p.Port = splitHostPort(f[3])
			for _, x := range f[5:] {
				if pid, name, ok := strings.Cut(x, "/"); ok {
					p.PID, _ = strconv.Atoi(pid)
					p.Process = name
					break
				}
			}
		} else {
			// ss: Netid State Recv-Q Send-Q Local Peer [Process]
			if len(f) < 6 {
				continue
			}
			p.Addr, p.Port = splitHostPort(f[4])
			if m := reProc.FindStringSubmatch(line); m != nil {
				p.Process = m[1]
				p.PID, _ = strconv.Atoi(m[2])
			}
		}
		if p.Port == 0 {
			continue
		}
		key := p.Proto + "|" + p.Addr + "|" + strconv.Itoa(p.Port)
		if seen[key] {
			continue
		}
		seen[key] = true
		s.Listening = append(s.Listening, p)
	}
}

// splitHostPort splits "0.0.0.0:22", "[::]:22", "*:22", ":::22" into address and port.
func splitHostPort(s string) (string, int) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return s, 0
	}
	port, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return s, 0
	}
	addr := s[:i]
	if addr == "" {
		addr = "*"
	}
	return addr, port
}

// --- processes & services --------------------------------------------------

func parseProcs(sec string) []Proc {
	var out []Proc
	for _, line := range lines(sec) {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue // header
		}
		cpu, _ := strconv.ParseFloat(f[2], 64)
		mem, _ := strconv.ParseFloat(f[3], 64)
		out = append(out, Proc{PID: pid, User: f[1], CPU: cpu, Mem: mem, Cmd: strings.Join(f[4:], " ")})
	}
	return out
}

func (s *Snapshot) parseFailed(sec string) {
	for _, line := range lines(sec) {
		line = strings.TrimLeft(line, "●×* ") // status markers, not the letter x (xrdp, xinetd)
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		u := Unit{Name: f[0], Load: f[1], Active: f[2], Sub: f[3]}
		if len(f) > 4 {
			u.Desc = strings.Join(f[4:], " ")
		}
		s.FailedUnits = append(s.FailedUnits, u)
	}
}

func (s *Snapshot) parseDocker(sec string) {
	for _, line := range lines(sec) {
		f := strings.Split(line, "\t")
		if len(f) < 3 || strings.TrimSpace(f[0]) == "" {
			continue
		}
		s.Containers = append(s.Containers, Container{Name: f[0], Image: f[1], Status: strings.TrimSpace(f[2])})
	}
}

// --- logins ----------------------------------------------------------------

var weekdays = map[string]bool{"Mon": true, "Tue": true, "Wed": true, "Thu": true, "Fri": true, "Sat": true, "Sun": true}

// parseLast is a best-effort reader of `last -w -F`:
//
//	root pts/0 203.0.113.5 Mon Nov 17 10:00:00 2026   still logged in
//	root pts/1 203.0.113.5 Mon Nov 17 08:00:00 2026 - Mon Nov 17 09:12:00 2026  (01:12)
//	admin tty1              Mon Nov 17 07:00:00 2026 - down   (00:30)
func (s *Snapshot) parseLast(sec string) {
	for _, line := range lines(sec) {
		f := strings.Fields(line)
		if len(f) < 7 || f[0] == "reboot" || f[0] == "shutdown" || f[0] == "wtmp" || f[0] == "btmp" {
			continue
		}
		l := Login{User: f[0], TTY: f[1]}
		i := 2
		if !weekdays[f[i]] {
			l.From = f[i]
			i++
		}
		if i+5 > len(f) || !weekdays[f[i]] {
			continue
		}
		l.When = strings.Join(f[i:i+5], " ")
		l.Still = strings.Contains(line, "still logged in")
		s.Logins = append(s.Logins, l)
	}
}

// parseWho reads `who`: user tty YYYY-MM-DD HH:MM (from).
func (s *Snapshot) parseWho(sec string) {
	for _, line := range lines(sec) {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		se := Session{User: f[0], TTY: f[1], Since: f[2] + " " + f[3]}
		for _, x := range f[4:] {
			if strings.HasPrefix(x, "(") {
				se.From = strings.Trim(x, "()")
			}
		}
		s.Sessions = append(s.Sessions, se)
	}
}

// --- security --------------------------------------------------------------

func (s *Snapshot) parseFail2ban(sec string) {
	if !strings.Contains(sec, "Status for the jail") {
		s.warn("fail2ban: status unreadable (needs root)")
		return
	}
	s.Fail2ban.Available = true
	for _, line := range lines(sec) {
		line = strings.TrimLeft(line, "|`- \t")
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Currently failed":
			s.Fail2ban.Failed = atoi(v)
		case "Currently banned":
			s.Fail2ban.Banned = atoi(v)
		case "Total banned":
			s.Fail2ban.TotalBanned = atoi(v)
		case "Banned IP list":
			s.Fail2ban.IPs = strings.Fields(v)
		}
	}
}

func (s *Snapshot) parseUpdates(sec string) {
	f := strings.Fields(sec)
	if len(f) == 0 {
		s.warn("updates: package manager not recognised")
		return
	}
	s.Updates.Total = atoi(f[0])
	if len(f) > 1 {
		s.Updates.Security = atoi(f[1])
	}
}

// --- helpers ---------------------------------------------------------------

func lines(sec string) []string {
	if sec == "" {
		return nil
	}
	out := strings.Split(sec, "\n")
	for i := range out {
		out[i] = strings.TrimRight(out[i], "\r")
	}
	return out
}

func firstLine(sec string) string {
	for _, l := range lines(sec) {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return ""
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

// ParseListening parses `ss -Hltnup` (or netstat) output into listening ports;
// the same parser the stats probe uses, for callers with their own probe.
func ParseListening(sec string) []Port {
	var s Snapshot
	s.parseListen(sec)
	return s.Listening
}
