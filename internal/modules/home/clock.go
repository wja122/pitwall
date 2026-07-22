// Clock strip renderer for the Home module — always occupies the top 80px.
// Ported from modules/home/clock.py.
package home

import (
	"image/color"
	"image/draw"
	"strings"
	"time"

	"pitwall/internal/display"
)

// ClockH is the pixel height reserved for the clock strip.
const ClockH = 80

var (
	dateBg      = color.RGBA{14, 14, 14, 255}
	clockSep    = color.RGBA{26, 26, 26, 255}
	clockWhite  = color.RGBA{255, 255, 255, 255}
	clockDim    = color.RGBA{90, 90, 90, 255}
	clockDimmer = color.RGBA{60, 60, 60, 255}
	clockFaint  = color.RGBA{38, 38, 38, 255}
)

// renderClock draws the 80px clock strip at y=0.
//
// mode "tz_utc"  — local time (scale 2) + UTC time below
// mode "tz_only" — local time only (scale 3), larger
func renderClock(img draw.Image, mode string) {
	nowLocal := time.Now()
	nowUTC := nowLocal.UTC()

	display.FillRectColor(img, 0, 0, display.Width, 10, dateBg)
	dateStr := strings.ToUpper(nowLocal.Format("Mon 2 Jan"))
	display.DrawF35Centered(img, display.Width/2, 3, 1, dateStr, clockDim)
	display.DrawHLine(img, 0, 10, display.Width, clockSep)

	if mode == "tz_only" {
		renderTZOnly(img, nowLocal)
	} else {
		renderTZUTC(img, nowLocal, nowUTC)
	}

	display.DrawHLine(img, 0, ClockH-1, display.Width, clockSep)
}

// renderTZOnly fills most of the 80px strip with local time — nothing else.
func renderTZOnly(img draw.Image, now time.Time) {
	timeStr := now.Format("3:04")
	ampmTz := now.Format("PM · MST")

	display.DrawF57Centered(img, display.Width/2, 14, 3, timeStr, clockWhite)

	display.DrawHLine(img, 0, 38, display.Width, clockSep)
	display.DrawF35Centered(img, display.Width/2, 42, 1, ampmTz, clockDim)
	display.DrawHLine(img, 0, 50, display.Width, clockFaint)
}

// renderTZUTC draws local time (scale 2) + UTC time — two clocks in 80px.
func renderTZUTC(img draw.Image, nowLocal, nowUTC time.Time) {
	timeLocal := nowLocal.Format("3:04")
	ampmTz := nowLocal.Format("PM · MST")
	timeUTC := nowUTC.Format("15:04")

	display.DrawF57Centered(img, display.Width/2, 13, 2, timeLocal, clockWhite)

	display.DrawF35Centered(img, display.Width/2, 29, 1, ampmTz, clockDim)
	display.DrawHLine(img, 0, 36, display.Width, clockSep)

	display.DrawF35Centered(img, display.Width/2, 39, 1, "UTC", clockDimmer)
	display.DrawF57Centered(img, display.Width/2, 47, 1, timeUTC, color.RGBA{110, 110, 110, 255})
	display.DrawHLine(img, 0, 57, display.Width, clockFaint)
}
