package display

import (
	"sync"
	"time"
)

// FrameBuffer stores the most-recently rendered frame as raw RGB bytes
// (width*height*3) and tracks a rolling FPS. The display goroutine writes
// via Update after each render; HTTP goroutines read via Frame/FPS for the
// web preview and status endpoints. Ported from display/buffer.py.
type FrameBuffer struct {
	mu     sync.Mutex
	width  int
	height int

	frame []byte

	fps         float64
	lastFPSTime time.Time
	frameCount  int
}

// NewFrameBuffer creates a zeroed frame buffer of the given dimensions.
func NewFrameBuffer(width, height int) *FrameBuffer {
	return &FrameBuffer{
		width:       width,
		height:      height,
		frame:       make([]byte, width*height*3),
		lastFPSTime: time.Now(),
	}
}

// Update is called by the display goroutine after each frame swap.
func (f *FrameBuffer) Update(rawRGB []byte) {
	now := time.Now()
	f.mu.Lock()
	defer f.mu.Unlock()

	f.frame = rawRGB
	f.frameCount++
	if elapsed := now.Sub(f.lastFPSTime).Seconds(); elapsed >= 1.0 {
		f.fps = float64(f.frameCount) / elapsed
		f.frameCount = 0
		f.lastFPSTime = now
	}
}

// Frame returns the most recently captured frame's raw RGB bytes.
func (f *FrameBuffer) Frame() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frame
}

// FPS returns the rolling frames-per-second measured over the last ~1s window.
func (f *FrameBuffer) FPS() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fps
}

func (f *FrameBuffer) Width() int  { return f.width }
func (f *FrameBuffer) Height() int { return f.height }
