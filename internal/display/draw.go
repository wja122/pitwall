package display

import (
	"image/color"
	"image/draw"
	"math"
)

// Canvas dimensions, in post-Rotate:90 pixel coordinates.
const (
	Width  = 128
	Height = 192
)

// clearer and subFiller are optionally implemented by draw.Image values
// (Matrix, both real and stub) to batch a whole-canvas clear or rectangle
// fill into a single call instead of looping Set() per pixel. See the
// "Batch fast paths" comment in matrix.go for why this matters.
type clearer interface{ Clear() }
type subFiller interface {
	SubFill(x, y, w, h int, c color.Color)
}

// ClearCanvas fills the entire canvas with black.
func ClearCanvas(img draw.Image) {
	if c, ok := img.(clearer); ok {
		c.Clear()
		return
	}
	black := color.RGBA{0, 0, 0, 255}
	for y := 0; y < Height; y++ {
		for x := 0; x < Width; x++ {
			img.Set(x, y, black)
		}
	}
}

// DrawFilledCircle draws a filled circle.
func DrawFilledCircle(img draw.Image, cx, cy, r int, c color.RGBA) {
	r2 := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r2 {
				SetPixel(img, cx+dx, cy+dy, c)
			}
		}
	}
}

// DrawGlowCircle draws a filled circle with a soft bloom halo outside the radius.
// The halo fades from c at radius r to black at radius r+glowSize.
func DrawGlowCircle(img draw.Image, cx, cy, r, glowSize int, c color.RGBA) {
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
				col = ScaleColor(c, factor)
			} else {
				// Bloom halo: linear falloff
				dist := math.Sqrt(float64(dist2))
				factor := (float64(outer) - dist) / float64(glowSize) * 0.55
				col = ScaleColor(c, factor)
			}
			SetPixel(img, x, y, col)
		}
	}
}

// DrawBezelCircle draws an unlit light bezel: dark interior with a dim rim ring.
func DrawBezelCircle(img draw.Image, cx, cy, r int) {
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
				SetPixel(img, x, y, inner)
			} else {
				SetPixel(img, x, y, rim)
			}
		}
	}
}

// DrawVLine draws a vertical line of given width at x, spanning full display height.
func DrawVLine(img draw.Image, x, width int, c color.RGBA) {
	for dx := 0; dx < width; dx++ {
		for y := 0; y < Height; y++ {
			SetPixel(img, x+dx, y, c)
		}
	}
}

// DrawHLine draws a horizontal line of width w starting at (x, y).
func DrawHLine(img draw.Image, x, y, w int, c color.RGBA) {
	for dx := 0; dx < w; dx++ {
		SetPixel(img, x+dx, y, c)
	}
}

// ScaleColor multiplies each channel of c by factor, clamping to [0,255].
func ScaleColor(c color.RGBA, factor float64) color.RGBA {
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
