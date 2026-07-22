// Package display drives the 128×192 RGB LED matrix: the CGo wrapper around
// librgbmatrix (or its software stub), bitmap font rendering, and draw
// primitives. Ported from startup/ (matrix.go, matrix_stub.go, draw.go,
// font.go) and display/renderer.py, display/fonts.py, display/icons.py.
package display

/*
#cgo CFLAGS: -I${SRCDIR}/../../third_party/rpi-rgb-led-matrix/include
#cgo LDFLAGS: ${SRCDIR}/../../third_party/rpi-rgb-led-matrix/lib/librgbmatrix.a -lstdc++ -lm
#include <led-matrix-c.h>
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"image"
	"image/color"
	"unsafe"
)

// IsStub reports whether this build is the software fallback (no real
// hardware). This build is the real thing.
const IsStub = false

// MatrixConfig mirrors only the rgbmatrix options Pitwall cares about.
type MatrixConfig struct {
	Rows                   int
	Cols                   int
	ChainLength            int
	Parallel               int
	Brightness             int
	HardwareMapping        string
	PixelMapperConfig      string
	GpioSlowdown           int
	DisableHardwarePulsing bool
}

// Matrix wraps the hzeller C LED matrix with an offscreen (double-buffer) canvas.
// It implements draw.Image so it can be passed directly to all draw helpers.
type Matrix struct {
	m         *C.struct_RGBLedMatrix
	canvas    *C.struct_LedCanvas
	w, h      int
	zeroFrame []byte // pre-zeroed, reused by rawRGB — see its comment
}

// NewMatrix creates and initialises the LED matrix with the given config.
func NewMatrix(cfg MatrixConfig) (*Matrix, error) {
	hwm := C.CString(cfg.HardwareMapping)
	defer C.free(unsafe.Pointer(hwm))
	pmc := C.CString(cfg.PixelMapperConfig)
	defer C.free(unsafe.Pointer(pmc))

	opts := C.struct_RGBLedMatrixOptions{}
	opts.rows = C.int(cfg.Rows)
	opts.cols = C.int(cfg.Cols)
	opts.chain_length = C.int(cfg.ChainLength)
	opts.parallel = C.int(cfg.Parallel)
	opts.brightness = C.int(cfg.Brightness)
	opts.hardware_mapping = hwm
	opts.pixel_mapper_config = pmc
	if cfg.DisableHardwarePulsing {
		opts.disable_hardware_pulsing = C.bool(true)
	}

	// gpio_slowdown and privilege-dropping live on the separate runtime
	// options struct, not RGBLedMatrixOptions.
	rtOpts := C.struct_RGBLedRuntimeOptions{}
	rtOpts.gpio_slowdown = C.int(cfg.GpioSlowdown)
	rtOpts.drop_privileges = 0 // stay root: GPIO access requires it

	m := C.led_matrix_create_from_options_and_rt_options(&opts, &rtOpts)
	if m == nil {
		return nil, fmt.Errorf("led_matrix_create_from_options_and_rt_options returned nil — check hardware and root")
	}

	offscreen := C.led_matrix_create_offscreen_canvas(m)

	var cw, ch C.int
	C.led_canvas_get_size(offscreen, &cw, &ch)

	return &Matrix{m: m, canvas: offscreen, w: int(cw), h: int(ch), zeroFrame: make([]byte, int(cw)*int(ch)*3)}, nil
}

// Render pushes the offscreen canvas to the display (vsync swap).
func (m *Matrix) Render() error {
	m.canvas = C.led_matrix_swap_on_vsync(m.m, m.canvas)
	return nil
}

// Close shuts down the matrix and releases hardware resources.
func (m *Matrix) Close() {
	C.led_matrix_delete(m.m)
}

// SetBrightness updates panel brightness (0-100) at runtime.
func (m *Matrix) SetBrightness(brightness int) {
	C.led_matrix_set_brightness(m.m, C.uint8_t(brightness))
}

// rawRGB returns raw RGB bytes for the FrameBuffer/web preview. Real hardware
// can't be read back, so — same documented limitation as display/driver.py —
// this always returns a zeroed frame; the web preview stays dark for real
// hardware until a software mirror is worth the cost of maintaining one.
// The zeroed slice is preallocated once and reused (it's never mutated by
// any caller — FrameBuffer.Update only ever reads it) rather than
// allocating and immediately discarding 73KB every single frame at 25fps.
func (m *Matrix) rawRGB() []byte {
	return m.zeroFrame
}

// ── draw.Image interface ──────────────────────────────────────────────────────

func (m *Matrix) Bounds() image.Rectangle { return image.Rect(0, 0, m.w, m.h) }
func (m *Matrix) ColorModel() color.Model { return color.RGBAModel }
func (m *Matrix) At(x, y int) color.Color { return color.Black } // no hardware readback needed

func (m *Matrix) Set(x, y int, c color.Color) {
	r, g, b, _ := c.RGBA()
	C.led_canvas_set_pixel(m.canvas, C.int(x), C.int(y),
		C.uint8_t(r>>8), C.uint8_t(g>>8), C.uint8_t(b>>8))
}

// ── Batch fast paths ─────────────────────────────────────────────────────────
//
// ClearCanvas/FillRect in draw.go and font.go opportunistically use these
// (via the clearer/subFiller interfaces) instead of looping Set() per pixel.
// Every solid fill — the flag bar, header backgrounds, sector bars, penalty
// boxes, full-screen overlay takeovers — was previously one CGo call per
// pixel; a single 128×192 full-canvas fill alone was 24,576 individual CGo
// crossings. That's real, constant CPU (and heat) load on every frame at
// 25fps, and sustained heat on a Pi4 with no active cooling is exactly what
// triggers thermal throttling — a very plausible cause of "smooth at first,
// jerky after running a while."
//
// clipCanvas (internal/modules/f1timing) deliberately does NOT implement
// these — it needs each pixel's Y-clipped individually, so it falls through
// to the safe per-pixel path automatically (a batch subfill would ignore
// the clip and bleed into the static zone).

// Clear fills the entire canvas with black in one CGo call.
func (m *Matrix) Clear() {
	C.led_canvas_clear(m.canvas)
}

// SubFill fills a rectangle with a solid color in one CGo call.
func (m *Matrix) SubFill(x, y, w, h int, c color.Color) {
	r, g, b, _ := c.RGBA()
	C.led_canvas_subfill(m.canvas, C.int(x), C.int(y), C.int(w), C.int(h),
		C.uint8_t(r>>8), C.uint8_t(g>>8), C.uint8_t(b>>8))
}
