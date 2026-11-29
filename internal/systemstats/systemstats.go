// Package systemstats collects non-sensitive host telemetry for local clients.
package systemstats

import (
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
)

// Snapshot returns a best-effort view of the device. Values whose source is
// unavailable on the current platform are nil rather than treated as errors.
func Snapshot() map[string]any {
	s := map[string]any{"cpu_temp_c": nil, "mem_total_mb": nil, "mem_used_mb": nil, "mem_pct": nil, "uptime": nil, "uptime_s": nil, "ip": nil}
	if raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64); err == nil {
			s["cpu_temp_c"] = math.Round(v/100) / 10
		}
	}
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		mem := map[string]float64{}
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				v, _ := strconv.ParseFloat(f[1], 64)
				mem[f[0]] = v
			}
		}
		if total := mem["MemTotal:"]; total > 0 {
			used := total - mem["MemAvailable:"]
			s["mem_total_mb"] = math.Round(total / 1024)
			s["mem_used_mb"] = math.Round(used / 1024)
			s["mem_pct"] = math.Round(used / total * 100)
		}
	}
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		f := strings.Fields(string(raw))
		if len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				seconds := int(v)
				s["uptime_s"] = seconds
				s["uptime"] = fmt.Sprintf("%dh%02dm", seconds/3600, (seconds%3600)/60)
			}
		}
	}
	if interfaces, err := net.Interfaces(); err == nil {
		for _, i := range interfaces {
			if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := i.Addrs()
			for _, a := range addrs {
				if addr, ok := a.(*net.IPNet); ok && addr.IP.To4() != nil {
					s["ip"] = addr.IP.String()
					return s
				}
			}
		}
	}
	return s
}
