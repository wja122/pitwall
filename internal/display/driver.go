package display

import (
	"log"
	"sync"
	"time"

	"pitwall/internal/modules"
)

// DriverConfig configures the initial state of a Driver.
type DriverConfig struct {
	Brightness   int
	GpioSlowdown int
}

// Driver owns the display goroutine, the active module, and the frame
// buffer fed to the (eventual) web preview. Ported from display/driver.py.
//
// Unlike the Python version, there's no runtime rgbmatrix-import check: the
// real-vs-stub Matrix split already happened at compile time (matrix.go vs
// matrix_stub.go), so Driver just uses whichever Matrix this build produced.
type Driver struct {
	matrix      *Matrix
	frameBuffer *FrameBuffer

	moduleMu sync.Mutex
	module   modules.Module

	stateMu    sync.RWMutex
	fps        float64
	power      bool
	brightness int

	stopCh chan struct{}
	doneCh chan struct{}
}

// NewDriver initialises the matrix (real or stub, per build) with Pitwall's
// confirmed-working hardware settings and returns a ready-to-Start Driver.
func NewDriver(cfg DriverConfig) (*Driver, error) {
	m, err := NewMatrix(MatrixConfig{
		Rows:                   64,
		Cols:                   64,
		ChainLength:            3,
		Parallel:               2,
		Brightness:             cfg.Brightness,
		HardwareMapping:        "regular",
		PixelMapperConfig:      "Rotate:90",
		GpioSlowdown:           cfg.GpioSlowdown,
		DisableHardwarePulsing: true,
	})
	if err != nil {
		return nil, err
	}

	return &Driver{
		matrix:      m,
		frameBuffer: NewFrameBuffer(Width, Height),
		fps:         1.0,
		power:       true,
		brightness:  cfg.Brightness,
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}, nil
}

// Start begins the render goroutine.
func (d *Driver) Start() {
	go d.run()
}

// Stop signals the render goroutine to exit and waits for it to finish.
func (d *Driver) Stop() {
	close(d.stopCh)
	<-d.doneCh
	d.matrix.Close()
}

// SetModule stops the previous module (if any), makes m active, and starts
// it. m's DefaultFPS becomes the new render rate.
func (d *Driver) SetModule(m modules.Module) {
	d.moduleMu.Lock()
	defer d.moduleMu.Unlock()

	if d.module != nil {
		d.module.Stop()
	}
	d.module = m
	d.setFPS(float64(m.DefaultFPS()))
	m.Start()
}

// SetBrightness clamps to [0,100] and pushes it to the matrix.
func (d *Driver) SetBrightness(b int) {
	if b < 0 {
		b = 0
	} else if b > 100 {
		b = 100
	}
	d.stateMu.Lock()
	d.brightness = b
	d.stateMu.Unlock()
	d.matrix.SetBrightness(b)
}

// SetPower turns rendering on/off; the display goes black when off but the
// render loop keeps running (so it resumes instantly on SetPower(true)).
func (d *Driver) SetPower(on bool) {
	d.stateMu.Lock()
	d.power = on
	d.stateMu.Unlock()
}

// SetFPS sets the render rate directly (bypassing the active module's
// DefaultFPS) — e.g. for a web UI override.
func (d *Driver) SetFPS(fps float64) {
	d.stateMu.Lock()
	d.setFPS(fps)
	d.stateMu.Unlock()
}

// setFPS must be called with stateMu held.
func (d *Driver) setFPS(fps float64) {
	if fps < 1.0 {
		fps = 1.0
	}
	d.fps = fps
}

// FrameBuffer exposes the captured-frame buffer for the web preview/status endpoints.
func (d *Driver) FrameBuffer() *FrameBuffer { return d.frameBuffer }

// ActiveModule returns the currently active module, or nil if none is set.
func (d *Driver) ActiveModule() modules.Module {
	d.moduleMu.Lock()
	defer d.moduleMu.Unlock()
	return d.module
}

// Brightness returns the current brightness (0-100).
func (d *Driver) Brightness() int {
	d.stateMu.RLock()
	defer d.stateMu.RUnlock()
	return d.brightness
}

// Power reports whether rendering is currently on.
func (d *Driver) Power() bool {
	d.stateMu.RLock()
	defer d.stateMu.RUnlock()
	return d.power
}

func (d *Driver) run() {
	defer close(d.doneCh)

	for {
		select {
		case <-d.stopCh:
			return
		default:
		}

		frameStart := time.Now()

		d.moduleMu.Lock()
		m := d.module
		d.moduleMu.Unlock()

		d.stateMu.RLock()
		power, fps := d.power, d.fps
		d.stateMu.RUnlock()

		ClearCanvas(d.matrix)

		if power {
			if m != nil {
				renderModule(m, d.matrix)
			}
			GetOverlayManager().RenderFull(d.matrix)
		}

		_ = d.matrix.Render()
		d.frameBuffer.Update(d.matrix.rawRGB())

		elapsed := time.Since(frameStart)
		if sleepFor := time.Duration(float64(time.Second)/fps) - elapsed; sleepFor > 0 {
			time.Sleep(sleepFor)
		}
	}
}

// renderModule calls m.Render, converting any panic into a logged error so
// one broken module can't take down the display goroutine.
func renderModule(m modules.Module, img *Matrix) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[display] render panic in %q: %v", m.Name(), r)
		}
	}()
	m.Render(img)
}
