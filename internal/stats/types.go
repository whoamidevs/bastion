package stats

import "time"

// Snapshot is one parsed poll of the server. Byte quantities are uint64,
// percentages are 0..100 float64. Fields that the server could not report are
// left at their zero value and explained in Warnings.
type Snapshot struct {
	// Time is the local wall-clock moment the sample was parsed; rates are
	// computed against the previous snapshot's Time.
	Time time.Time
	// ServerTime is the server's own UTC clock (from `date -u +%s`).
	ServerTime time.Time

	Hostname string
	Uptime   time.Duration
	Load     [3]float64
	NCPU     int

	CPU    CPUStat
	Mem    MemStat
	Disks  []Disk
	Ifaces []Iface

	// Conns is the number of established TCP connections.
	Conns     int
	Listening []Port

	TopCPU []Proc
	TopMem []Proc

	FailedUnits []Unit
	Containers  []Container

	Logins   []Login
	Sessions []Session
	Fail2ban Fail2banStat
	Updates  UpdateStat

	RebootRequired bool
	// TempC is the first thermal zone in Celsius, nil when none is exposed.
	TempC  *float64
	Kernel string
	TZ     string
	// SSHFailed24h counts "Failed password" events in the last 24 hours.
	SSHFailed24h int

	// Warnings are parser notes such as "docker: not available".
	Warnings []string
}

// CPUStat is aggregate and per-core utilisation computed as a delta of
// busy/total jiffies between two consecutive snapshots.
type CPUStat struct {
	Pct     float64
	PerCore []float64

	// Raw jiffies kept for the next delta.
	busy, total uint64
	cores       []jiffies
}

type jiffies struct{ busy, total uint64 }

// MemStat is /proc/meminfo in bytes.
type MemStat struct {
	Total, Used, Free, Available, Cached, Buffers uint64
	SwapTotal, SwapUsed                           uint64
	UsedPct, SwapPct                              float64
}

// Disk is one real filesystem (pseudo-filesystems are filtered out).
type Disk struct {
	Mount, FS         string
	Size, Used, Avail uint64
	UsePct, InodePct  float64
}

// Iface is a network interface with counters and rates against the previous
// snapshot (bytes per second; zero on the first sample).
type Iface struct {
	Name                                           string
	RxBytes, TxBytes, RxErr, TxErr, RxDrop, TxDrop uint64
	RxRate, TxRate                                 float64
}

// Port is a listening socket and, when visible, its owning process.
type Port struct {
	Proto, Addr string
	Port        int
	Process     string
	PID         int
}

// Proc is one row of the top-N process lists.
type Proc struct {
	PID      int
	User     string
	CPU, Mem float64
	Cmd      string
}

// Unit is a systemd unit in failed state.
type Unit struct {
	Name, Load, Active, Sub, Desc string
}

// Container is a running Docker container.
type Container struct {
	Name, Image, Status string
}

// Login is one `last` record.
type Login struct {
	User, TTY, From, When string
	Still                 bool
}

// Session is one `who` record (currently logged-in user).
type Session struct {
	User, TTY, From, Since string
}

// Fail2banStat summarises the sshd jail. Available is false when the
// fail2ban-client tool is missing or its socket could not be read.
type Fail2banStat struct {
	Available   bool
	Banned      int
	TotalBanned int
	Failed      int
	IPs         []string
}

// UpdateStat counts upgradable packages reported by the package manager.
type UpdateStat struct {
	Total, Security int
}
