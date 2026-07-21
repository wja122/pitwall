package main

import (
	"image/color"
	"image/draw"
	"math"
)

const (
	displayW = 128
	displayH = 192
)

// clearCanvas fills the entire canvas with black.
func clearCanvas(img draw.Image) {
	black := color.RGBA{0, 0, 0, 255}
	for y := 0; y < displayH; y++ {
		for x := 0; x < displayW; x++ {
			img.Set(x, y, black)
		}
	}
}

// drawFilledCircle draws a filled circle.
func drawFilledCircle(img draw.Image, cx, cy, r int, c color.RGBA) {
	r2 := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r2 {
				setPixel(img, cx+dx, cy+dy, c)
			}
		}
	}
}

// drawGlowCircle draws a filled circle with a soft bloom halo outside the radius.
// The halo fades from c at radius r to black at radius r+glowSize.
func drawGlowCircle(img draw.Image, cx, cy, r, glowSize int, c color.RGBA) {
	outer := r + glowSize
	outer2 := outer * outer
	r2 := r * r

	for dy := -outer; dy <= outer; dy++ {
		for dx := -outer; dx <= outer; dx++ {
			dist2 := dx*dx + dy*dy
			if dist2 > outer2 {
				continue
			}
			x, y := cx+dx, cy+dy

			var col color.RGBA
			if dist2 <= r2 {
				// Inside core: uniform bright, slight centre highlight
				dist := math.Sqrt(float64(dist2))
				factor := 1.0 - dist/float64(r)*0.15
				col = scaleColor(c, factor)
			} else {
				// Bloom halo: linear falloff
				dist := math.Sqrt(float64(dist2))
				factor := (float64(outer) - dist) / float64(glowSize) * 0.55
				col = scaleColor(c, factor)
			}
			setPixel(img, x, y, col)
		}
	}
}

// drawBezelCircle draws an unlit light bezel: dark interior with a dim rim ring.
func drawBezelCircle(img draw.Image, cx, cy, r int) {
	rim := color.RGBA{55, 55, 55, 255} // outer rim
	inner := color.RGBA{18, 8, 8, 255} // very dark red tint for unlit bulb
	r2 := r * r
	rim2 := (r + 1) * (r + 1)

	for dy := -(r + 1); dy <= (r + 1); dy++ {
		for dx := -(r + 1); dx <= (r + 1); dx++ {
			dist2 := dx*dx + dy*dy
			if dist2 > rim2 {
				continue
			}
			x, y := cx+dx, cy+dy
			if dist2 <= r2 {
				setPixel(img, x, y, inner)
			} else {
				setPixel(img, x, y, rim)
			}
		}
	}
}

// drawVLine draws a vertical line of given width at x, spanning full display height.
func drawVLine(img draw.Image, x, width int, c color.RGBA) {
	for dx := 0; dx < width; dx++ {
		for y := 0; y < displayH; y++ {
			setPixel(img, x+dx, y, c)
		}
	}
}

// drawGreenSweep renders the reveal sweep at sweepX with a fading leading edge.
func drawGreenSweep(img draw.Image, sweepX int) {
	// Leading bright column
	drawVLine(img, sweepX, 1, color.RGBA{0, 230, 0, 255})
	// Fade forward (right of sweep, against black)
	for i := 1; i <= 4; i++ {
		factor := float64(4-i) / 4.0 * 0.6
		drawVLine(img, sweepX+i, 1, scaleColor(color.RGBA{0, 230, 0, 255}, factor))
	}
}

// scaleColor multiplies each channel of c by factor, clamping to [0,255].
func scaleColor(c color.RGBA, factor float64) color.RGBA {
	if factor <= 0 {
		return color.RGBA{0, 0, 0, 255}
	}
	if factor > 1 {
		factor = 1
	}
	return color.RGBA{
		R: uint8(float64(c.R) * factor),
		G: uint8(float64(c.G) * factor),
		B: uint8(float64(c.B) * factor),
		A: 255,
	}
}
