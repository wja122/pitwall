//go:build hardware && cgo

package display

/*
#cgo CFLAGS: -I${SRCDIR}/../../startup/vendor/rpi-rgb-led-matrix/include
#cgo LDFLAGS: -lrgbmatrix -lstdc++ -lm -lpthread -lrt
#include <led-matrix-c.h>
#include <stdlib.h>
#include <stdio.h>

// The runtime-options struct treats zero as unspecified. Flags preserve an
// explicitly configured zero slowdown as well as disabling privilege dropping.
static struct RGBLedMatrix *pitwall_create(struct RGBLedMatrixOptions *opts, int slowdown) {
  char speed[48];
  snprintf(speed, sizeof(speed), "--led-slowdown-gpio=%d", slowdown);
  char program[] = "pitwall";
  char privileges[] = "--led-no-drop-privs";
  char *args[] = {program, speed, privileges, NULL};
  return led_matrix_create_from_options_const_argv(opts, 3, args);
}
*/
import "C"

import (
	"fmt"
	"image"
	"image/color"
	"unsafe"
)

const IsStub = false

// MatrixConfig mirrors only the options we care about.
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
	m      *C.struct_RGBLedMatrix
	canvas *C.struct_LedCanvas
	w, h   int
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

	m := C.pitwall_create(&opts, C.int(cfg.GpioSlowdown))
	if m == nil {
		return nil, fmt.Errorf("led_matrix_create_from_options returned nil — check hardware and root")
	}

	offscreen := C.led_matrix_create_offscreen_canvas(m)

	var cw, ch C.int
	C.led_canvas_get_size(offscreen, &cw, &ch)

	return &Matrix{m: m, canvas: offscreen, w: int(cw), h: int(ch)}, nil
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

// ── draw.Image interface ──────────────────────────────────────────────────────

func (m *Matrix) Bounds() image.Rectangle { return image.Rect(0, 0, m.w, m.h) }
func (m *Matrix) ColorModel() color.Model { return color.RGBAModel }
func (m *Matrix) At(x, y int) color.Color { return color.Black } // no hardware readback needed

func (m *Matrix) Set(x, y int, c color.Color) {
	r, g, b, _ := c.RGBA()
	C.led_canvas_set_pixel(m.canvas, C.int(x), C.int(y),
		C.uint8_t(r>>8), C.uint8_t(g>>8), C.uint8_t(b>>8))
}

func (m *Matrix) SetBrightness(value int) { C.led_matrix_set_brightness(m.m, C.uint8_t(value)) }
