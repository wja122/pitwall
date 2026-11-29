package display

import (
	"image"
	"image/color"
	"image/draw"
)

// F57 is the 5×7 bitmap font. Each rune maps to 7 row bitmasks, MSB is leftmost pixel.
var F57 = map[rune][7]uint8{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'A': {14, 17, 17, 31, 17, 17, 17},
	'B': {30, 17, 17, 30, 17, 17, 30},
	'C': {14, 17, 16, 16, 16, 17, 14},
	'D': {30, 17, 17, 17, 17, 17, 30},
	'E': {31, 16, 16, 30, 16, 16, 31},
	'F': {31, 16, 16, 30, 16, 16, 16},
	'G': {14, 17, 16, 23, 17, 17, 15},
	'H': {17, 17, 17, 31, 17, 17, 17},
	'I': {14, 4, 4, 4, 4, 4, 14},
	'J': {7, 2, 2, 2, 18, 18, 12},
	'K': {17, 18, 20, 24, 20, 18, 17},
	'L': {16, 16, 16, 16, 16, 16, 31},
	'M': {17, 27, 21, 17, 17, 17, 17},
	'N': {17, 25, 21, 19, 17, 17, 17},
	'O': {14, 17, 17, 17, 17, 17, 14},
	'P': {30, 17, 17, 30, 16, 16, 16},
	'Q': {14, 17, 17, 17, 21, 18, 13},
	'R': {30, 17, 17, 30, 20, 18, 17},
	'S': {14, 17, 16, 14, 1, 17, 14},
	'T': {31, 4, 4, 4, 4, 4, 4},
	'U': {17, 17, 17, 17, 17, 17, 14},
	'V': {17, 17, 17, 17, 17, 10, 4},
	'W': {17, 17, 17, 21, 21, 27, 17},
	'X': {17, 17, 10, 4, 10, 17, 17},
	'Y': {17, 17, 10, 4, 4, 4, 4},
	'Z': {31, 1, 2, 4, 8, 16, 31},
	'0': {14, 17, 19, 21, 25, 17, 14},
	'1': {4, 12, 4, 4, 4, 4, 14},
	'2': {14, 17, 1, 6, 8, 16, 31},
	'3': {14, 17, 1, 6, 1, 17, 14},
	'4': {2, 6, 10, 18, 31, 2, 2},
	'5': {31, 16, 30, 1, 1, 17, 14},
	'6': {14, 16, 16, 30, 17, 17, 14},
	'7': {31, 1, 2, 4, 8, 8, 8},
	'8': {14, 17, 17, 14, 17, 17, 14},
	'9': {14, 17, 17, 15, 1, 2, 12},
	'.': {0, 0, 0, 0, 0, 0, 4},
	':': {0, 4, 4, 0, 4, 4, 0},
	'-': {0, 0, 0, 31, 0, 0, 0},
	'+': {0, 4, 4, 31, 4, 4, 0},
	'/': {1, 1, 2, 4, 8, 16, 16},
	'!': {4, 4, 4, 4, 4, 0, 4},
	'<': {1, 2, 4, 8, 4, 2, 1},
	'>': {16, 8, 4, 2, 4, 8, 16},
	'#': {10, 10, 31, 10, 31, 10, 10},
	'%': {24, 25, 2, 4, 8, 19, 3},
	'(': {2, 4, 8, 8, 8, 4, 2},
	')': {8, 4, 2, 2, 2, 4, 8},
	'*': {0, 21, 14, 31, 14, 21, 0},
	'?': {14, 17, 1, 6, 4, 0, 4},
	'°': {12, 12, 0, 0, 0, 0, 0},
}

// F35 is the 3×5 bitmap font. Each rune maps to 5 row bitmasks, MSB is leftmost pixel.
var F35 = map[rune][5]uint8{
	' ': {0, 0, 0, 0, 0},
	'A': {2, 5, 7, 5, 5},
	'B': {6, 5, 6, 5, 6},
	'C': {3, 4, 4, 4, 3},
	'D': {6, 5, 5, 5, 6},
	'E': {7, 4, 6, 4, 7},
	'F': {7, 4, 6, 4, 4},
	'G': {3, 4, 5, 5, 3},
	'H': {5, 5, 7, 5, 5},
	'I': {7, 2, 2, 2, 7},
	'J': {1, 1, 1, 5, 2},
	'K': {5, 6, 4, 6, 5},
	'L': {4, 4, 4, 4, 7},
	'M': {5, 7, 5, 5, 5},
	'N': {5, 6, 5, 3, 5},
	'O': {2, 5, 5, 5, 2},
	'P': {6, 5, 6, 4, 4},
	'Q': {2, 5, 5, 7, 1},
	'R': {6, 5, 6, 5, 5},
	'S': {3, 4, 2, 1, 6},
	'T': {7, 2, 2, 2, 2},
	'U': {5, 5, 5, 5, 2},
	'V': {5, 5, 5, 2, 2},
	'W': {5, 5, 7, 7, 5},
	'X': {5, 2, 2, 2, 5},
	'Y': {5, 5, 2, 2, 2},
	'Z': {7, 1, 2, 4, 7},
	'0': {2, 5, 5, 5, 2},
	'1': {2, 6, 2, 2, 7},
	'2': {2, 5, 1, 2, 7},
	'3': {3, 1, 3, 1, 3},
	'4': {5, 5, 7, 1, 1},
	'5': {7, 4, 6, 1, 6},
	'6': {2, 4, 6, 5, 2},
	'7': {7, 1, 2, 2, 2},
	'8': {2, 5, 2, 5, 2},
	'9': {2, 5, 3, 1, 2},
	'.': {0, 0, 0, 0, 2},
	':': {0, 2, 0, 2, 0},
	'-': {0, 0, 7, 0, 0},
	'+': {0, 2, 7, 2, 0},
	'/': {1, 1, 2, 4, 4},
	'!': {2, 2, 2, 0, 2},
	'<': {1, 2, 4, 2, 1},
	'>': {4, 2, 1, 2, 4},
	'?': {2, 5, 1, 2, 2},
	'#': {5, 7, 5, 7, 5},
	'%': {5, 1, 2, 4, 5},
	'°': {6, 6, 0, 0, 0},
}

// textWidth57 returns the pixel width of s rendered in F57 at the given scale.
func textWidth57(s string, scale int) int {
	if len(s) == 0 {
		return 0
	}
	return (len([]rune(s))-1)*6*scale + 5*scale
}

// textWidth35 returns the pixel width of s rendered in F35 at the given scale.
func textWidth35(s string, scale int) int {
	if len(s) == 0 {
		return 0
	}
	return (len([]rune(s))-1)*4*scale + 3*scale
}

// drawF57 renders text using F57 at the given scale.
// revealX: only draw pixels with x < revealX. Pass a value > display width to draw everything.
func drawF57(img draw.Image, x, y, scale int, text string, c color.RGBA, revealX int) {
	cx := x
	for _, ch := range text {
		glyph, ok := F57[ch]
		if !ok {
			cx += 6 * scale
			continue
		}
		for row, bits := range glyph {
			for col := 0; col < 5; col++ {
				if bits&(1<<(4-col)) == 0 {
					continue
				}
				px := cx + col*scale
				py := y + row*scale
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						if px+sx < revealX {
							setPixel(img, px+sx, py+sy, c)
						}
					}
				}
			}
		}
		cx += 6 * scale
	}
}

// drawF35 renders text using F35 at the given scale.
// revealX: only draw pixels with x < revealX. Pass a value > display width to draw everything.
func drawF35(img draw.Image, x, y, scale int, text string, c color.RGBA, revealX int) {
	cx := x
	for _, ch := range text {
		glyph, ok := F35[ch]
		if !ok {
			cx += 4 * scale
			continue
		}
		for row, bits := range glyph {
			for col := 0; col < 3; col++ {
				if bits&(1<<(2-col)) == 0 {
					continue
				}
				px := cx + col*scale
				py := y + row*scale
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						if px+sx < revealX {
							setPixel(img, px+sx, py+sy, c)
						}
					}
				}
			}
		}
		cx += 4 * scale
	}
}

// setPixel sets a pixel with bounds checking.
func setPixel(img draw.Image, x, y int, c color.RGBA) {
	b := img.Bounds()
	if x >= b.Min.X && x < b.Max.X && y >= b.Min.Y && y < b.Max.Y {
		img.Set(x, y, c)
	}
}

// fillRect fills a rectangle with a solid color.
func fillRect(img draw.Image, r image.Rectangle, c color.RGBA) {
	b := img.Bounds()
	r = r.Intersect(b)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.Set(x, y, c)
		}
	}
}
