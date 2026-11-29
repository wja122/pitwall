package home

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"pitwall/internal/display"
	"pitwall/internal/modules"
	"pitwall/internal/modules/common"
	"pitwall/internal/widgets"
	"time"
)

type settings struct {
	ClockMode string          `json:"clock_mode"`
	Layout    string          `json:"layout"`
	Slot0     string          `json:"slot_0"`
	Slot1     string          `json:"slot_1"`
	Timezone  string          `json:"timezone"`
	FrameRate int             `json:"fps"`
	Weather   json.RawMessage `json:"weather_cfg"`
	Countdown json.RawMessage `json:"countdown_cfg"`
}
type Home struct {
	cfg   settings
	zone  *time.Location
	slots []widgets.Widget
}

var modes = []map[string]string{{"value": "tz_utc", "label": "TZ + UTC"}, {"value": "tz_only", "label": "TZ Only (larger)"}}
var layouts = []map[string]string{{"value": "three_tall", "label": "Two widgets (3-row)"}, {"value": "two_tall", "label": "One widget (2-row)"}}

func Spec() modules.Spec {
	return modules.Spec{Name: "home", Description: "Clock with configurable info widgets", DefaultFPS: 1, New: New, Fields: []modules.Field{{"key": "clock_mode", "label": "Clock Mode", "type": "select", "default": "tz_utc", "required": false, "options": modes}, {"key": "layout", "label": "Layout", "type": "select", "default": "three_tall", "required": false, "options": layouts}}}
}
func New(raw json.RawMessage) (modules.Module, error) {
	cfg := settings{ClockMode: "tz_utc", Layout: "three_tall", Slot0: "weather", Slot1: "f1_countdown", FrameRate: 1}
	if err := common.Decode(raw, &cfg); err != nil {
		return nil, err
	}
	if cfg.ClockMode != "tz_utc" && cfg.ClockMode != "tz_only" {
		return nil, fmt.Errorf("invalid clock mode")
	}
	if cfg.Layout != "three_tall" && cfg.Layout != "two_tall" {
		return nil, fmt.Errorf("invalid layout")
	}
	if err := common.ValidateFPS(cfg.FrameRate); err != nil {
		return nil, err
	}
	zone := time.Local
	if cfg.Timezone != "" {
		var err error
		zone, err = time.LoadLocation(cfg.Timezone)
		if err != nil {
			return nil, fmt.Errorf("invalid timezone")
		}
	}
	h := &Home{cfg: cfg, zone: zone}
	names := []string{cfg.Slot0, cfg.Slot1}
	for _, name := range names {
		if name != "" && name != "weather" && name != "f1_countdown" {
			return nil, fmt.Errorf("unknown widget: %s", name)
		}
	}
	if cfg.Layout == "two_tall" {
		names = names[:1]
	}
	for _, name := range names {
		if name == "" {
			h.slots = append(h.slots, nil)
			continue
		}
		raw := cfg.Weather
		if name == "f1_countdown" {
			raw = cfg.Countdown
		}
		w, err := widgets.New(name, raw)
		if err != nil {
			return nil, err
		}
		h.slots = append(h.slots, w)
	}
	return h, nil
}
func (h *Home) Start(ctx context.Context) {
	for _, w := range h.slots {
		if w != nil {
			w.Start(ctx)
		}
	}
}
func (h *Home) Stop() {
	for _, w := range h.slots {
		if w != nil {
			w.Stop()
		}
	}
}
func (h *Home) FPS() int { return h.cfg.FrameRate }
func (h *Home) Config() map[string]any {
	options := []map[string]string{{"value": "", "label": "(none)"}, {"value": "weather", "label": "Weather"}, {"value": "f1_countdown", "label": "F1 Countdown"}}
	return map[string]any{"clock_mode": h.cfg.ClockMode, "layout": h.cfg.Layout, "slot_0": h.cfg.Slot0, "slot_1": h.cfg.Slot1, "timezone": h.cfg.Timezone, "fps": h.cfg.FrameRate, "__schema__": map[string]any{"clock_mode": map[string]any{"type": "select", "options": modes}, "layout": map[string]any{"type": "select", "options": layouts}, "slot_0": map[string]any{"type": "select", "options": options}, "slot_1": map[string]any{"type": "select", "options": options}}}
}
func (h *Home) Status() map[string]any {
	slots := map[string]any{}
	for i, w := range h.slots {
		if w != nil {
			slots[fmt.Sprint(i)] = w.Status()
		}
	}
	return map[string]any{"clock_mode": h.cfg.ClockMode, "layout": h.cfg.Layout, "widgets": slots}
}
func (h *Home) Render(img draw.Image, now time.Time) {
	local := now.In(h.zone)
	display.FillRect(img, img.Bounds(), common.RGB(0, 0, 0))
	display.FillRect(img, image.Rect(0, 0, 128, 55), common.RGB(8, 13, 20))
	display.DrawSmallText(img, 7, 5, local.Format("Mon 2 Jan"), common.RGB(155, 168, 183))
	display.DrawSmallText(img, 90, 5, "HOME", common.RGB(82, 181, 244))
	display.DrawText(img, 7, 17, 3, local.Format("3:04"), common.White)
	display.DrawText(img, 98, 20, 1, local.Format("PM"), common.Dim)
	display.DrawSmallText(img, 98, 32, local.Format("MST"), common.Dim)
	if h.cfg.ClockMode != "tz_only" {
		display.DrawSmallText(img, 7, 46, "UTC "+now.UTC().Format("15:04"), common.RGB(82, 181, 244))
	}
	common.Line(img, 55, common.RGB(26, 26, 26))
	widgetTop := 56
	height := 67
	if h.cfg.Layout == "two_tall" {
		height = 136
	} else {
		common.Line(img, 123, common.RGB(26, 26, 26))
	}
	for i, w := range h.slots {
		if w != nil {
			y := widgetTop + i*(height+1)
			bottom := y + height
			// The pair of divider rows makes the lower card one pixel taller;
			// let it use that final row instead of leaving a black seam.
			if h.cfg.Layout == "three_tall" && i == 1 {
				bottom = 192
			}
			w.RenderWidget(common.View{Image: img, Region: image.Rect(0, y, 128, bottom)}, now)
		}
	}
}
