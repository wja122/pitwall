package preview

import (
	"image"
	"image/draw"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pitwall/internal/display"
)

type output struct{ *image.RGBA }

func (*output) Render() error     { return nil }
func (*output) Close()            {}
func (*output) SetBrightness(int) {}

func TestControls(t *testing.T) {
	d, _ := display.NewDriver(&output{image.NewRGBA(image.Rect(0, 0, 128, 192))}, 75, 25, func(draw.Image, time.Time) {})
	h := Handler(d)
	for _, tt := range []struct {
		body   string
		status int
	}{
		{`{"brightness":0,"power":false,"fps":10}`, 204},
		{`{"brightness":50,"fps":0}`, 400},
		{`{"power":"yes"}`, 400},
		{`{"unknown":1}`, 400},
		{`{"brightness":50} {}`, 400},
	} {
		r := httptest.NewRequest("POST", "/controls", strings.NewReader(tt.body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tt.status {
			t.Fatalf("%s: %d", tt.body, w.Code)
		}
	}
	if s := d.State(); s.Brightness != 0 || s.Power || s.TargetFPS != 10 {
		t.Fatalf("controls partially applied invalid input: %+v", s)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/status", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"target_fps":10`) {
		t.Fatal(w.Body.String())
	}
}
