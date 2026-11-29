package display

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sync"
	"time"
)

const Width, Height = 128, 192

type Output interface {
	draw.Image
	Render() error
	SetBrightness(int)
	Close()
}

type State struct {
	Brightness int  `json:"brightness"`
	Power      bool `json:"power"`
	TargetFPS  int  `json:"target_fps"`
}

// Driver.Run exclusively owns the matrix and renderer. Setters only update
// desired state, so HTTP handlers never access hardware or block on rendering.
type Driver struct {
	mu     sync.RWMutex
	state  State
	wake   chan struct{}
	output Output
	render func(draw.Image, time.Time)
	Buffer FrameBuffer
}

func NewDriver(output Output, brightness, fps int, render func(draw.Image, time.Time)) (*Driver, error) {
	if brightness < 0 || brightness > 100 || fps < 1 || fps > 120 {
		return nil, fmt.Errorf("invalid brightness or FPS")
	}
	if output == nil || render == nil {
		return nil, fmt.Errorf("output and renderer are required")
	}
	if output.Bounds() != image.Rect(0, 0, Width, Height) {
		return nil, fmt.Errorf("expected %dx%d display, got %v", Width, Height, output.Bounds())
	}
	return &Driver{output: output, render: render, state: State{brightness, true, fps}, wake: make(chan struct{}, 1)}, nil
}
func (d *Driver) State() State { d.mu.RLock(); defer d.mu.RUnlock(); return d.state }
func (d *Driver) notify() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}
func (d *Driver) SetBrightness(n int) error {
	if n < 0 || n > 100 {
		return fmt.Errorf("brightness must be 0..100")
	}
	d.mu.Lock()
	d.state.Brightness = n
	d.mu.Unlock()
	d.notify()
	return nil
}
func (d *Driver) SetPower(on bool) { d.mu.Lock(); d.state.Power = on; d.mu.Unlock(); d.notify() }
func (d *Driver) SetFPS(n int) error {
	if n < 1 || n > 120 {
		return fmt.Errorf("fps must be 1..120")
	}
	d.mu.Lock()
	d.state.TargetFPS = n
	d.mu.Unlock()
	d.notify()
	return nil
}

// Run must be called once. Cancellation blanks the panel before releasing it.
func (d *Driver) Run(ctx context.Context) error {
	defer d.output.Close()
	defer func() {
		draw.Draw(d.output, d.output.Bounds(), image.Black, image.Point{}, draw.Src)
		_ = d.output.Render()
	}()
	frame := image.NewRGBA(image.Rect(0, 0, Width, Height))
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		case <-d.wake:
		}
		if ctx.Err() != nil {
			return nil
		}
		started := time.Now()
		s := d.State()
		draw.Draw(frame, frame.Bounds(), image.Black, image.Point{}, draw.Src)
		if s.Power && s.Brightness > 0 {
			d.render(frame, started)
		}
		// Hardware PWM handles physical brightness; scale only the preview copy.
		brightness := s.Brightness
		if brightness == 0 {
			brightness = 1
		}
		d.output.SetBrightness(brightness)
		draw.Draw(d.output, d.output.Bounds(), frame, image.Point{}, draw.Src)
		if err := d.output.Render(); err != nil {
			return err
		}
		for i := 0; i < len(frame.Pix); i += 4 {
			for j := 0; j < 3; j++ {
				frame.Pix[i+j] = uint8(int(frame.Pix[i+j]) * s.Brightness / 100)
			}
		}
		d.Buffer.Update(frame)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		delay := time.Second/time.Duration(s.TargetFPS) - time.Since(started)
		if delay < 0 {
			delay = 0
		}
		timer.Reset(delay)
	}
}

// Diagnostic exercises orientation, panel boundaries, color channels and motion.
func Diagnostic(img draw.Image, now time.Time) {
	white := color.RGBA{255, 255, 255, 255}
	drawF57(img, 22, 12, 2, "PITWALL", white, Width)
	drawF57(img, 16, 36, 1, "GO DIAGNOSTIC", white, Width)
	for i, c := range []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}} {
		fillRect(img, image.Rect(8+i*40, 54, 40+i*40, 90), c)
	}
	for _, y := range []int{0, 63, 127, 191} {
		fillRect(img, image.Rect(0, y, Width, y+1), white)
	}
	for _, x := range []int{0, 63, 127} {
		fillRect(img, image.Rect(x, 0, x+1, Height), white)
	}
	drawF35(img, 8, 100, 1, "128 X 192", white, Width)
	drawF57(img, 8, 145, 1, now.Format("15:04:05"), white, Width)
	x := int(now.UnixMilli()/40) % Width
	fillRect(img, image.Rect(x, 165, x+3, 184), color.RGBA{0, 255, 255, 255})
}
