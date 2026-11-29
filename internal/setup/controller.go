package setup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"image"
	"image/png"
	"log"
	"strings"
	"sync"
	"time"

	"pitwall/internal/config"
)

type Status struct {
	Phase   string `json:"phase"`
	Network string `json:"network,omitempty"`
	Error   string `json:"error,omitempty"`
	Source  string `json:"source,omitempty"`
}

type Controller struct {
	ctx                          context.Context
	store                        *config.Store
	network                      NetworkManager
	renderer                     *SetupRenderer
	mu                           sync.RWMutex
	status                       Status
	busy, apUp                   bool
	preview                      bool
	noReboot                     bool
	hotspotSSID, hotspotPassword string
	networks                     []Network
	networksScanned              bool
	networkScanErr               string
	done                         chan struct{}
	doneOnce                     sync.Once
}

func RandomHotspotPassword() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "PW-" + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)[:14], nil
}
func WifiPayload(ssid, password string) string {
	return "WIFI:T:WPA;S:" + qrEscape(ssid) + ";P:" + qrEscape(password) + ";;"
}
func qrEscape(s string) string {
	out := ""
	for _, r := range s {
		if r == '\\' || r == ';' || r == ',' || r == ':' {
			out += "\\"
		}
		out += string(r)
	}
	return out
}

func NewController(ctx context.Context, store *config.Store, renderer *SetupRenderer, iface string, noReboot bool) *Controller {
	return &Controller{ctx: ctx, store: store, network: NetworkManager{Interface: iface}, renderer: renderer, status: Status{Phase: "hotspot"}, noReboot: noReboot, done: make(chan struct{})}
}

// NewPreviewController powers the browser UX demo. It has no hardware,
// NetworkManager, BlueZ, or configuration-file side effects.
func NewPreviewController() *Controller {
	renderer, _ := NewSetupRenderer(WifiPayload("PITWALL-SETUP", "PREVIEW-1234"))
	return &Controller{renderer: renderer, status: Status{Phase: "hotspot"}, preview: true, done: make(chan struct{})}
}
func (c *Controller) Start(ssid, password string) error {
	if err := c.network.StartAP(c.ctx, ssid, password); err != nil {
		return err
	}
	c.mu.Lock()
	c.apUp = true
	c.hotspotSSID, c.hotspotPassword = ssid, password
	c.mu.Unlock()
	return nil
}
func (c *Controller) Stop() {
	c.mu.Lock()
	up := c.apUp
	c.apUp = false
	c.mu.Unlock()
	if up {
		_ = c.network.StopAP(context.Background())
	}
}
func (c *Controller) Done() <-chan struct{} { return c.done }
func (c *Controller) IsPreview() bool       { return c.preview }
func (c *Controller) PortalConnected()      { c.setActivity("portal") }
func (c *Controller) BLEConnected()         { c.setActivity("ble") }

// PrimeNetworks scans while NetworkManager still owns wlan0. Once the setup
// AP starts, wlan0 is deliberately unmanaged and cannot be scanned through
// nmcli without tearing down the phone's hotspot connection.
func (c *Controller) PrimeNetworks() {
	if c.preview {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	networks, err := c.network.Scan(ctx)
	c.mu.Lock()
	c.networksScanned = true
	c.networks = append([]Network(nil), networks...)
	if err != nil {
		c.networkScanErr = err.Error()
	}
	c.mu.Unlock()
	if err != nil {
		log.Printf("initial Wi-Fi scan unavailable; manual entry remains available: %v", err)
	}
}
func (c *Controller) Networks() ([]Network, error) {
	if c.preview {
		return []Network{{SSID: "Paddock Garage", Signal: 94}, {SSID: "Paddock Guest", Signal: 76}, {SSID: "Preview failure (any password)", Signal: 48}}, nil
	}
	c.mu.RLock()
	scanned, scanErr := c.networksScanned, c.networkScanErr
	networks := append([]Network(nil), c.networks...)
	c.mu.RUnlock()
	if scanned {
		if scanErr != "" {
			return nil, fmt.Errorf("initial Wi-Fi scan failed: %s", scanErr)
		}
		return networks, nil
	}
	return c.network.Scan(c.ctx)
}
func (c *Controller) Status() Status { c.mu.RLock(); defer c.mu.RUnlock(); return c.status }
func (c *Controller) MatrixPNG() ([]byte, error) {
	if c.renderer == nil {
		return nil, fmt.Errorf("matrix preview unavailable")
	}
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	c.renderer.Render(img, time.Now())
	var output bytes.Buffer
	if err := png.Encode(&output, img); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
func (c *Controller) Submit(ssid, password string, source string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy {
		return fmt.Errorf("a connection attempt is already in progress")
	}
	if c.status.Phase == "complete" {
		return fmt.Errorf("setup is already complete")
	}
	c.busy = true
	c.status = Status{Phase: "connecting", Network: ssid, Source: source}
	c.setActivity(source)
	c.setDisplay("connecting", "JOINING WIFI")
	if c.preview {
		go c.previewConnect(ssid, source)
		return nil
	}
	go c.connect(ssid, password, source)
	return nil
}
func (c *Controller) previewConnect(ssid, source string) {
	time.Sleep(900 * time.Millisecond)
	if strings.HasPrefix(ssid, "Preview failure") {
		c.previewFail()
		return
	}
	c.mu.Lock()
	c.busy = false
	c.status = Status{Phase: "complete", Network: ssid, Source: source}
	c.mu.Unlock()
	c.setDisplay("complete", "WIFI SAVED")
}
func (c *Controller) previewFail() {
	c.mu.Lock()
	c.busy = false
	c.status = Status{Phase: "failed", Error: "Preview: Pitwall could not join this network."}
	c.mu.Unlock()
	c.setDisplay("failed", "CHECK PASSWORD")
}
func (c *Controller) connect(ssid, password, source string) {
	c.Stop()
	if err := c.network.Connect(c.ctx, ssid, password); err == nil {
		err = c.store.Update(func(d config.Document) error {
			d.Set("provisioning_complete", true)
			d.Set("wifi_ssid", ssid)
			return nil
		})
		if err == nil {
			c.succeed(ssid, source)
			return
		}
		c.fail(err)
		return
	} else {
		c.fail(err)
	}
}
func (c *Controller) succeed(ssid, source string) {
	c.mu.Lock()
	c.busy = false
	c.status = Status{Phase: "complete", Network: ssid, Source: source}
	c.mu.Unlock()
	c.setDisplay("complete", "WIFI SAVED")
	if c.noReboot {
		return
	}
	// Give the mobile browser time to receive its completion response before the
	// hotspot disappears. systemd owns the normal service handoff.
	time.Sleep(3 * time.Second)
	c.doneOnce.Do(func() { close(c.done) })
}
func (c *Controller) fail(err error) {
	if c.preview {
		c.previewFail()
		return
	}
	// Recreate the temporary AP after a bad Wi-Fi key so the phone can stay on
	// the same setup network and immediately try another access point.
	c.mu.RLock()
	ssid, password := c.hotspotSSID, c.hotspotPassword
	c.mu.RUnlock()
	if restartErr := c.Start(ssid, password); restartErr != nil {
		err = fmt.Errorf("%v; could not restore setup hotspot: %w", err, restartErr)
	}
	c.mu.Lock()
	c.busy = false
	c.status = Status{Phase: "failed", Error: err.Error()}
	c.mu.Unlock()
	log.Printf("Wi-Fi provisioning failed: %v", err)
	c.setDisplay("failed", "CHECK PASSWORD")
}
func (c *Controller) setDisplay(phase, detail string) {
	if c.renderer != nil {
		c.renderer.Set(phase, detail)
	}
}
func (c *Controller) setActivity(source string) {
	if c.renderer != nil {
		c.renderer.SetActivity(source)
	}
}
