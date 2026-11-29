package home

import (
	"context"
	"image"
	"image/draw"
	"pitwall/internal/modules/common"
	"pitwall/internal/widgets"
	"testing"
	"time"
)

type paintWidget struct{}

func (*paintWidget) Start(context.Context)        {}
func (*paintWidget) Stop()                        {}
func (*paintWidget) FPS() int                     { return 1 }
func (*paintWidget) Config() map[string]any       { return nil }
func (*paintWidget) Status() map[string]any       { return nil }
func (*paintWidget) Render(draw.Image, time.Time) {}
func (*paintWidget) RenderWidget(img draw.Image, _ time.Time) {
	for y := -2; y < img.Bounds().Dy()+2; y++ {
		for x := -2; x < 130; x++ {
			img.Set(x, y, common.RGB(255, 0, 0))
		}
	}
}
func TestHomeWidgetBoundsAndLayouts(t *testing.T) {
	for _, layout := range []string{"two_tall", "three_tall"} {
		m, err := New([]byte(`{"layout":"` + layout + `","slot_0":"","slot_1":""}`))
		if err != nil {
			t.Fatal(err)
		}
		h := m.(*Home)
		h.slots = []widgets.Widget{&paintWidget{}}
		if layout == "three_tall" {
			h.slots = append(h.slots, &paintWidget{})
		}
		img := image.NewRGBA(image.Rect(0, 0, 128, 192))
		h.Render(img, time.Now())
		if img.RGBAAt(0, 55).R == 255 || img.RGBAAt(0, 56).R != 255 || img.RGBAAt(0, 191).R != 255 {
			t.Fatal("widget bounds incorrect")
		}
		if layout == "three_tall" && img.RGBAAt(0, 123).R == 255 {
			t.Fatal("widget overwrote separator")
		}
	}
}
func TestHomeRejectsInvalidConfig(t *testing.T) {
	for _, raw := range []string{`{"layout":"bad"}`, `{"clock_mode":"bad"}`, `{"slot_0":"not_a_widget"}`, `{"timezone":"bad"}`, `{"fps":0}`} {
		if _, err := New([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
