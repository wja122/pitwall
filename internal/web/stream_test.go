package web

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"pitwall/internal/display"
)

func TestLEDPreviewAndSharedFrameCache(t *testing.T) {
	var buffer display.FrameBuffer
	frame := image.NewRGBA(image.Rect(0, 0, 8, 8))
	frame.SetRGBA(4, 4, color.RGBA{200, 0, 0, 255})
	buffer.Update(frame)
	s := newStream(&buffer)
	first := s.frame()
	second := s.frame()
	if &first[0] != &second[0] {
		t.Fatal("unchanged frames re-encoded for each viewer")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(first))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 40 || decoded.Bounds().Dy() != 40 {
		t.Fatal("wrong preview scale")
	}
	img := ledFrame(frame)
	if img.RGBAAt(22, 22).R < 200 {
		t.Fatal("emitter center missing")
	}
	gap := img.RGBAAt(20, 20).R
	if gap == 0 || gap >= 200 {
		t.Fatal("expected dim glow in the gap around the emitter")
	}
	frame.SetRGBA(4, 4, color.RGBA{0, 200, 0, 255})
	buffer.Update(frame)
	if bytes.Equal(s.frame(), first) {
		t.Fatal("preview cache did not refresh")
	}
}
