package display

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
)

func SmallTextWidth(text string) int { return textWidth35(text, 1) }

// DrawText draws the primary 5x7 font with integer scaling. Unknown glyphs
// advance the cursor without drawing, matching the existing renderer.
func DrawText(img draw.Image, x, y, scale int, text string, c color.RGBA) {
	if scale < 1 {
		return
	}
	drawF57(img, x, y, scale, strings.ToUpper(text), c, img.Bounds().Max.X)
}
func TextWidth(text string, scale int) int {
	if scale < 1 {
		return 0
	}
	return textWidth57(text, scale)
}
func DrawSmallText(img draw.Image, x, y int, text string, c color.RGBA) {
	drawF35(img, x, y, 1, strings.ToUpper(text), c, img.Bounds().Max.X)
}
func FillRect(img draw.Image, rect image.Rectangle, c color.RGBA) { fillRect(img, rect, c) }

// DrawLine uses Bresenham's algorithm and clips each pixel to the canvas.
func DrawLine(img draw.Image, x0, y0, x1, y1 int, c color.RGBA) {
	abs := func(n int) int {
		if n < 0 {
			return -n
		}
		return n
	}
	dx, dy := abs(x1-x0), -abs(y1-y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx + dy
	for {
		setPixel(img, x0, y0, c)
		if x0 == x1 && y0 == y1 {
			return
		}
		twice := 2 * err
		if twice >= dy {
			err += dy
			x0 += sx
		}
		if twice <= dx {
			err += dx
			y0 += sy
		}
	}
}
