package setup

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"pitwall/internal/display"
)

// SetupRenderer is intentionally separate from the normal module catalog: it
// renders before configuration exists, and has no module settings to persist.
type SetupRenderer struct {
	mu                      sync.RWMutex
	phase, detail, activity string
	qr                      image.Image
}

func NewSetupRenderer(wifiPayload string) (*SetupRenderer, error) {
	code, err := qrcode.New(wifiPayload, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	qr := code.Image(-3)
	if qr.Bounds().Dx() > 120 {
		qr = code.Image(-2)
	}
	return &SetupRenderer{phase: "hotspot", qr: qr}, nil
}
func (r *SetupRenderer) Set(phase, detail string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.phase, r.detail = phase, detail
}

// SetActivity marks the transport that has made contact with the device. It
// deliberately does not change setup phase: a BLE connection isn't yet Wi-Fi
// credentials, but it is worth acknowledging visually.
func (r *SetupRenderer) SetActivity(source string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activity = source
}
func (r *SetupRenderer) Render(dst draw.Image, now time.Time) {
	r.mu.RLock()
	phase, detail, activity, qr := r.phase, r.detail, r.activity, r.qr
	r.mu.RUnlock()
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	fill(dst, 0, 0, display.Width, 4, color.RGBA{225, 6, 0, 255})
	display.DrawText(dst, 22, 10, 2, "PITWALL", color.RGBA{255, 255, 255, 255})
	if phase == "hotspot" || phase == "connecting" {
		label, bottom := "SETUP MODE", "SCAN + OPEN 10.3.3.3"
		if activity == "ble" {
			label, bottom = "BLE DEVICE FOUND", "BLE SETUP ACTIVE"
		}
		if activity == "portal" {
			label, bottom = "PHONE CONNECTED", "PHONE SETUP ACTIVE"
		}
		if phase == "connecting" {
			label, bottom = "JOINING WIFI", "CONNECTING..."
		}
		centerSmall(dst, 31, label, activityColor(activity))
		// Keep the package-provided quiet zone intact; clipping it makes a QR
		// code substantially less reliable on an LED matrix.
		qrX, qrY := (display.Width-qr.Bounds().Dx())/2, 47
		drawQRTrack(dst, qrX-3, qrY-3, qr.Bounds().Dx()+6, qr.Bounds().Dy()+6, activity, now)
		drawQR(dst, qr, qrX, qrY)
		centerSmall(dst, 171, bottom, color.RGBA{130, 180, 188, 255})
		return
	}
	label, c := "CONNECTING", color.RGBA{255, 174, 0, 255}
	if phase == "complete" {
		label, c = "SETUP COMPLETE", color.RGBA{75, 220, 135, 255}
	}
	if phase == "failed" {
		label, c = "TRY AGAIN", color.RGBA{255, 105, 75, 255}
	}
	display.DrawSmallText(dst, 28, 78, label, c)
	display.DrawSmallText(dst, 8, 102, detail, color.RGBA{180, 180, 180, 255})
}
func fill(dst draw.Image, x, y, w, h int, c color.Color) {
	draw.Draw(dst, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
}
func drawQR(dst draw.Image, src image.Image, x, y int) {
	draw.Draw(dst, image.Rect(x, y, x+src.Bounds().Dx(), y+src.Bounds().Dy()), src, src.Bounds().Min, draw.Src)
}
func centerSmall(dst draw.Image, y int, label string, c color.RGBA) {
	display.DrawSmallText(dst, (display.Width-display.SmallTextWidth(label))/2, y, label, c)
}
func activityColor(source string) color.RGBA {
	if source == "ble" {
		return color.RGBA{55, 205, 255, 255}
	}
	if source == "portal" {
		return color.RGBA{255, 174, 0, 255}
	}
	return color.RGBA{255, 174, 0, 255}
}
func drawQRTrack(dst draw.Image, x, y, w, h int, source string, now time.Time) {
	track := color.RGBA{39, 42, 48, 255}
	// Four small corners hint at the car's route without boxing-in the QR.
	for _, corner := range [][2]int{{x, y}, {x + w - 8, y}, {x, y + h - 8}, {x + w - 8, y + h - 8}} {
		fill(dst, corner[0], corner[1], 8, 1, track)
		fill(dst, corner[0], corner[1], 1, 8, track)
	}
	if source == "" {
		return
	}
	perimeter := 2*(w+h) - 4
	// A ten-second lap moves less than one LED pixel per 60 Hz frame.
	step := int(math.Round(float64(now.UnixMilli()%10000)/10000*float64(perimeter))) % perimeter
	px, py := x, y
	switch {
	case step < w:
		px += step
	case step < w+h-1:
		px += w - 1
		py += step - w
	case step < 2*w+h-2:
		px += 2*w + h - 3 - step
		py += h - 1
	default:
		py += 2*(w+h) - 4 - step
	}
	car := activityColor(source)
	fill(dst, px-2, py, 2, 1, color.RGBA{car.R / 3, car.G / 3, car.B / 3, 255})
	fill(dst, px-1, py-1, 3, 3, car)
	fill(dst, px, py, 1, 1, color.RGBA{255, 255, 255, 255})
}
