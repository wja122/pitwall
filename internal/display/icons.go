package display

import (
	"image/color"
	"image/draw"
)

// DrawIcon blits a bitmap icon at (x, y) in the given colour.
// Each entry in icon is one row, MSB-first, width bits wide — ported from
// display/icons.py's draw_icon.
func DrawIcon(img draw.Image, x, y int, c color.RGBA, icon []uint16, width int) {
	for row, bits := range icon {
		py := y + row
		if py < 0 || py >= Height {
			continue
		}
		for col := 0; col < width; col++ {
			if bits&(1<<(width-1-col)) != 0 {
				px := x + col
				if px >= 0 && px < Width {
					SetPixel(img, px, py, c)
				}
			}
		}
	}
}

// AlertIconWidth is the pixel width of AlertIcon.
const AlertIconWidth = 13

// AlertIcon is a 13×13 alert triangle bitmap — ported from display/icons.py.
var AlertIcon = []uint16{
	0b0000111110000,
	0b0001000001000,
	0b0010001000100,
	0b0100001000010,
	0b1000001000001,
	0b1000001000001,
	0b1000001000001,
	0b1000001000001,
	0b1000000000001,
	0b0100000000010,
	0b0010001000100,
	0b0001000001000,
	0b0000111110000,
}
