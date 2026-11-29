package display

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"sync"
	"testing"
	"time"
)

func TestBufferOwnershipAndConcurrentReaders(t *testing.T) {
	var b FrameBuffer
	src := image.NewRGBA(image.Rect(0, 0, Width, Height))
	src.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	b.Update(src)
	src.SetRGBA(0, 0, color.RGBA{})
	f := b.Frame()
	if f.RGBAAt(0, 0).R != 255 {
		t.Fatal("producer aliases published frame")
	}
	f.SetRGBA(0, 0, color.RGBA{})
	if b.Frame().RGBAAt(0, 0).R != 255 {
		t.Fatal("consumer aliases published frame")
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = b.Frame()
				_ = b.FPS()
			}
		}()
	}
	for i := 0; i < 50; i++ {
		b.Update(src)
	}
	wg.Wait()
}

type fakeOutput struct {
	*image.RGBA
	frames chan *image.RGBA
	closed bool
}

func (m *fakeOutput) Render() error     { m.frames <- clone(m.RGBA); return nil }
func (m *fakeOutput) SetBrightness(int) {}
func (m *fakeOutput) Close()            { m.closed = true }

func TestDriverControlsAndShutdown(t *testing.T) {
	m := &fakeOutput{RGBA: image.NewRGBA(image.Rect(0, 0, Width, Height)), frames: make(chan *image.RGBA, 100)}
	d, err := NewDriver(m, 50, 1, func(img draw.Image, _ time.Time) { img.Set(0, 0, color.RGBA{200, 0, 0, 255}) })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	wait := func(red uint8) {
		t.Helper()
		deadline := time.After(time.Second)
		for {
			select {
			case f := <-m.frames:
				if f.RGBAAt(0, 0).R == red {
					return
				}
			case <-deadline:
				t.Fatalf("no hardware frame with red=%d", red)
			}
		}
	}
	wait(200)
	deadline := time.Now().Add(time.Second)
	for d.Buffer.Frame().RGBAAt(0, 0).R != 100 {
		if time.Now().After(deadline) {
			t.Fatal("preview brightness not applied")
		}
		time.Sleep(time.Millisecond)
	}
	d.SetPower(false)
	wait(0)
	d.SetPower(true)
	wait(200)
	if err := d.SetBrightness(0); err != nil {
		t.Fatal(err)
	}
	wait(0)
	if err := d.SetFPS(0); err == nil {
		t.Fatal("invalid FPS accepted")
	}
	if err := d.SetBrightness(101); err == nil {
		t.Fatal("invalid brightness accepted")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown stalled")
	}
	if !m.closed || m.RGBAAt(0, 0).R != 0 {
		t.Fatal("output not blanked and closed")
	}
}

func TestConcurrentControls(t *testing.T) {
	m := &fakeOutput{RGBA: image.NewRGBA(image.Rect(0, 0, Width, Height)), frames: make(chan *image.RGBA, 10000)}
	d, _ := NewDriver(m, 75, 25, Diagnostic)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = d.SetBrightness(j % 101)
				d.SetPower(j%2 == 0)
				_ = d.SetFPS(j%120 + 1)
				_ = d.State()
				_ = d.Buffer.Frame()
			}
		}()
	}
	wg.Wait()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
