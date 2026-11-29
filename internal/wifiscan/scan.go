// Package wifiscan returns nearby access points with data appropriate for a
// credential picker. It deliberately uses `iw` rather than a signal-percent
// abstraction so callers receive RSSI in dBm.
package wifiscan

import (
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

type AccessPoint struct {
	SSID             string  `json:"ssid"`
	PasswordRequired bool    `json:"password_required"`
	RSSI             float64 `json:"rssi"`
}

func Scan(interfaceName string) ([]AccessPoint, error) {
	out, err := exec.Command("iw", "dev", interfaceName, "scan").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("iw dev %s scan: %s", interfaceName, strings.TrimSpace(string(out)))
	}
	return Parse(out), nil
}

func Parse(raw []byte) []AccessPoint {
	type candidate struct {
		ssid   string
		rssi   float64
		have   bool
		secure bool
	}
	best := map[string]AccessPoint{}
	var current candidate
	flush := func() {
		if current.ssid == "" || !current.have {
			return
		}
		ap := AccessPoint{SSID: current.ssid, PasswordRequired: current.secure, RSSI: current.rssi}
		if prior, ok := best[ap.SSID]; !ok || ap.RSSI > prior.RSSI {
			best[ap.SSID] = ap
		}
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "BSS ") {
			flush()
			current = candidate{}
			continue
		}
		if strings.HasPrefix(trimmed, "SSID:") {
			current.ssid = strings.TrimSpace(strings.TrimPrefix(trimmed, "SSID:"))
			continue
		}
		if strings.HasPrefix(trimmed, "signal:") {
			fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(trimmed, "signal:")))
			if len(fields) > 0 {
				if rssi, err := strconv.ParseFloat(fields[0], 64); err == nil {
					current.rssi, current.have = rssi, true
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "RSN:") || strings.HasPrefix(trimmed, "WPA:") || strings.Contains(trimmed, "Privacy") {
			current.secure = true
		}
	}
	flush()
	result := make([]AccessPoint, 0, len(best))
	for _, ap := range best {
		result = append(result, ap)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].RSSI == result[j].RSSI {
			return result[i].SSID < result[j].SSID
		}
		return result[i].RSSI > result[j].RSSI
	})
	return result
}
