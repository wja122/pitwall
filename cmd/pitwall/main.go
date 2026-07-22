// Command pitwall is the Go port of the Pitwall display system.
//
// This is Step 5 of the port (see GO_PORT.md): the module registry and web
// admin panel come online. main.go now mirrors main.py's normal-startup
// path — load config, activate config.active_module (falling back to a
// blank display if it's not a known module, same as Python), start the
// display driver, and serve the admin panel on :5000.
//
// Provisioning (Step 14) and the E-ink pusher (Step 6) aren't ported yet,
// so — unlike main.py — there's no provisioning_complete branch here.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pitwall/internal/config"
	"pitwall/internal/display"
	"pitwall/internal/modules"
	"pitwall/internal/web"

	_ "pitwall/internal/modules/clock"
	_ "pitwall/internal/modules/f1countdown"
	_ "pitwall/internal/modules/f1timing"
	_ "pitwall/internal/modules/home"
	_ "pitwall/internal/modules/weather"
	_ "pitwall/internal/widgets/f1countdown"
	_ "pitwall/internal/widgets/weather"
)

func main() {
	cfg, err := config.Load("config.json", "config.example.json")
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	data := cfg.Get()

	drv, err := display.NewDriver(display.DriverConfig{
		Brightness:   data.Brightness,
		GpioSlowdown: data.GpioSlowdown,
	})
	if err != nil {
		log.Fatalf("matrix init: %v", err)
	}

	activeName := data.ActiveModule
	if activeName == "" {
		activeName = "clock"
	}
	if m, ok := moduleFor(cfg, activeName); ok {
		drv.SetModule(m)
		log.Printf("[main] active module: %s", activeName)
	} else {
		log.Printf("[main] no module named %q found — display will be blank", activeName)
	}

	drv.Start()
	go notifySplashHandoff()

	srv := web.New(drv, cfg)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		log.Println("[main] shutting down")
		drv.Stop()
		os.Exit(0)
	}()

	log.Println("[main] admin panel at http://localhost:5000")
	if err := srv.Run(":5000"); err != nil && err != http.ErrServerClosed {
		log.Fatalf("web server: %v", err)
	}
}

// notifySplashHandoff tells the startup/ splash binary (if it's running)
// that the real app has taken over the display — see startup/server.go's
// POST /handoff. Best-effort: the splash binary is only present during a
// real boot sequence (systemd starts it first), not on dev machines or
// manual test runs, so a failure here just means there was nothing to
// hand off from, not an error worth logging.
func notifySplashHandoff() {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Post("http://localhost:7474/handoff", "application/json", nil)
	if err != nil {
		return
	}
	resp.Body.Close()
}

// moduleFor constructs the named module with its config-injected settings,
// mirroring main.py's _module_cfg.
func moduleFor(cfg *config.Config, name string) (modules.Module, bool) {
	if !modules.Exists(name) {
		return nil, false
	}
	return modules.New(name, moduleConfig(cfg.Get(), name))
}

// moduleConfig mirrors main.py's _module_cfg: the module's own config
// sub-tree, plus multiviewer_host injected for f1_timing.
func moduleConfig(data config.Data, name string) map[string]any {
	var raw any
	switch name {
	case "f1_timing":
		raw = data.Modules.F1Timing
	case "f1_countdown":
		raw = data.Modules.F1Countdown
	case "f1_standings":
		raw = data.Modules.F1Standings
	case "clock":
		raw = data.Modules.Clock
	case "weather":
		raw = data.Modules.Weather
	case "nfl":
		raw = data.Modules.NFL
	case "home":
		raw = data.Modules.Home
	default:
		raw = map[string]any{}
	}

	m := toMap(raw)
	if m == nil {
		m = map[string]any{}
	}
	if name == "f1_timing" {
		if _, ok := m["host"]; !ok {
			host := data.MultiviewerHost
			if host == "" {
				host = "localhost"
			}
			m["host"] = host
		}
	}
	// main.py's own _module_cfg is missing this (only web/app.py's has it),
	// meaning "home" as the boot-time active module would start with no
	// weather_cfg — the weather widget's lat/lon would never get set until
	// someone re-activates home via the web UI. Unified here rather than
	// reproduced.
	if name == "home" {
		m["weather_cfg"] = toMap(data.Modules.Weather)
	}
	return m
}

// toMap converts a typed struct to a generic map via a JSON round-trip.
func toMap(v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}
