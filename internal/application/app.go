package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/draw"
	"sync"
	"time"

	"pitwall/internal/automation"
	"pitwall/internal/config"
	"pitwall/internal/display"
	"pitwall/internal/modules"
	"pitwall/internal/modules/f1countdown"
)

var ErrClosed = errors.New("application is shutting down")

type ValidationError struct{ Err error }

func (e *ValidationError) Error() string { return e.Err.Error() }
func invalid(err error) error            { return &ValidationError{err} }

type App struct {
	Driver       *display.Driver
	Store        *config.Store
	Registry     *modules.Registry
	ctx          context.Context
	cancel       context.CancelFunc
	control      sync.Mutex
	mu           sync.RWMutex
	active       modules.Module
	name         string
	closed       bool
	monitor      *automation.Monitor
	manualUntil  time.Time
	autoDecision automation.Decision
	pendingMode  string
	pendingSince time.Time
}

func New(ctx context.Context, output display.Output, store *config.Store, registry *modules.Registry) (*App, error) {
	cfg := store.Snapshot().Config()
	name := cfg.ActiveModule
	if _, ok := registry.Get(name); !ok {
		if _, ok := registry.Get("home"); ok {
			name = "home"
		} else {
			name = "clock"
		}
	}
	m, err := registry.New(name, config.ForModule(cfg, name))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	a := &App{Store: store, Registry: registry, ctx: ctx, cancel: cancel, active: m, name: name}
	a.Driver, err = display.NewDriver(output, cfg.Brightness, m.FPS(), a.Render)
	if err != nil {
		cancel()
		return nil, err
	}
	m.Start(ctx)
	host, port := timingEndpoint(cfg)
	a.monitor = automation.NewMonitor(host, port)
	if cfg.Automations.Enabled {
		a.monitor.Start(ctx)
	}
	a.autoDecision = automation.Decision{Mode: name, Reason: "Preferred display"}
	go a.automationLoop()
	return a, nil
}
func (a *App) Active() (string, modules.Module) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.name, a.active
}
func (a *App) Render(img draw.Image, now time.Time) { _, m := a.Active(); m.Render(img, now) }
func (a *App) Close() {
	a.control.Lock()
	defer a.control.Unlock()
	if a.closed {
		return
	}
	a.closed = true
	a.cancel()
	a.monitor.Stop()
	_, m := a.Active()
	m.Stop()
}

// Mutations serialize persistence and lifecycle changes. Render and status reads
// use separate locks and remain responsive even while a worker is stopping.
func (a *App) check() error {
	if a.closed || a.ctx.Err() != nil {
		return ErrClosed
	}
	return nil
}
func (a *App) replace(name string, m modules.Module) {
	_, old := a.Active()
	old.Stop()
	m.Start(a.ctx)
	a.mu.Lock()
	a.name = name
	a.active = m
	a.mu.Unlock()
	_ = a.Driver.SetFPS(m.FPS())
}
func (a *App) Activate(name string) error {
	a.control.Lock()
	defer a.control.Unlock()
	if err := a.check(); err != nil {
		return err
	}
	m, err := a.Registry.New(name, config.ForModule(a.Store.Snapshot().Config(), name))
	if err != nil {
		return invalid(err)
	}
	if err = a.Store.Update(func(d config.Document) error { d.Set("active_module", name); return nil }); err != nil {
		return err
	}
	if a.autoDecision.RuleID != "" {
		a.manualUntil = time.Now().Add(6 * time.Hour)
	} else {
		a.manualUntil = time.Now().Add(time.Hour)
	}
	if current, _ := a.Active(); current != name {
		a.replace(name, m)
	}
	a.autoDecision = automation.Decision{Mode: name, Reason: "Manual selection"}
	return nil
}

func timingEndpoint(cfg config.Config) (string, int) {
	host, port := cfg.MultiviewerHost, 10101
	var settings struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	_ = json.Unmarshal(cfg.Modules["f1_timing"], &settings)
	if settings.Host != "" {
		host = settings.Host
	}
	if settings.Port > 0 {
		port = settings.Port
	}
	return host, port
}

func (a *App) automationLoop() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			a.automationTick()
		}
	}
}

func (a *App) automationTick() {
	a.control.Lock()
	defer a.control.Unlock()
	if a.check() != nil {
		return
	}
	a.evaluateAutomation(time.Now())
}

// evaluateAutomation runs under control, sharing lifecycle serialization with
// manual changes. Automation never persists a temporary display selection.
func (a *App) evaluateAutomation(now time.Time) {
	cfg := a.Store.Snapshot().Config()
	decision := automation.Evaluate(cfg.Automations, a.monitor.Snapshot(now), cfg.ActiveModule, now)
	if now.Before(a.manualUntil) {
		a.pendingMode = ""
		current, _ := a.Active()
		a.autoDecision = automation.Decision{Mode: current, Reason: "Manual selection until " + a.manualUntil.Local().Format("3:04 PM")}
		return
	}
	if _, ok := a.Registry.Get(decision.Mode); !ok {
		return
	}
	current, _ := a.Active()
	if current != decision.Mode {
		feedSwitch := current == "f1_timing" && decision.Mode == "f1_countdown" || current == "f1_countdown" && decision.Mode == "f1_timing"
		if feedSwitch {
			if a.pendingMode != decision.Mode {
				a.pendingMode, a.pendingSince = decision.Mode, now
			}
			if now.Sub(a.pendingSince) < 15*time.Second {
				a.autoDecision = automation.Decision{Mode: current, Reason: "Waiting for timing feed to stabilize"}
				return
			}
		}
		m, err := a.Registry.New(decision.Mode, config.ForModule(cfg, decision.Mode))
		if err != nil {
			return
		}
		if countdown, ok := m.(*f1countdown.Countdown); ok {
			countdown.Prime(a.monitor.Snapshot(now).Sessions)
		}
		a.replace(decision.Mode, m)
	}
	a.pendingMode = ""
	a.autoDecision = decision
}

func (a *App) SetAutomations(next automation.Config) error {
	a.control.Lock()
	defer a.control.Unlock()
	if err := a.check(); err != nil {
		return err
	}
	if err := automation.Validate(next, func(name string) bool { _, ok := a.Registry.Get(name); return ok }); err != nil {
		return invalid(err)
	}
	if err := a.Store.Update(func(d config.Document) error { d.Set("automations", next); return nil }); err != nil {
		return err
	}
	if next.Enabled {
		a.monitor.Start(a.ctx)
	} else {
		a.monitor.Stop()
	}
	a.manualUntil = time.Time{}
	a.evaluateAutomation(time.Now())
	return nil
}

func (a *App) AutomationStatus() map[string]any {
	now := time.Now()
	s := a.monitor.Snapshot(now)
	a.control.Lock()
	decision := a.autoDecision
	manualUntil := a.manualUntil
	a.control.Unlock()
	cfg := a.Store.Snapshot().Config()
	var next any
	for _, session := range s.Sessions {
		if now.Before(session.ExpectedEnd()) {
			next = map[string]any{"race": session.Race, "kind": session.Kind, "start": session.Start}
			break
		}
	}
	return map[string]any{"enabled": cfg.Automations.Enabled, "preferred_mode": cfg.ActiveModule, "active_rule_id": decision.RuleID, "reason": decision.Reason, "manual_until": manualUntil, "feed": s.Feed, "schedule_error": s.ScheduleError, "next_session": next}
}

func (a *App) PreviewAutomations(next automation.Config) (automation.Decision, bool, error) {
	if err := automation.Validate(next, func(name string) bool { _, ok := a.Registry.Get(name); return ok }); err != nil {
		return automation.Decision{}, false, invalid(err)
	}
	now := time.Now()
	s := a.monitor.Snapshot(now)
	return automation.Evaluate(next, s, a.Store.Snapshot().Config().ActiveModule, now), len(s.Sessions) > 0, nil
}

func mergeModule(d config.Document, name string, patch map[string]json.RawMessage) (json.RawMessage, error) {
	mods := map[string]json.RawMessage{}
	if raw := d["modules"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &mods); err != nil {
			return nil, fmt.Errorf("invalid modules config")
		}
		if mods == nil {
			mods = map[string]json.RawMessage{}
		}
	}
	values := map[string]json.RawMessage{}
	if raw := mods[name]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &values); err != nil || values == nil {
			return nil, fmt.Errorf("invalid module config")
		}
	}
	for k, v := range patch {
		if k != "__schema__" {
			values[k] = v
		}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	mods[name] = raw
	d.Set("modules", mods)
	return raw, nil
}

func (a *App) Configure(name string, patch map[string]json.RawMessage) error {
	a.control.Lock()
	defer a.control.Unlock()
	if err := a.check(); err != nil {
		return err
	}
	var next modules.Module
	err := a.Store.Update(func(d config.Document) error {
		_, err := mergeModule(d, name, patch)
		if err != nil {
			return invalid(err)
		}
		next, err = a.Registry.New(name, config.ForModule(d.Config(), name))
		if err != nil {
			return invalid(err)
		}
		if active, _ := a.Active(); active == "home" && (name == "weather" || name == "f1_countdown") {
			next, err = a.Registry.New("home", config.ForModule(d.Config(), "home"))
			if err != nil {
				return invalid(err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if active, _ := a.Active(); active == name {
		a.replace(name, next)
	} else if active == "home" && (name == "weather" || name == "f1_countdown") {
		a.replace("home", next)
	}
	if name == "f1_timing" {
		host, port := timingEndpoint(a.Store.Snapshot().Config())
		a.monitor.SetFeedEndpoint(host, port)
	}
	return nil
}

func (a *App) Brightness(value int) error {
	return a.Globals(map[string]json.RawMessage{"brightness": json.RawMessage(fmt.Sprint(value))})
}
func (a *App) Globals(patch map[string]json.RawMessage) error {
	a.control.Lock()
	defer a.control.Unlock()
	if err := a.check(); err != nil {
		return err
	}
	var replacement modules.Module
	allowed := map[string]bool{"brightness": true, "gpio_slowdown": true, "multiviewer_host": true, "multiviewer_auto_switch": true, "multiviewer_hold_seconds": true, "balldontlie_api_key": true}
	err := a.Store.Update(func(d config.Document) error {
		for k, v := range patch {
			if !allowed[k] {
				return invalid(fmt.Errorf("unsupported setting: %s", k))
			}
			if string(v) == "null" {
				return invalid(fmt.Errorf("%s cannot be null", k))
			}
			d[k] = v
		}
		data, _ := json.Marshal(d)
		cfg, err := config.Decode(data)
		if err != nil {
			return invalid(err)
		}
		if cfg.MultiviewerHoldSeconds < 0 {
			return invalid(fmt.Errorf("hold seconds cannot be negative"))
		}
		if active, _ := a.Active(); active == "sports_scoreboard" || active == "sports_slate" {
			if _, changed := patch["balldontlie_api_key"]; changed {
				replacement, err = a.Registry.New(active, config.ForModule(cfg, active))
				if err != nil {
					return invalid(err)
				}
			}
		}
		if active, _ := a.Active(); active == "f1_timing" {
			if _, changed := patch["multiviewer_host"]; changed {
				replacement, err = a.Registry.New(active, config.ForModule(cfg, active))
				if err != nil {
					return invalid(err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if replacement != nil {
		active, _ := a.Active()
		a.replace(active, replacement)
	}
	if _, changed := patch["multiviewer_host"]; changed {
		host, port := timingEndpoint(a.Store.Snapshot().Config())
		a.monitor.SetFeedEndpoint(host, port)
	}
	return a.Driver.SetBrightness(a.Store.Snapshot().Config().Brightness)
}

func (a *App) Setup(name string, patches map[string]map[string]json.RawMessage) error {
	a.control.Lock()
	defer a.control.Unlock()
	if err := a.check(); err != nil {
		return err
	}
	if name == "" {
		name, _ = a.Active()
	}
	var next modules.Module
	err := a.Store.Update(func(d config.Document) error {
		for mod, patch := range patches {
			_, err := mergeModule(d, mod, patch)
			if err != nil {
				return invalid(err)
			}
		}
		// Validate against the complete submitted configuration, so Home sees
		// new widget settings regardless of map iteration order.
		for mod := range patches {
			if _, err := a.Registry.New(mod, config.ForModule(d.Config(), mod)); err != nil {
				return invalid(err)
			}
		}
		var err error
		next, err = a.Registry.New(name, config.ForModule(d.Config(), name))
		if err != nil {
			return invalid(err)
		}
		d.Set("active_module", name)
		d.Set("setup_complete", true)
		d.Set("show_setup_qr", false)
		return nil
	})
	if err != nil {
		return err
	}
	a.replace(name, next)
	return nil
}

func (a *App) ModuleConfig(name string) (map[string]any, error) {
	if current, m := a.Active(); current == name {
		return m.Config(), nil
	}
	m, err := a.Registry.New(name, config.ForModule(a.Store.Snapshot().Config(), name))
	if err != nil {
		return nil, err
	}
	return m.Config(), nil
}
