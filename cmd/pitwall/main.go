// Command pitwall is the Go port of the Pitwall display system.
//
// This is Step 1 of the port (see GO_PORT.md): scaffolding + the display
// package copied from startup/. It only proves the matrix initialises and
// renders — the config/driver/module system arrives in later steps.
package main

import (
	"image/color"
	"log"

	"pitwall/internal/display"
)

func main() {
	m, err := display.NewMatrix(display.MatrixConfig{
		Rows:                   64,
		Cols:                   64,
		ChainLength:            3,
		Parallel:               2,
		Brightness:             64,
		HardwareMapping:        "regular",
		PixelMapperConfig:      "Rotate:90",
		GpioSlowdown:           6,
		DisableHardwarePulsing: true,
	})
	if err != nil {
		log.Fatalf("matrix init: %v", err)
	}
	defer m.Close()

	const text = "PITWALL"
	const scale = 3
	white := color.RGBA{235, 235, 235, 255}

	tw := display.TextWidth57(text, scale)
	x := (display.Width - tw) / 2
	y := (display.Height - 7*scale) / 2

	display.ClearCanvas(m)
	display.DrawF57(m, x, y, scale, text, white, display.Width+1)

	if err := m.Render(); err != nil {
		log.Fatalf("render: %v", err)
	}

	log.Println("pitwall: signs of life — \"PITWALL\" rendered, holding")
	select {} // block forever; systemd/SSH stop the process to exit
}
