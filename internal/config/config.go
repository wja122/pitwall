// Package config loads and preserves the existing Python configuration schema.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"pitwall/internal/automation"
)

type Config struct {
	ProvisioningComplete   bool                       `json:"provisioning_complete"`
	SetupComplete          bool                       `json:"setup_complete"`
	ShowSetupQR            bool                       `json:"show_setup_qr"`
	WifiSSID               string                     `json:"wifi_ssid"`
	WifiPassword           string                     `json:"wifi_password"`
	ActiveModule           string                     `json:"active_module"`
	Brightness             int                        `json:"brightness"`
	GPIOSlowdown           int                        `json:"gpio_slowdown"`
	EinkPort               string                     `json:"eink_port"`
	MultiviewerHost        string                     `json:"multiviewer_host"`
	MultiviewerAutoSwitch  bool                       `json:"multiviewer_auto_switch"`
	MultiviewerHoldSeconds int                        `json:"multiviewer_hold_seconds"`
	Automations            automation.Config          `json:"automations"`
	BallDontLieKey         string                     `json:"balldontlie_api_key"`
	Modules                map[string]json.RawMessage `json:"modules"`
}

// Load falls back only for a missing file. Invalid or unreadable config is an error.
// The returned config is a startup snapshot; mutable runtime state belongs to Driver.
func Load(path, fallback string) (Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) && fallback != "" {
		data, err = os.ReadFile(fallback)
	}
	if err != nil {
		return Config{}, err
	}
	return Decode(data)
}

func Decode(data []byte) (Config, error) {
	c := Config{Brightness: 75, GPIOSlowdown: 4, ActiveModule: "home", EinkPort: "/dev/ttyACM0", MultiviewerHost: "localhost", MultiviewerAutoSwitch: true, MultiviewerHoldSeconds: 45}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	if object == nil {
		return c, fmt.Errorf("config must be a JSON object")
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	if c.Automations.Rules == nil {
		c.Automations.Rules = []automation.Rule{}
	}
	if c.Brightness < 0 || c.Brightness > 100 {
		return c, fmt.Errorf("brightness must be 0..100")
	}
	if c.GPIOSlowdown < 0 || c.GPIOSlowdown > 10 {
		return c, fmt.Errorf("gpio_slowdown must be 0..10")
	}
	if err := automation.Validate(c.Automations, nil); err != nil {
		return c, fmt.Errorf("automations: %w", err)
	}
	return c, nil
}
