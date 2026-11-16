package stats

import (
	"fmt"
	"time"
)

// Bytes renders a byte count with binary units and one decimal ("1.5 GiB").
func Bytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	v := float64(b)
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	i := -1
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// Rate renders bytes per second ("12.3 KB/s", "1.2 MB/s").
func Rate(bps float64) string {
	if bps < 0 {
		bps = 0
	}
	const unit = 1024
	if bps < unit {
		return fmt.Sprintf("%.0f B/s", bps)
	}
	units := []string{"KB/s", "MB/s", "GB/s", "TB/s"}
	i := -1
	for bps >= unit && i < len(units)-1 {
		bps /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", bps, units[i])
}

// Dur renders a duration coarsely: "3d 4h", "4h 12m", "12m", "45s".
func Dur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, mins)
	case mins > 0:
		return fmt.Sprintf("%dm", mins)
	default:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
}

// Pct renders a percentage with one decimal ("42.3%").
func Pct(p float64) string {
	if p < 0 {
		p = 0
	}
	return fmt.Sprintf("%.1f%%", p)
}
