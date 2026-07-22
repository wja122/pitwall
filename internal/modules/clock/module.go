// Package clock is a placeholder for the real clock module (GO_PORT.md
// Step 7 — time display + OWM weather). For now it just proves the
// registry/driver/module plumbing works end to end by rendering a static
// "PITWALL OK" message.
package clock

import (
	"image/color"
	"image/draw"

	"pitwall/internal/display"
	"pitwall/internal/modules"
)

func init() {
	modules.Register("clock", "Clock", 1, nil, func(cfg map[string]any) modules.Module {
		return &Module{}
	})
}

// Module is the placeholder clock module.
type Module struct{}

func (m *Module) Name() string        { return "clock" }
func (m *Module) Description() string { return "Clock" }
func (m *Module) DefaultFPS() int     { return 1 }
func (m *Module) Start()              {}
func (m *Module) Stop()               {}

func (m *Module) GetConfig() map[string]any              { return map[string]any{} }
func (m *Module) SetConfig(map[string]any)               {}
func (m *Module) GetStatus() map[string]any              { return map[string]any{} }
func (m *Module) SetupFields() []modules.FieldDescriptor { return nil }

func (m *Module) Render(img draw.Image) {
	const text = "PITWALL OK"
	const scale = 2
	white := color.RGBA{255, 255, 255, 255}

	tw := display.TextWidth57(text, scale)
	x := (display.Width - tw) / 2
	y := (display.Height - 7*scale) / 2

	display.DrawF57(img, x, y, scale, text, white, display.Width+1)
}
