// Package splash renders the F1-starting-lights boot animation as a
// modules.Module, so it runs inside the main pitwall binary's own render
// loop instead of a separate startup/ binary. main.go activates it first
// thing, does the rest of its startup work while it plays, then swaps in
// the real active module — one process, one systemd unit, no HTTP handoff.
//
// Ported from startup/anim.go + startup/server.go's getLocalIP/getHostname,
// with the standalone binary's watchdog/reboot recovery path dropped: that
// existed to survive the *pitwall process itself* failing to start while a
// separate splash process kept the display alive. In a single binary,
// there's no other process left to keep it alive, so it no longer applies.
package splash

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"net"
	"os"
	"sync"
	"time"

	"pitwall/internal/display"
	"pitwall/internal/modules"
)

// Layout constants (all in post-Rotate:90 pixel coordinates: 128w × 192h).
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

var (
	colWhite      = color.RGBA{235, 235, 235, 255}
	colDimWhite   = color.RGBA{90, 90, 90, 255}
	colRed        = color.RGBA{220, 10, 10, 255}
	colPanel      = color.RGBA{10, 6, 6, 255}
	colDivider    = color.RGBA{45, 45, 45, 255}
	colDebugLabel = color.RGBA{65, 65, 65, 255}
	colDebugValue = color.RGBA{175, 175, 175, 255}
	colSweep      = color.RGBA{0, 230, 0, 255}
)

// Animation timing — each phase's start is the previous phase's end.
const (
	numLights = 5
	lightStep = 700 * time.Millisecond // time between lighting each bulb
	holdAfter = 650 * time.Millisecond // hold all 5 lit before lights-out
	flashTime = 35 * time.Millisecond  // lights-out white flash
	blackGap  = 90 * time.Millisecond  // black pause before the reveal sweep
	sweepTick = 22 * time.Millisecond
	sweepStep = 4 // px per sweep tick
)

var (
	lightsDone = numLights * lightStep
	flashStart = lightsDone + holdAfter
	blackStart = flashStart + flashTime
	sweepStart = blackStart + blackGap
	sweepEndX  = display.Width + 8
	sweepDur   = time.Duration(sweepEndX/sweepStep+1) * sweepTick

	// Duration is the fixed length of the full lights → reveal intro. Once
	// this much time has passed since Start(), the animation has settled
	// into its static IP/hostname screen — safe to hand off to the real
	// module without cutting the animation short.
	Duration = sweepStart + sweepDur
)

// SettleHold is how much longer to hold the settled screen (post-reveal,
// pre-handoff) before main.go swaps in the real module — so the intro
// visibly finishes and settles for a beat rather than cutting straight from
// the reveal sweep to the real display the instant it's ready.
const SettleHold = 1 * time.Second

// Module renders the boot splash. It carries no user-configurable state and
// is never registered with the module registry (it's not user-selectable) —
// main.go constructs and drives it directly via display.Driver.SetModule.
type Module struct {
	mu    sync.Mutex
	start time.Time
}

// New returns a ready-to-use splash Module.
func New() *Module { return &Module{} }

func (s *Module) Name() string        { return "splash" }
func (s *Module) Description() string { return "Startup animation" }
func (s *Module) DefaultFPS() int     { return 30 }

func (s *Module) Start() {
	s.mu.Lock()
	s.start = time.Now()
	s.mu.Unlock()
}

func (s *Module) Stop() {}

func (s *Module) GetConfig() map[string]any              { return map[string]any{} }
func (s *Module) SetConfig(map[string]any)               {}
func (s *Module) GetStatus() map[string]any              { return map[string]any{} }
func (s *Module) SetupFields() []modules.FieldDescriptor { return nil }

// Render draws the frame for however much time has elapsed since Start —
// deterministic from elapsed time alone, so it needs no per-frame state
// beyond the start timestamp.
func (s *Module) Render(img draw.Image) {
	s.mu.Lock()
	start := s.start
	s.mu.Unlock()
	if start.IsZero() {
		return
	}
	elapsed := time.Since(start)

	display.ClearCanvas(img)

	switch {
	case elapsed < flashStart:
		drawLightsPanel(img, litCount(elapsed))
	case elapsed < blackStart:
		display.FillRect(img, image.Rect(0, 0, display.Width, display.Height), color.RGBA{255, 255, 255, 255})
	case elapsed < sweepStart:
		// black gap — canvas is already cleared above
	case elapsed < Duration:
		renderSweepFrame(img, sweepXFor(elapsed), start)
	default:
		renderSettled(img, start)
	}
}

// litCount returns how many start lights are lit at elapsed, clamped to
// [0, numLights].
func litCount(elapsed time.Duration) int {
	n := int(elapsed / lightStep)
	if n > numLights {
		n = numLights
	}
	return n
}

// sweepXFor returns the reveal sweep's x position at elapsed, clamped to
// [0, sweepEndX].
func sweepXFor(elapsed time.Duration) int {
	x := int((elapsed-sweepStart)/sweepTick) * sweepStep
	if x > sweepEndX {
		x = sweepEndX
	}
	if x < 0 {
		x = 0
	}
	return x
}

func drawLightsPanel(img draw.Image, lit int) {
	display.FillRect(img, image.Rect(0, panelY1, display.Width, panelY2), colPanel)
	display.FillRect(img, image.Rect(0, panelY1, display.Width, panelY1+1), colDivider)
	display.FillRect(img, image.Rect(0, panelY2-1, display.Width, panelY2), colDivider)

	for i, x := range lightXPositions {
		if i < lit {
			display.DrawGlowCircle(img, x, lightCY, lightR, lightGlow, colRed)
		} else {
			display.DrawBezelCircle(img, x, lightCY, lightR)
		}
	}
}

func renderSweepFrame(img draw.Image, sweepX int, start time.Time) {
	drawLightsPanel(img, 0)
	display.FillRect(img, image.Rect(0, dividerY, display.Width, dividerY+1), colDivider)

	// PITWALL revealed left of sweep.
	display.DrawF57(img, pitwallX, pitwallY, pitwallScale, "PITWALL", colWhite, sweepX)

	// PADDOCKOS lags behind sweep slightly for a cascading feel.
	paddockReveal := sweepX - 18
	paddockX := (display.Width - display.TextWidth35("PADDOCKOS", paddockScale)) / 2
	display.DrawF35(img, paddockX, paddockY, paddockScale, "PADDOCKOS", colDimWhite, paddockReveal)

	if sweepX < display.Width+4 {
		drawGreenSweep(img, sweepX)
	}

	// Debug info fades in during the last 30px of the sweep.
	if sweepX > display.Width-30 {
		alpha := math.Min(1.0, float64(sweepX-(display.Width-30))/30.0)
		drawDebugInfo(img, start, alpha)
	}
}

func renderSettled(img draw.Image, start time.Time) {
	drawLightsPanel(img, 0)
	display.FillRect(img, image.Rect(0, dividerY, display.Width, dividerY+1), colDivider)

	paddockX := (display.Width - display.TextWidth35("PADDOCKOS", paddockScale)) / 2
	display.DrawF57(img, pitwallX, pitwallY, pitwallScale, "PITWALL", colWhite, display.Width+1)
	display.DrawF35(img, paddockX, paddockY, paddockScale, "PADDOCKOS", colDimWhite, display.Width+1)
	drawDebugInfo(img, start, 1.0)
}

// drawDebugInfo renders IP and hostname, fading in over alpha ([0,1]).
func drawDebugInfo(img draw.Image, start time.Time, alpha float64) {
	display.FillRect(img, image.Rect(0, dividerY+1, display.Width, display.Height), color.RGBA{0, 0, 0, 255})

	label := display.ScaleColor(colDebugLabel, alpha)
	value := display.ScaleColor(colDebugValue, alpha)
	lineY := debugY1

	display.DrawF35(img, 2, lineY, 1, "IP", label, display.Width+1)
	display.DrawF57(img, 2, lineY+6, 1, localIP(), value, display.Width+1)
	lineY += 16

	display.DrawF35(img, 2, lineY, 1, "HOST", label, display.Width+1)
	display.DrawF57(img, 2, lineY+6, 1, hostname(), value, display.Width+1)
}

// drawGreenSweep renders the reveal sweep at sweepX with a fading leading edge.
func drawGreenSweep(img draw.Image, sweepX int) {
	display.DrawVLine(img, sweepX, 1, colSweep)
	for i := 1; i <= 4; i++ {
		factor := float64(4-i) / 4.0 * 0.6
		display.DrawVLine(img, sweepX+i, 1, display.ScaleColor(colSweep, factor))
	}
}

// localIP returns the first non-loopback IPv4 address, or "no IP".
func localIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "no IP"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok {
				if ip4 := ipnet.IP.To4(); ip4 != nil {
					return ip4.String()
				}
			}
		}
	}
	return "no IP"
}

// hostname returns the system hostname, or "pitwall" on error.
func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "pitwall"
	}
	return h
}
