//go:build !cgo

package display

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"sync"
	"time"
)

// IsStub reports whether this build is the software fallback (no real
// hardware). This build is the stub.
const IsStub = true

// StubPreviewAddr is the address the software-fallback preview server listens on.
const StubPreviewAddr = ":7500"

// MatrixConfig satisfies the same interface as the real (CGo) build.
// Duplicated here (rather than shared with matrix.go) because that file is
// excluded from the build entirely when cgo is disabled.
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

// Matrix is a software stub for non-Pi builds.
// It renders to an in-memory RGBA buffer and serves a live MJPEG preview
// at http://localhost:7500/ — open it in a browser to watch the display.
type Matrix struct {
	pix  []uint8 // flat RGBA, w*h*4 bytes
	w, h int
	mu   sync.RWMutex
	last []byte // latest JPEG frame
}

// NewMatrix satisfies the same interface as the real (CGo) build.
func NewMatrix(_ MatrixConfig) (*Matrix, error) {
	m := &Matrix{
		w:   Width,
		h:   Height,
		pix: make([]uint8, Width*Height*4),
	}
	go m.servePreview()
	fmt.Printf("\n  pitwall stub — live preview at http://localhost%s/\n\n", StubPreviewAddr)
	return m, nil
}

// ── draw.Image interface ──────────────────────────────────────────────────────

func (m *Matrix) Bounds() image.Rectangle { return image.Rect(0, 0, m.w, m.h) }
func (m *Matrix) ColorModel() color.Model { return color.RGBAModel }
func (m *Matrix) At(_, _ int) color.Color { return color.Black }

// Clear and SubFill mirror the real build's batch fast paths (see
// matrix.go) so stub-mode behavior matches exactly — no perf need here
// (there's no CGo call to save), just interface parity.

func (m *Matrix) Clear() {
	m.SubFill(0, 0, m.w, m.h, color.RGBA{0, 0, 0, 255})
}

func (m *Matrix) SubFill(x, y, w, h int, c color.Color) {
	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			m.Set(px, py, c)
		}
	}
}

func (m *Matrix) Set(x, y int, c color.Color) {
	if x < 0 || x >= m.w || y < 0 || y >= m.h {
		return
	}
	r, g, b, _ := c.RGBA()
	i := (y*m.w + x) * 4
	m.pix[i] = uint8(r >> 8)
	m.pix[i+1] = uint8(g >> 8)
	m.pix[i+2] = uint8(b >> 8)
	m.pix[i+3] = 255
}

// SetBrightness is a no-op in stub mode — matching display/driver.py, which
// only applies brightness when real rgbmatrix hardware is present.
func (m *Matrix) SetBrightness(_ int) {}

// rawRGB packs the accumulated RGBA buffer into RGB bytes for the
// FrameBuffer/web preview. Like Set and Render, only ever called from the
// display goroutine, so — consistent with the rest of this type — it needs
// no lock of its own; m.mu here guards only m.last, read from the HTTP
// preview-stream goroutine.
func (m *Matrix) rawRGB() []byte {
	out := make([]byte, m.w*m.h*3)
	for i, j := 0, 0; i < len(m.pix); i, j = i+4, j+3 {
		out[j] = m.pix[i]
		out[j+1] = m.pix[i+1]
		out[j+2] = m.pix[i+2]
	}
	return out
}

// Render encodes the current buffer as JPEG (4× scaled) for the preview stream.
func (m *Matrix) Render() error {
	src := &image.RGBA{
		Pix:    append([]uint8(nil), m.pix...),
		Stride: m.w * 4,
		Rect:   image.Rect(0, 0, m.w, m.h),
	}
	scaled := scale4x(src)

	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: 88})

	m.mu.Lock()
	m.last = buf.Bytes()
	m.mu.Unlock()

	// Throttle to a plausible display frame rate so the preview isn't a blur.
	time.Sleep(22 * time.Millisecond)
	return nil
}

func (m *Matrix) Close() {}

// ── Preview server ────────────────────────────────────────────────────────────

func (m *Matrix) servePreview() {
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, previewHTML, Width*4, Height*4)
	})

	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=--pitwall")
		w.Header().Set("Cache-Control", "no-cache")
		for {
			select {
			case <-r.Context().Done():
				return
			default:
			}

			m.mu.RLock()
			frame := m.last
			m.mu.RUnlock()

			if len(frame) > 0 {
				fmt.Fprint(w, "--pitwall\r\nContent-Type: image/jpeg\r\n\r\n")
				_, _ = w.Write(frame)
				fmt.Fprint(w, "\r\n")
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			}
			time.Sleep(33 * time.Millisecond) // ~30 fps stream
		}
	})

	_ = http.ListenAndServe(StubPreviewAddr, mux)
}

// scale4x nearest-neighbour upscales src by 4× for preview legibility.
func scale4x(src *image.RGBA) *image.RGBA {
	const s = 4
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w*s, h*s))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.RGBAAt(x, y)
			for dy := 0; dy < s; dy++ {
				for dx := 0; dx < s; dx++ {
					dst.SetRGBA(x*s+dx, y*s+dy, c)
				}
			}
		}
	}
	return dst
}

const previewHTML = `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<title>pitwall stub preview</title>
<style>
* { box-sizing: border-box; margin: 0; padding: 0; }
body {
  background: #0d0d0d;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  font-family: monospace;
  color: #555;
  gap: 16px;
}
img {
  image-rendering: pixelated;
  image-rendering: crisp-edges;
  border: 1px solid #1e1e1e;
  display: block;
}
.hint { font-size: 11px; line-height: 1.8; text-align: center; }
</style>
</head>
<body>
<img src="/stream" width="%d" height="%d" alt="pitwall live preview">
<div class="hint">stub mode &mdash; 128&times;192 @ 4&times; scale</div>
</body>
</html>`
