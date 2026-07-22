package display

import (
	"image"
	"image/color"
	"image/draw"
)

// F57 is the 5×7 bitmap font. Each rune maps to 7 row bitmasks, MSB is leftmost pixel.
var F57 = map[rune][7]uint8{
	' ': {0b00000, 0b00000, 0b00000, 0b00000, 0b00000, 0b00000, 0b00000},
	'A': {0b01110, 0b10001, 0b10001, 0b11111, 0b10001, 0b10001, 0b10001},
	'B': {0b11110, 0b10001, 0b10001, 0b11110, 0b10001, 0b10001, 0b11110},
	'C': {0b01110, 0b10001, 0b10000, 0b10000, 0b10000, 0b10001, 0b01110},
	'D': {0b11110, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b11110},
	'E': {0b11111, 0b10000, 0b10000, 0b11110, 0b10000, 0b10000, 0b11111},
	'F': {0b11111, 0b10000, 0b10000, 0b11110, 0b10000, 0b10000, 0b10000},
	'G': {0b01110, 0b10001, 0b10000, 0b10111, 0b10001, 0b10001, 0b01111},
	'H': {0b10001, 0b10001, 0b10001, 0b11111, 0b10001, 0b10001, 0b10001},
	'I': {0b01110, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110},
	'J': {0b00111, 0b00010, 0b00010, 0b00010, 0b10010, 0b10010, 0b01100},
	'K': {0b10001, 0b10010, 0b10100, 0b11000, 0b10100, 0b10010, 0b10001},
	'L': {0b10000, 0b10000, 0b10000, 0b10000, 0b10000, 0b10000, 0b11111},
	'M': {0b10001, 0b11011, 0b10101, 0b10001, 0b10001, 0b10001, 0b10001},
	'N': {0b10001, 0b11001, 0b10101, 0b10011, 0b10001, 0b10001, 0b10001},
	'O': {0b01110, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b01110},
	'P': {0b11110, 0b10001, 0b10001, 0b11110, 0b10000, 0b10000, 0b10000},
	'Q': {0b01110, 0b10001, 0b10001, 0b10001, 0b10101, 0b10010, 0b01101},
	'R': {0b11110, 0b10001, 0b10001, 0b11110, 0b10100, 0b10010, 0b10001},
	'S': {0b01110, 0b10001, 0b10000, 0b01110, 0b00001, 0b10001, 0b01110},
	'T': {0b11111, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100},
	'U': {0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b01110},
	'V': {0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b01010, 0b00100},
	'W': {0b10001, 0b10001, 0b10001, 0b10101, 0b10101, 0b11011, 0b10001},
	'X': {0b10001, 0b10001, 0b01010, 0b00100, 0b01010, 0b10001, 0b10001},
	'Y': {0b10001, 0b10001, 0b01010, 0b00100, 0b00100, 0b00100, 0b00100},
	'Z': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b10000, 0b11111},
	'0': {0b01110, 0b10001, 0b10011, 0b10101, 0b11001, 0b10001, 0b01110},
	'1': {0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110},
	'2': {0b01110, 0b10001, 0b00001, 0b00110, 0b01000, 0b10000, 0b11111},
	'3': {0b01110, 0b10001, 0b00001, 0b00110, 0b00001, 0b10001, 0b01110},
	'4': {0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010},
	'5': {0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110},
	'6': {0b01110, 0b10000, 0b10000, 0b11110, 0b10001, 0b10001, 0b01110},
	'7': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000},
	'8': {0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110},
	'9': {0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00010, 0b01100},
	'.': {0b00000, 0b00000, 0b00000, 0b00000, 0b00000, 0b00000, 0b00100},
	':': {0b00000, 0b00100, 0b00100, 0b00000, 0b00100, 0b00100, 0b00000},
	'-': {0b00000, 0b00000, 0b00000, 0b11111, 0b00000, 0b00000, 0b00000},
	'/': {0b00001, 0b00001, 0b00010, 0b00100, 0b01000, 0b10000, 0b10000},
	'!': {0b00100, 0b00100, 0b00100, 0b00100, 0b00100, 0b00000, 0b00100},
	'#': {0b01010, 0b01010, 0b11111, 0b01010, 0b11111, 0b01010, 0b01010},
	'%': {0b11000, 0b11001, 0b00010, 0b00100, 0b01000, 0b10011, 0b00011},
	'?': {0b01110, 0b10001, 0b00001, 0b00110, 0b00100, 0b00000, 0b00100},
	'°': {0b01100, 0b01100, 0b00000, 0b00000, 0b00000, 0b00000, 0b00000},
}

// F35 is the 3×5 bitmap font. Each rune maps to 5 row bitmasks, MSB is leftmost pixel.
var F35 = map[rune][5]uint8{
	' ': {0b000, 0b000, 0b000, 0b000, 0b000},
	'A': {0b010, 0b101, 0b111, 0b101, 0b101},
	'B': {0b110, 0b101, 0b110, 0b101, 0b110},
	'C': {0b011, 0b100, 0b100, 0b100, 0b011},
	'D': {0b110, 0b101, 0b101, 0b101, 0b110},
	'E': {0b111, 0b100, 0b110, 0b100, 0b111},
	'F': {0b111, 0b100, 0b110, 0b100, 0b100},
	'G': {0b011, 0b100, 0b101, 0b101, 0b011},
	'H': {0b101, 0b101, 0b111, 0b101, 0b101},
	'I': {0b111, 0b010, 0b010, 0b010, 0b111},
	'J': {0b001, 0b001, 0b001, 0b101, 0b010},
	'K': {0b101, 0b110, 0b100, 0b110, 0b101},
	'L': {0b100, 0b100, 0b100, 0b100, 0b111},
	'M': {0b101, 0b111, 0b101, 0b101, 0b101},
	'N': {0b101, 0b110, 0b101, 0b011, 0b101},
	'O': {0b010, 0b101, 0b101, 0b101, 0b010},
	'P': {0b110, 0b101, 0b110, 0b100, 0b100},
	'Q': {0b010, 0b101, 0b101, 0b111, 0b001},
	'R': {0b110, 0b101, 0b110, 0b101, 0b101},
	'S': {0b011, 0b100, 0b010, 0b001, 0b110},
	'T': {0b111, 0b010, 0b010, 0b010, 0b010},
	'U': {0b101, 0b101, 0b101, 0b101, 0b010},
	'V': {0b101, 0b101, 0b101, 0b010, 0b010},
	'W': {0b101, 0b101, 0b111, 0b111, 0b101},
	'X': {0b101, 0b010, 0b010, 0b010, 0b101},
	'Y': {0b101, 0b101, 0b010, 0b010, 0b010},
	'Z': {0b111, 0b001, 0b010, 0b100, 0b111},
	'0': {0b010, 0b101, 0b101, 0b101, 0b010},
	'1': {0b010, 0b110, 0b010, 0b010, 0b111},
	'2': {0b010, 0b101, 0b001, 0b010, 0b111},
	'3': {0b011, 0b001, 0b011, 0b001, 0b011},
	'4': {0b101, 0b101, 0b111, 0b001, 0b001},
	'5': {0b111, 0b100, 0b110, 0b001, 0b110},
	'6': {0b010, 0b100, 0b110, 0b101, 0b010},
	'7': {0b111, 0b001, 0b010, 0b010, 0b010},
	'8': {0b010, 0b101, 0b010, 0b101, 0b010},
	'9': {0b010, 0b101, 0b011, 0b001, 0b010},
	'.': {0b000, 0b000, 0b000, 0b000, 0b010},
	':': {0b000, 0b010, 0b000, 0b010, 0b000},
	'-': {0b000, 0b000, 0b111, 0b000, 0b000},
	'/': {0b001, 0b001, 0b010, 0b100, 0b100},
	'!': {0b010, 0b010, 0b010, 0b000, 0b010},
	'?': {0b010, 0b101, 0b001, 0b010, 0b010},
}

// TextWidth57 returns the pixel width of s rendered in F57 at the given scale.
func TextWidth57(s string, scale int) int {
	if len(s) == 0 {
		return 0
	}
	return (len([]rune(s))-1)*6*scale + 5*scale
}

// TextWidth35 returns the pixel width of s rendered in F35 at the given scale.
func TextWidth35(s string, scale int) int {
	if len(s) == 0 {
		return 0
	}
	return (len([]rune(s))-1)*4*scale + 3*scale
}

// Glyph metrics — advance (px between characters) and height, at scale 1.
const (
	F57Advance = 6
	F57Height  = 7
	F35Advance = 4
	F35Height  = 5
)

// DrawF57Centered draws text in F57 horizontally centered at cx.
func DrawF57Centered(img draw.Image, cx, y, scale int, text string, c color.RGBA) {
	x := cx - TextWidth57(text, scale)/2
	DrawF57(img, x, y, scale, text, c, Width+1)
}

// DrawF35Centered draws text in F35 horizontally centered at cx.
func DrawF35Centered(img draw.Image, cx, y, scale int, text string, c color.RGBA) {
	x := cx - TextWidth35(text, scale)/2
	DrawF35(img, x, y, scale, text, c, Width+1)
}

// DrawF57 renders text using F57 at the given scale.
// revealX: only draw pixels with x < revealX. Pass a value > display width to draw everything.
func DrawF57(img draw.Image, x, y, scale int, text string, c color.RGBA, revealX int) {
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
							SetPixel(img, px+sx, py+sy, c)
						}
					}
				}
			}
		}
		cx += 6 * scale
	}
}

// DrawF35 renders text using F35 at the given scale.
// revealX: only draw pixels with x < revealX. Pass a value > display width to draw everything.
func DrawF35(img draw.Image, x, y, scale int, text string, c color.RGBA, revealX int) {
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
							SetPixel(img, px+sx, py+sy, c)
						}
					}
				}
			}
		}
		cx += 4 * scale
	}
}

// SetPixel sets a pixel with bounds checking.
func SetPixel(img draw.Image, x, y int, c color.RGBA) {
	b := img.Bounds()
	if x >= b.Min.X && x < b.Max.X && y >= b.Min.Y && y < b.Max.Y {
		img.Set(x, y, c)
	}
}

// FillRect fills a rectangle with a solid color.
func FillRect(img draw.Image, r image.Rectangle, c color.RGBA) {
	b := img.Bounds()
	r = r.Intersect(b)
	if r.Empty() {
		return
	}
	if sf, ok := img.(subFiller); ok {
		sf.SubFill(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), c)
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.Set(x, y, c)
		}
	}
}

// FillRectColor is FillRect taking (x, y, w, h) directly — the shape
// modules mostly call it in, mirroring Python's fill_rect(canvas, x, y, w,
// h, r, g, b).
func FillRectColor(img draw.Image, x, y, w, h int, c color.RGBA) {
	FillRect(img, image.Rect(x, y, x+w, y+h), c)
}
