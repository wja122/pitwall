package main

import (
	"image"
	"image/color"
)

// RenderBootScreen draws the immediate, intentionally static early-boot
// screen. Keeping this to one frame makes the splash binary available before
// network setup, D-Bus, or any portal dependencies have started.
func RenderBootScreen(m *Matrix) {
	clearCanvas(m)

	red := color.RGBA{220, 12, 24, 255}
	white := color.RGBA{236, 236, 236, 255}
	dim := color.RGBA{120, 126, 136, 255}
	green := color.RGBA{20, 210, 112, 255}

	fillRect(m, image.Rect(0, 0, displayW, 4), red)
	fillRect(m, image.Rect(18, 50, displayW-18, 51), color.RGBA{52, 55, 60, 255})

	name := "PITWALL"
	nameX := (displayW - textWidth57(name, 3)) / 2
	drawF57(m, nameX, 67, 3, name, white, displayW)

	phase := "STARTING"
	phaseX := (displayW - textWidth35(phase, 2)) / 2
	drawF35(m, phaseX, 118, 2, phase, dim, displayW)

	// A fixed green status light communicates that the early display process
	// itself has reached the panel, without a timer or frame loop.
	drawFilledCircle(m, displayW/2, 148, 4, green)
	drawF35(m, 29, 164, 1, "SYSTEM BOOT", dim, displayW)
	_ = m.Render()
}
