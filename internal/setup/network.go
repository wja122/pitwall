// Package setup contains the first-boot network provisioning service.
package setup

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

const Gateway = "10.3.3.3"

type Network struct {
	SSID   string `json:"ssid"`
	Signal int    `json:"signal"`
}

type NetworkManager struct{ Interface string }

// UnblockRadio clears a persisted software rfkill state from a previous image
// or desktop setting. A physical/hard block is intentionally left untouched
// and will still be reported when the interface is brought up.
func UnblockRadio(ctx context.Context, radio string) error {
	cmd := exec.CommandContext(ctx, "rfkill", "unblock", radio)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("rfkill unblock %s: %s", radio, strings.TrimSpace(string(out)))
	}
	return nil
}

func (n NetworkManager) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return out, nil
}

func (n NetworkManager) Scan(ctx context.Context) ([]Network, error) {
	_, _ = n.run(ctx, "nmcli", "radio", "wifi", "on")
	_, _ = n.run(ctx, "nmcli", "device", "wifi", "rescan", "ifname", n.Interface)
	out, err := n.run(ctx, "nmcli", "-t", "-f", "SSID,SIGNAL", "device", "wifi", "list", "ifname", n.Interface)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var result []Network
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		i := strings.LastIndex(line, ":")
		if i <= 0 {
			continue
		}
		ssid := strings.ReplaceAll(line[:i], `\:`, `:`)
		if ssid == "" || seen[ssid] {
			continue
		}
		signal, err := strconv.Atoi(line[i+1:])
		if err != nil {
			continue
		}
		seen[ssid] = true
		result = append(result, Network{SSID: ssid, Signal: signal})
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Signal > result[j].Signal })
	return result, nil
}

func (n NetworkManager) StartAP(ctx context.Context, ssid, password string) error {
	if err := validAP(ssid, password); err != nil {
		return err
	}
	if err := UnblockRadio(ctx, "wifi"); err != nil {
		return err
	}
	if _, err := n.run(ctx, "nmcli", "device", "set", n.Interface, "managed", "no"); err != nil {
		return err
	}
	if _, err := n.run(ctx, "ip", "addr", "replace", Gateway+"/24", "dev", n.Interface); err != nil {
		return err
	}
	if _, err := n.run(ctx, "ip", "link", "set", n.Interface, "up"); err != nil {
		return fmt.Errorf("bring up %s (check `rfkill list` for a hard block): %w", n.Interface, err)
	}
	hostapd := fmt.Sprintf("interface=%s\ndriver=nl80211\nssid=%s\nhw_mode=g\nchannel=6\nauth_algs=1\nwpa=2\nwpa_passphrase=%s\nwpa_key_mgmt=WPA-PSK\nrsn_pairwise=CCMP\n", n.Interface, ssid, password)
	dnsmasq := fmt.Sprintf("interface=%s\ndhcp-range=10.3.3.2,10.3.3.20,255.255.255.0,24h\naddress=/#/%s\nno-resolv\n", n.Interface, Gateway)
	if err := os.WriteFile("/run/pitwall-hostapd.conf", []byte(hostapd), 0600); err != nil {
		return err
	}
	if err := os.WriteFile("/run/pitwall-dnsmasq.conf", []byte(dnsmasq), 0600); err != nil {
		return err
	}
	if err := startDaemon(ctx, "hostapd", "hostapd", "/run/pitwall-hostapd.conf"); err != nil {
		return err
	}
	if err := startDaemon(ctx, "dnsmasq", "dnsmasq", "--no-daemon", "--conf-file=/run/pitwall-dnsmasq.conf"); err != nil {
		return err
	}
	return nil
}

// startDaemon preserves a daemon's startup diagnostics. Previously these
// processes inherited no stderr destination, so a hostapd radio/configuration
// failure looked like a successful AP start to both the portal and journal.
func startDaemon(ctx context.Context, label, name string, args ...string) error {
	path := "/run/pitwall-" + label + ".log"
	output, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		output.Close()
		return fmt.Errorf("start %s: %w", name, err)
	}
	go func() {
		err := cmd.Wait()
		_ = output.Close()
		if err != nil && ctx.Err() == nil {
			log.Printf("%s exited: %v (diagnostics: %s)", label, err, path)
		}
	}()
	return nil
}

func (n NetworkManager) StopAP(ctx context.Context) error {
	// hostapd/dnsmasq are started specifically from the files above. pkill's
	// exact argv match avoids disturbing an unrelated system dnsmasq instance.
	_, _ = n.run(ctx, "pkill", "-f", "/run/pitwall-hostapd.conf")
	_, _ = n.run(ctx, "pkill", "-f", "/run/pitwall-dnsmasq.conf")
	_, _ = n.run(ctx, "ip", "addr", "flush", "dev", n.Interface)
	_, _ = n.run(ctx, "ip", "link", "set", n.Interface, "down")
	_, err := n.run(ctx, "nmcli", "device", "set", n.Interface, "managed", "yes")
	return err
}

func (n NetworkManager) Connect(ctx context.Context, ssid, password string) error {
	if strings.TrimSpace(ssid) == "" {
		return fmt.Errorf("network name is required")
	}
	// StopAP deliberately makes wlan0 unmanaged so hostapd can own it.  Taking
	// it back is asynchronous in NetworkManager; reconnecting immediately can
	// produce a misleading "No network with SSID" error even for a visible AP.
	if err := UnblockRadio(ctx, "wifi"); err != nil {
		return err
	}
	if _, err := n.run(ctx, "nmcli", "device", "set", n.Interface, "managed", "yes"); err != nil {
		return err
	}
	if _, err := n.run(ctx, "nmcli", "radio", "wifi", "on"); err != nil {
		return err
	}
	// NetworkManager recreates its supplicant after an unmanaged AP is returned
	// to it.  Do not guess at a delay: wait until a scan proves the requested
	// SSID is visible.  This also makes a genuine out-of-range network error
	// distinct from an AP-to-client handoff race.
	seen := false
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for !seen {
		networks, _ := n.Scan(ctx)
		for _, network := range networks {
			if network.SSID == ssid {
				seen = true
				break
			}
		}
		if seen {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			// Keep the normal nmcli connection attempt as a fallback for hidden
			// SSIDs, which cannot appear in a scan by definition.
			seen = true
		case <-time.After(time.Second):
		}
	}
	// `device wifi connect` creates or infers a profile.  When the user has
	// already joined this SSID (including a previous provisioning retry), the
	// known profile is more reliable and keeps its verified security settings.
	// NetworkManager documents `connection up` as the intended path here.
	if _, err := n.run(ctx, "nmcli", "connection", "up", "id", ssid, "ifname", n.Interface); err == nil {
		return nil
	}
	args := []string{"device", "wifi", "connect", ssid, "ifname", n.Interface}
	if password != "" {
		args = append(args, "password", password)
	}
	_, err := n.run(ctx, "nmcli", args...)
	// n.run includes the invoked argv in its diagnostic.  Credentials must
	// never leak into the journal or the captive portal's status endpoint.
	if err != nil && password != "" {
		return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), password, "[REDACTED]"))
	}
	return err
}

func validAP(ssid, password string) error {
	if ssid == "" || strings.ContainsAny(ssid, "\r\n") {
		return fmt.Errorf("invalid hotspot SSID")
	}
	if len(password) < 8 || len(password) > 63 || strings.ContainsAny(password, "\r\n") {
		return fmt.Errorf("hotspot password must be 8–63 characters")
	}
	return nil
}
