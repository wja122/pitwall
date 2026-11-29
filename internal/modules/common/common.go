package common

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"net/http"
	"pitwall/internal/display"
	"pitwall/internal/version"
	"strings"
	"sync"
	"time"
)

// Worker owns one cancellable polling loop. Stop joins before another Start.
type Worker struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func (w *Worker) Start(parent context.Context, interval time.Duration, fetch func(context.Context)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	w.cancel = cancel
	w.done = done
	go func() {
		defer close(done)
		for {
			if ctx.Err() != nil {
				return
			}
			fetch(ctx)
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}
func (w *Worker) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		w.cancel()
		<-w.done
		w.cancel = nil
	}
}
func Decode(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return fmt.Errorf("settings must be a JSON object")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("invalid settings types")
	}
	return nil
}
func ValidateFPS(fps int) error {
	if fps < 1 || fps > 120 {
		return fmt.Errorf("fps must be 1..120")
	}
	return nil
}
func JSON(ctx context.Context, client *http.Client, method, url string, body io.Reader, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return fmt.Errorf("invalid endpoint")
	}
	req.Header.Set("User-Agent", "pitwall/"+version.Version+" (github.com/pitwall)")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e, ok := err.(interface{ Timeout() bool }); ok && e.Timeout() {
			return fmt.Errorf("TIMEOUT")
		}
		return fmt.Errorf("CONNECTION FAILED")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst); err != nil {
		return fmt.Errorf("INVALID RESPONSE")
	}
	return nil
}
func RGB(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

var White = RGB(255, 255, 255)
var Dim = RGB(100, 100, 100)

func Small(img draw.Image, cx, y int, text string, c color.RGBA) {
	display.DrawSmallText(img, cx-display.SmallTextWidth(text)/2, y, text, c)
}
func Text(img draw.Image, cx, y, scale int, text string, c color.RGBA) {
	display.DrawText(img, cx-display.TextWidth(text, scale)/2, y, scale, text, c)
}
func Line(img draw.Image, y int, c color.RGBA) {
	display.FillRect(img, image.Rect(img.Bounds().Min.X, y, img.Bounds().Max.X, y+1), c)
}
func Trim(s string, n int) string {
	r := []rune(strings.ToUpper(s))
	if len(r) > n {
		return string(r[:n])
	}
	return string(r)
}
func Nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// View presents a clipped region in local coordinates for widget rendering.
type View struct {
	draw.Image
	Region image.Rectangle
}

func (v View) Bounds() image.Rectangle { return image.Rect(0, 0, v.Region.Dx(), v.Region.Dy()) }
func (v View) Set(x, y int, c color.Color) {
	if image.Pt(x, y).In(v.Bounds()) {
		v.Image.Set(x+v.Region.Min.X, y+v.Region.Min.Y, c)
	}
}
func (v View) At(x, y int) color.Color {
	if !image.Pt(x, y).In(v.Bounds()) {
		return color.Black
	}
	return v.Image.At(x+v.Region.Min.X, y+v.Region.Min.Y)
}
