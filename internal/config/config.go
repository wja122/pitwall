// Package config loads and persists Pitwall's config.json, mirroring
// config.example.json's schema.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// Data is the on-disk config shape — field-for-field the same as
// config.example.json.
type Data struct {
	ProvisioningComplete   bool          `json:"provisioning_complete"`
	SetupComplete          bool          `json:"setup_complete"`
	ShowSetupQR            bool          `json:"show_setup_qr"`
	WifiSSID               string        `json:"wifi_ssid"`
	WifiPassword           string        `json:"wifi_password"`
	ActiveModule           string        `json:"active_module"`
	Brightness             int           `json:"brightness"`
	GpioSlowdown           int           `json:"gpio_slowdown"`
	EinkPort               string        `json:"eink_port"`
	MultiviewerHost        string        `json:"multiviewer_host"`
	MultiviewerAutoSwitch  bool          `json:"multiviewer_auto_switch"`
	MultiviewerHoldSeconds int           `json:"multiviewer_hold_seconds"`
	Modules                ModulesConfig `json:"modules"`
}

// ModulesConfig holds each module's own config sub-tree, keyed the same as
// config.example.json's "modules" object.
type ModulesConfig struct {
	Home        HomeConfig        `json:"home"`
	F1Timing    F1TimingConfig    `json:"f1_timing"`
	F1Countdown F1CountdownConfig `json:"f1_countdown"`
	F1Standings FPSOnlyConfig     `json:"f1_standings"`
	Clock       ClockConfig       `json:"clock"`
	Weather     WeatherConfig     `json:"weather"`
	NFL         NFLConfig         `json:"nfl"`
}

// HomeConfig is modules.home in config.example.json.
type HomeConfig struct {
	ClockMode string `json:"clock_mode"`
	Layout    string `json:"layout"`
	Slot0     string `json:"slot_0"`
	Slot1     string `json:"slot_1"`
	FPS       int    `json:"fps"`
}

// FPSOnlyConfig covers modules whose only setting today is fps
// (f1_timing, f1_standings).
type FPSOnlyConfig struct {
	FPS int `json:"fps"`
}

// F1TimingConfig is modules.f1_timing in config.example.json. Host and Port
// aren't in the template — Host gets injected from multiviewer_host at
// activation time when absent (see web/server.go's injectedModuleConfig),
// Port defaults to 10101 in the module itself. `omitempty` on both is safe
// here (unlike F1CountdownConfig's ShowAllSessions): "" and 0 are never
// meaningful explicit values for a hostname/port, so there's no ambiguity
// between "unset" and "explicitly zero" to lose.
type F1TimingConfig struct {
	FPS  int    `json:"fps"`
	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
}

// F1CountdownConfig is modules.f1_countdown in config.example.json.
// ShowAllSessions is a pointer, not a plain bool, because Python defaults it
// to True only when the key is *absent* (config.get('show_all_sessions',
// True)) — an explicit false must survive. A plain bool with `omitempty`
// can't tell "unset" from "explicitly false" (both marshal to nothing), so
// nil here means unset/default-true, same as Lat/Lon below.
type F1CountdownConfig struct {
	FPS             int   `json:"fps"`
	ShowAllSessions *bool `json:"show_all_sessions,omitempty"`
}

// ClockConfig is modules.clock in config.example.json. ApiKey isn't in
// config.example.json's template (it's set via the web UI's setup wizard,
// same as Python — modules/clock/module.py reads config.get('api_key', ”)
// with no key present by default).
type ClockConfig struct {
	FPS      int    `json:"fps"`
	Location string `json:"location"`
	Units    string `json:"units"`
	ApiKey   string `json:"api_key"`
}

// WeatherConfig is modules.weather in config.example.json.
// Lat/Lon are pointers because they default to JSON null, not 0.
type WeatherConfig struct {
	Lat   *float64 `json:"lat"`
	Lon   *float64 `json:"lon"`
	Units string   `json:"units"`
	FPS   int      `json:"fps"`
}

// NFLConfig is modules.nfl in config.example.json.
type NFLConfig struct {
	Team string `json:"team"`
	FPS  int    `json:"fps"`
}

// Config guards Data behind a RWMutex: the display goroutine and HTTP
// handler goroutines both read it, HTTP handlers also write it.
type Config struct {
	mu   sync.RWMutex
	data Data
	path string
}

// Load reads path (config.json); if that doesn't exist, it falls back to
// fallbackPath (config.example.json) and treats path as where to save on
// the next Update.
func Load(path, fallbackPath string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("config: reading %s: %w", path, err)
		}
		raw, err = os.ReadFile(fallbackPath)
		if err != nil {
			return nil, fmt.Errorf("config: reading fallback %s: %w", fallbackPath, err)
		}
	}

	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("config: parsing: %w", err)
	}
	return &Config{data: d, path: path}, nil
}

// Get returns a copy of the current config.
func (c *Config) Get() Data {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.data
}

// Update applies fn to the config under lock and persists the result to
// disk (at the original load path, i.e. config.json).
func (c *Config) Update(fn func(*Data)) error {
	c.mu.Lock()
	fn(&c.data)
	d := c.data
	c.mu.Unlock()
	return c.save(d)
}

func (c *Config) save(d Data) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("config: marshaling: %w", err)
	}
	if err := os.WriteFile(c.path, b, 0644); err != nil {
		return fmt.Errorf("config: writing %s: %w", c.path, err)
	}
	return nil
}
