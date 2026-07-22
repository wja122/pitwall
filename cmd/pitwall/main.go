// Command pitwall is the Go port of the Pitwall display system.
//
// This is Step 3 of the port (see GO_PORT.md): config, the display driver,
// and the frame buffer are wired up. No real modules exist yet (that's
// Steps 7+), so main.go activates a trivial placeholder module — just
// enough to exercise Driver.SetModule end to end and keep something on the
// panel while the rest of the module system gets built out.
package main

import (
	"image/color"
	"image/draw"
	"log"

	"pitwall/internal/config"
	"pitwall/internal/display"
	"pitwall/internal/modules"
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
	drv.Start()
	defer drv.Stop()

	drv.SetModule(&placeholderModule{})

	log.Println("pitwall: signs of life — driver running, \"PITWALL\" active")
	log.Println("Seeing if this is actually updating or not")
	select {} // block forever; systemd/SSH stop the process to exit
}

// placeholderModule renders "PITWALL" centered at 1 FPS. It stands in for
// the real modules (clock, f1_timing, ...) arriving in later steps.
type placeholderModule struct{}

func (p *placeholderModule) Name() string { return "placeholder" }
func (p *placeholderModule) Description() string {
	return "Static PITWALL splash while modules are being ported"
}
func (p *placeholderModule) DefaultFPS() int                        { return 1 }
func (p *placeholderModule) Start()                                 {}
func (p *placeholderModule) Stop()                                  {}
func (p *placeholderModule) GetConfig() map[string]any              { return map[string]any{} }
func (p *placeholderModule) SetConfig(map[string]any)               {}
func (p *placeholderModule) GetStatus() map[string]any              { return map[string]any{} }
func (p *placeholderModule) SetupFields() []modules.FieldDescriptor { return nil }

func (p *placeholderModule) Render(img draw.Image) {
	const text = "PITWALL"
	const scale = 3
	white := color.RGBA{235, 235, 235, 255}

	tw := display.TextWidth57(text, scale)
	x := (display.Width - tw) / 2
	y := (display.Height - 7*scale) / 2

	tw2 := display.TextWidth57("testing a second line", 5)
	x2 := (display.Width - tw2) / 4
	y2 := (display.Height - 7) / 4

	display.DrawF57(img, x, y, scale, text, white, display.Width+1)
	display.DrawF57(img, x2, y2, 7, "testing a second line", white, display.Width+2)
}
