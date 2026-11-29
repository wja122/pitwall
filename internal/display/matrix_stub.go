//go:build !hardware

package display

import "image"

const IsStub = true

type MatrixConfig struct {
	Rows, Cols, ChainLength, Parallel, Brightness, GpioSlowdown int
	HardwareMapping, PixelMapperConfig                          string
	DisableHardwarePulsing                                      bool
}

// Matrix has no timing or HTTP responsibilities; Driver owns both frame timing
// and publishing preview frames, identically for software and hardware builds.
type Matrix struct{ *image.RGBA }

func NewMatrix(_ MatrixConfig) (*Matrix, error) {
	return &Matrix{image.NewRGBA(image.Rect(0, 0, Width, Height))}, nil
}
func (m *Matrix) Render() error     { return nil }
func (m *Matrix) SetBrightness(int) {}
func (m *Matrix) Close()            {}
