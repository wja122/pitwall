package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"time"
)

// Layout constants (all in post-Rotate:90 pixel coordinates: 128w × 192h)
const (
	panelY1   = 17 // lights panel top
	panelY2   = 73 // lights panel bottom
	lightCY   = 45 // light centre y
	lightR    = 12 // light radius
	lightGlow = 7  // bloom halo size beyond radius

	pitwallScale = 3  // F57 scale for "PITWALL"
	pitwallX     = 2  // left edge of PITWALL text
	pitwallY     = 87 // top edge of PITWALL text

	paddockScale = 2   // F35 scale for "PADDOCKOS"
	paddockY     = 115 // top edge of PADDOCKOS text

	dividerY = 136 // horizontal rule above debug section
	debugY1  = 142 // first debug line
)

// lightXPositions are the x-centres of the 5 start lights.
var lightXPositions = [5]int{14, 39, 64, 89, 114}

// palette
var (
	colWhite      = color.RGBA{235, 235, 235, 255}
	colDimWhite   = color.RGBA{90, 90, 90, 255}
	colRed        = color.RGBA{220, 10, 10, 255}
	colPanel      = color.RGBA{10, 6, 6, 255}
	colDivider    = color.RGBA{45, 45, 45, 255}
	colDebugLabel = color.RGBA{65, 65, 65, 255}
	colDebugValue = color.RGBA{175, 175, 175, 255}
	colAlertRed   = color.RGBA{210, 40, 40, 255}
)

// RunAnimation runs the full start-lights → reveal → watchdog sequence.
// It blocks until done is closed, then returns so the caller can clear and exit.
func RunAnimation(m *Matrix, done <-chan struct{}, startTime time.Time) {
	// ── Phase 1: unlit panel ─────────────────────────────────────────────
	drawLightsPanel(m, [5]bool{})
	_ = m.Render()

	// ── Phase 2: light up each bulb ──────────────────────────────────────
	var lit [5]bool
	for i := 0; i < 5; i++ {
		if !sleep(done, 700*time.Millisecond) {
			return
		}
		lit[i] = true
		clearCanvas(m)
		drawLightsPanel(m, lit)
		_ = m.Render()
	}

	// Hold all 5 lit
	if !sleep(done, 650*time.Millisecond) {
		return
	}

	// ── Phase 3: LIGHTS OUT — white flash then black ──────────────────────
	fillRect(m, image.Rect(0, 0, displayW, displayH), color.RGBA{255, 255, 255, 255})
	_ = m.Render()
	time.Sleep(35 * time.Millisecond)

	clearCanvas(m)
	_ = m.Render()
	if !sleep(done, 90*time.Millisecond) {
		return
	}

	// ── Phase 4: green sweep reveals PITWALL ─────────────────────────────
	sweepTicker := time.NewTicker(22 * time.Millisecond)
	defer sweepTicker.Stop()

	for sweepX := 0; sweepX <= displayW+8; sweepX += 4 {
		select {
		case <-done:
			return
		case <-sweepTicker.C:
		}
		renderSweepFrame(m, sweepX, startTime)
	}

	// ── Phase 5: settled display + watchdog ──────────────────────────────
	renderSettled(m, false, startTime)

	watchdog := time.NewTimer(60 * time.Second)
	defer watchdog.Stop()
	refresh := time.NewTicker(1 * time.Second)
	defer refresh.Stop()

	debugMode := false
	for {
		select {
		case <-done:
			return
		case <-watchdog.C:
			debugMode = true
			renderSettled(m, debugMode, startTime)
		case <-refresh.C:
			renderSettled(m, debugMode, startTime)
		}
	}
}

// ── Per-frame renderers ───────────────────────────────────────────────────────

func drawLightsPanel(img draw.Image, lit [5]bool) {
	fillRect(img, image.Rect(0, panelY1, displayW, panelY2), colPanel)
	fillRect(img, image.Rect(0, panelY1, displayW, panelY1+1), colDivider)
	fillRect(img, image.Rect(0, panelY2-1, displayW, panelY2), colDivider)

	for i, x := range lightXPositions {
		if lit[i] {
			drawGlowCircle(img, x, lightCY, lightR, lightGlow, colRed)
		} else {
			drawBezelCircle(img, x, lightCY, lightR)
		}
	}
}

func renderSweepFrame(m *Matrix, sweepX int, startTime time.Time) {
	clearCanvas(m)
	drawLightsPanel(m, [5]bool{})
	fillRect(m, image.Rect(0, dividerY, displayW, dividerY+1), colDivider)

	// PITWALL revealed left of sweep
	drawF57(m, pitwallX, pitwallY, pitwallScale, "PITWALL", colWhite, sweepX)

	// PADDOCKOS lags behind sweep slightly for a cascading feel
	paddockReveal := sweepX - 18
	paddockX := (displayW - textWidth35("PADDOCKOS", paddockScale)) / 2
	drawF35(m, paddockX, paddockY, paddockScale, "PADDOCKOS", colDimWhite, paddockReveal)

	// Green sweep bar
	if sweepX < displayW+4 {
		drawGreenSweep(m, sweepX)
	}

	// Debug info fades in during the last 30px of the sweep
	if sweepX > displayW-30 {
		alpha := math.Min(1.0, float64(sweepX-(displayW-30))/30.0)
		drawDebugInfo(m, startTime, false, alpha)
	}

	_ = m.Render()
}

func renderSettled(m *Matrix, debugMode bool, startTime time.Time) {
	clearCanvas(m)
	drawLightsPanel(m, [5]bool{})
	fillRect(m, image.Rect(0, dividerY, displayW, dividerY+1), colDivider)

	paddockX := (displayW - textWidth35("PADDOCKOS", paddockScale)) / 2
	drawF57(m, pitwallX, pitwallY, pitwallScale, "PITWALL", colWhite, displayW+1)
	drawF35(m, paddockX, paddockY, paddockScale, "PADDOCKOS", colDimWhite, displayW+1)
	drawDebugInfo(m, startTime, debugMode, 1.0)

	_ = m.Render()
}

// drawDebugInfo renders IP, hostname, and — in debug mode — uptime and recovery hint.
// alpha fades everything in [0,1].
func drawDebugInfo(img draw.Image, startTime time.Time, debugMode bool, alpha float64) {
	fillRect(img, image.Rect(0, dividerY+1, displayW, displayH), color.RGBA{0, 0, 0, 255})

	ip := getLocalIP()
	hostname := getHostname()
	uptime := time.Since(startTime).Truncate(time.Second)

	label := scaleColor(colDebugLabel, alpha)
	value := scaleColor(colDebugValue, alpha)
	lineY := debugY1

	if debugMode {
		alert := scaleColor(colAlertRed, alpha)
		msg := "NOT STARTED"
		alertX := (displayW - textWidth57(msg, 1)) / 2
		drawF57(img, alertX, lineY, 1, msg, alert, displayW+1)
		lineY += 12
	}

	drawF35(img, 2, lineY, 1, "IP", label, displayW+1)
	drawF57(img, 2, lineY+6, 1, ip, value, displayW+1)
	lineY += 16

	drawF35(img, 2, lineY, 1, "HOST", label, displayW+1)
	drawF57(img, 2, lineY+6, 1, hostname, value, displayW+1)
	lineY += 16

	if debugMode {
		drawF35(img, 2, lineY, 1, "UP", label, displayW+1)
		drawF57(img, 2, lineY+6, 1, fmt.Sprintf("%v", uptime), value, displayW+1)
		lineY += 16

		hint := fmt.Sprintf("curl %s:7474/reboot", ip)
		drawF35(img, 2, lineY, 1, hint, scaleColor(colDebugLabel, alpha), displayW+1)
	}
}

// sleep waits for d, returning false if done fires first.
func sleep(done <-chan struct{}, d time.Duration) bool {
	select {
	case <-done:
		return false
	case <-time.After(d):
		return true
	}
}
