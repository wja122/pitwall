// Package home ports modules/home/module.py: a clock status bar with two
// configurable widget slots below it.
package home

import (
	"image/color"
	"image/draw"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"pitwall/internal/display"
	"pitwall/internal/modules"
	"pitwall/internal/widgets"
)

// widgetY is the top of the widget zone: clock strip (80px) + 1px separator.
const widgetY = ClockH + 1 // 81

type slotRect struct{ x, y, w, h int }

// Layout geometry. Total canvas height 192: clock occupies y=0..79 (80px).
//
// three_tall: two 55px slots with a 1px separator between them
//
//	slot 0: y=81,  h=55 -> ends y=135
//	sep:    y=136
//	slot 1: y=137, h=55 -> ends y=191
//
// two_tall: one 111px slot
//
//	slot 0: y=81, h=111 -> ends y=191
var layouts = map[string][]slotRect{
	"three_tall": {
		{0, widgetY, display.Width, 55},
		{0, widgetY + 56, display.Width, 55},
	},
	"two_tall": {
		{0, widgetY, display.Width, 111},
	},
}

var homeSep = color.RGBA{26, 26, 26, 255}

var setupFields = []modules.FieldDescriptor{
	{
		Key: "clock_mode", Label: "Clock Mode", Type: "select", Required: false, Default: "tz_utc",
		Options: []modules.SelectOption{
			{Value: "tz_utc", Label: "TZ + UTC"},
			{Value: "tz_only", Label: "TZ only (larger)"},
		},
	},
	{
		Key: "layout", Label: "Layout", Type: "select", Required: false, Default: "three_tall",
		Options: []modules.SelectOption{
			{Value: "three_tall", Label: "Two widgets (3 sections)"},
			{Value: "two_tall", Label: "One widget (2 sections)"},
		},
	},
}

func init() {
	modules.Register("home", "Clock with configurable info widgets", 1, setupFields, func(cfg map[string]any) modules.Module {
		return newModule(cfg)
	})
}

// Module is the home module: clock strip + widget slots.
type Module struct {
	mu            sync.Mutex
	clockMode     string
	layout        string
	slotNames     map[string]string         // "0"/"1" -> widget name
	widgetSources map[string]map[string]any // widget name -> its config
	widgetsMap    map[string]widgets.Widget // "0"/"1" -> live instance
}

func newModule(cfg map[string]any) *Module {
	m := &Module{
		clockMode:     "tz_utc",
		layout:        "three_tall",
		slotNames:     map[string]string{"0": "weather", "1": "f1_countdown"},
		widgetSources: map[string]map[string]any{},
		widgetsMap:    map[string]widgets.Widget{},
	}
	if v, ok := cfg["clock_mode"].(string); ok {
		m.clockMode = v
	}
	if v, ok := cfg["layout"].(string); ok {
		m.layout = v
	}
	if v, ok := cfg["slot_0"].(string); ok {
		m.slotNames["0"] = v
	}
	if v, ok := cfg["slot_1"].(string); ok {
		m.slotNames["1"] = v
	}
	// weather_cfg is injected by moduleConfig/injectedModuleConfig so the
	// weather widget gets lat/lon without the user configuring them twice.
	if v, ok := cfg["weather_cfg"].(map[string]any); ok {
		m.widgetSources["weather"] = v
	} else {
		m.widgetSources["weather"] = map[string]any{}
	}
	return m
}

func (m *Module) Name() string        { return "home" }
func (m *Module) Description() string { return "Clock with configurable info widgets" }
func (m *Module) DefaultFPS() int     { return 1 }

// ── Lifecycle ────────────────────────────────────────────────────────────────

func (m *Module) Start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initWidgets()
	for _, w := range m.widgetsMap {
		w.Start()
	}
}

func (m *Module) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.widgetsMap {
		w.Stop()
	}
}

func (m *Module) slotKeys() []string {
	if m.layout == "two_tall" {
		return []string{"0"}
	}
	return []string{"0", "1"}
}

// initWidgets must be called with mu held.
func (m *Module) initWidgets() {
	m.widgetsMap = map[string]widgets.Widget{}
	for _, slot := range m.slotKeys() {
		name := m.slotNames[slot]
		if name == "" || !widgets.Exists(name) {
			continue
		}
		cfg := m.widgetSources[name]
		if cfg == nil {
			cfg = map[string]any{}
		}
		w, ok := widgets.New(name, cfg)
		if ok {
			m.widgetsMap[slot] = w
		}
	}
}

func (m *Module) restartWidgets() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.widgetsMap {
		w.Stop()
	}
	m.initWidgets()
	for _, w := range m.widgetsMap {
		w.Start()
	}
}

// ── Rendering ────────────────────────────────────────────────────────────────

func (m *Module) Render(img draw.Image) {
	display.ClearCanvas(img)

	m.mu.Lock()
	mode := m.clockMode
	layout := m.layout
	widgetsSnapshot := make(map[string]widgets.Widget, len(m.widgetsMap))
	for k, w := range m.widgetsMap {
		widgetsSnapshot[k] = w
	}
	m.mu.Unlock()

	renderClock(img, mode)
	display.DrawHLine(img, 0, ClockH, display.Width, homeSep)

	slots, ok := layouts[layout]
	if !ok {
		slots = layouts["three_tall"]
	}

	if layout == "three_tall" && len(slots) == 2 {
		s0 := slots[0]
		display.DrawHLine(img, 0, s0.y+s0.h, display.Width, homeSep)
	}

	overlay := display.GetOverlayManager()
	for i, s := range slots {
		if overlay.RenderHomeSlot(img, i, s.x, s.y, s.w, s.h) {
			continue
		}
		if w, ok := widgetsSnapshot[strconv.Itoa(i)]; ok {
			w.Render(img, s.x, s.y, s.w, s.h)
		}
	}
}

// ── Config ───────────────────────────────────────────────────────────────────

func (m *Module) GetConfig() map[string]any {
	widgetOpts := []map[string]any{{"value": "", "label": "(none)"}}
	for _, info := range widgets.All() {
		widgetOpts = append(widgetOpts, map[string]any{
			"value": info.Name,
			"label": titleCase(strings.ReplaceAll(info.Name, "_", " ")),
		})
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	return map[string]any{
		"__schema__": map[string]any{
			"clock_mode": map[string]any{
				"type": "select", "label": "Clock Mode",
				"options": []map[string]any{
					{"value": "tz_utc", "label": "TZ + UTC"},
					{"value": "tz_only", "label": "TZ Only (larger)"},
				},
			},
			"layout": map[string]any{
				"type": "select", "label": "Layout",
				"options": []map[string]any{
					{"value": "three_tall", "label": "Two widgets (3-row)"},
					{"value": "two_tall", "label": "One widget  (2-row)"},
				},
			},
			"slot_0": map[string]any{"type": "select", "label": "Top Widget", "options": widgetOpts},
			"slot_1": map[string]any{"type": "select", "label": "Bottom Widget", "options": widgetOpts},
		},
		"clock_mode": m.clockMode,
		"layout":     m.layout,
		"slot_0":     m.slotNames["0"],
		"slot_1":     m.slotNames["1"],
	}
}

func (m *Module) SetConfig(cfg map[string]any) {
	m.mu.Lock()
	newMode := m.clockMode
	if v, ok := cfg["clock_mode"].(string); ok {
		newMode = v
	}
	newLayout := m.layout
	if v, ok := cfg["layout"].(string); ok {
		newLayout = v
	}
	newSlot0 := m.slotNames["0"]
	if v, ok := cfg["slot_0"].(string); ok {
		newSlot0 = v
	}
	newSlot1 := m.slotNames["1"]
	if v, ok := cfg["slot_1"].(string); ok {
		newSlot1 = v
	}

	m.clockMode = newMode

	changed := newLayout != m.layout || newSlot0 != m.slotNames["0"] || newSlot1 != m.slotNames["1"]
	if changed {
		m.layout = newLayout
		m.slotNames = map[string]string{"0": newSlot0, "1": newSlot1}
	}
	m.mu.Unlock()

	if changed {
		m.restartWidgets()
	}
}

func (m *Module) GetStatus() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Python reports type(widget).__name__ here; Go has no clean
	// equivalent for an interface value (would need reflection to name an
	// unexported concrete type), so this reports the widget's own Name()
	// instead — conveys the same "what's in this slot" info more usefully.
	slots := make(map[string]string, len(m.widgetsMap))
	for k, w := range m.widgetsMap {
		slots[k] = w.Name()
	}

	return map[string]any{
		"clock_mode": m.clockMode,
		"layout":     m.layout,
		"widgets":    slots,
	}
}

func (m *Module) SetupFields() []modules.FieldDescriptor { return setupFields }

// titleCase capitalizes the first letter of each space-separated word.
func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		r := []rune(w)
		if len(r) == 0 {
			continue
		}
		r[0] = unicode.ToUpper(r[0])
		for j := 1; j < len(r); j++ {
			r[j] = unicode.ToLower(r[j])
		}
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
