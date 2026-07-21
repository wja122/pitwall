package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"
)

var startTime time.Time

// startServer listens on :7474 and handles /handoff, /status, and /reboot.
// Closing done from outside causes handoff; calling /handoff closes done.
func startServer(done chan struct{}, launched time.Time) {
	startTime = launched

	mux := http.NewServeMux()

	mux.HandleFunc("/handoff", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		select {
		case <-done:
			// already closed
		default:
			close(done)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		hostname, _ := os.Hostname()
		json.NewEncoder(w).Encode(map[string]any{
			"uptime_seconds": int(time.Since(startTime).Seconds()),
			"ip":             getLocalIP(),
			"hostname":       hostname,
			"started_at":     startTime.Format(time.RFC3339),
		})
	})

	mux.HandleFunc("/reboot", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		fmt.Fprintln(w, "rebooting")
		go func() {
			time.Sleep(200 * time.Millisecond)
			_ = syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART)
		}()
	})

	_ = http.ListenAndServe(":7474", mux)
}

// getLocalIP returns the first non-loopback IPv4 address, or "no IP".
func getLocalIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "no IP"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok {
				if ip4 := ipnet.IP.To4(); ip4 != nil {
					return ip4.String()
				}
			}
		}
	}
	return "no IP"
}

// getHostname returns the system hostname, or "pitwall" on error.
func getHostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "pitwall"
	}
	return h
}
