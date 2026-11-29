package display

import (
	"image"
	"sync"
	"time"
)

// FrameBuffer owns its pixels. Neither producers nor consumers retain aliases.
type FrameBuffer struct {
	mu      sync.RWMutex
	frame   *image.RGBA
	times   []time.Time
	version uint64
}

func (b *FrameBuffer) Update(src *image.RGBA) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.frame = clone(src)
	b.version++
	now := time.Now()
	b.times = append(b.times, now)
	for len(b.times) > 1 && now.Sub(b.times[0]) > 2*time.Second {
		b.times = b.times[1:]
	}
}
func (b *FrameBuffer) Frame() *image.RGBA {
	frame, _ := b.Snapshot()
	return frame
}
func (b *FrameBuffer) Snapshot() (*image.RGBA, uint64) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.frame == nil {
		return image.NewRGBA(image.Rect(0, 0, Width, Height)), b.version
	}
	return clone(b.frame), b.version
}
func (b *FrameBuffer) FPS() float64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if len(b.times) < 2 || time.Since(b.times[len(b.times)-1]) > 2*time.Second {
		return 0
	}
	return float64(len(b.times)-1) / b.times[len(b.times)-1].Sub(b.times[0]).Seconds()
}
func clone(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		copy(dst.Pix[dst.PixOffset(src.Rect.Min.X, y):][:src.Rect.Dx()*4], src.Pix[src.PixOffset(src.Rect.Min.X, y):][:src.Rect.Dx()*4])
	}
	return dst
}
