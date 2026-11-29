package web

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"net/http"
	"sync"
	"time"

	"pitwall/internal/display"
)

// All viewers share a single encoded frame. Encoding holds no render-loop lock.
type stream struct {
	buffer  *display.FrameBuffer
	mu      sync.Mutex
	version uint64
	jpeg    []byte
}

func newStream(buffer *display.FrameBuffer) *stream { return &stream{buffer: buffer} }
func (s *stream) frame() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	img, version := s.buffer.Snapshot()
	if len(s.jpeg) > 0 && version == s.version {
		return s.jpeg
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, ledFrame(img), &jpeg.Options{Quality: 88})
	s.jpeg = b.Bytes()
	s.version = version
	return s.jpeg
}
func (s *stream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store")
	ticker := time.NewTicker(time.Second / 15)
	defer ticker.Stop()
	rc := http.NewResponseController(w)
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
		frame := s.frame()
		_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame)); err != nil {
			return
		}
		if _, err := w.Write(frame); err != nil {
			return
		}
		if _, err := fmt.Fprint(w, "\r\n"); err != nil {
			return
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}

// Match the existing preview's 5x circular emitters and 30% Gaussian glow.
func ledFrame(src *image.RGBA) *image.RGBA {
	const scale = 5
	w, h := src.Bounds().Dx()*scale, src.Bounds().Dy()*scale
	base := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*base.Stride + x*4
			base.Pix[i+3] = 255
			dx, dy := x%scale-2, y%scale-2
			if float64(dx*dx+dy*dy) <= math.Pow(scale*.63/2, 2) {
				j := src.PixOffset(src.Rect.Min.X+x/scale, src.Rect.Min.Y+y/scale)
				copy(base.Pix[i:i+3], src.Pix[j:j+3])
			}
		}
	}
	const radius = 9
	var kernel [radius*2 + 1]float32
	sum := float32(0)
	for i := -radius; i <= radius; i++ {
		v := float32(math.Exp(-float64(i*i) / 18))
		kernel[i+radius] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	tmp := make([]float32, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			for k := -radius; k <= radius; k++ {
				xx := max(0, min(w-1, x+k))
				weight := kernel[k+radius]
				j := y*base.Stride + xx*4
				dst := (y*w + x) * 3
				for c := 0; c < 3; c++ {
					tmp[dst+c] += float32(base.Pix[j+c]) * weight
				}
			}
		}
	}
	out := image.NewRGBA(base.Rect)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var glow [3]float32
			for k := -radius; k <= radius; k++ {
				yy := max(0, min(h-1, y+k))
				j := (yy*w + x) * 3
				weight := kernel[k+radius]
				for c := 0; c < 3; c++ {
					glow[c] += tmp[j+c] * weight
				}
			}
			i := y*out.Stride + x*4
			for c := 0; c < 3; c++ {
				out.Pix[i+c] = uint8(min(float32(255), float32(base.Pix[i+c])+glow[c]*.30))
			}
			out.Pix[i+3] = 255
		}
	}
	return out
}
