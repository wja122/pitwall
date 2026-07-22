package f1timing

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strconv"
	"time"

	"pitwall/internal/display"
)

// ── Layout ───────────────────────────────────────────────────────────────────
const (
	headerH  = 17
	flagH    = 11
	dividerH = 2
	contentY = headerH + flagH + dividerH // 30

	staticN = 7
	cycleN  = 3

	rowH    = (display.Height - contentY - 2) / 10 // 16 (2 = dotted divider)
	staticY = contentY                             // 30
	dottedY = staticY + staticN*rowH               // 142
	cycleY  = dottedY + 2                          // 144

	accentW  = 2
	sectorH  = 2
	contentH = rowH - sectorH     // 14px of text area per row
	textDY   = (contentH - 7) / 2 // centre F57 (7px) in 14px

	tlaX  = 18
	gapRX = display.Width - 2 // right-align target x
)

// ── Scroll timing ────────────────────────────────────────────────────────────
const (
	holdS   = 5.0
	scrollS = 0.5
)

// ── Flag bar ─────────────────────────────────────────────────────────────────

type flagStyle struct {
	bg, fg       color.RGBA
	bgOff, fgOff color.RGBA
	text         string
	flash        bool
}

func rgba(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

var flagStyles = map[string]flagStyle{
	"GREEN":  {bg: rgba(0, 50, 0), fg: rgba(0, 220, 50), text: "GREEN FLAG"},
	"YELLOW": {bg: rgba(60, 50, 0), fg: rgba(220, 180, 0), text: "YELLOW FLAG"},
	"SC":     {bg: rgba(140, 100, 0), fg: rgba(255, 200, 0), text: "SAFETY CAR"},
	"SC_ENDING": {
		bg: rgba(140, 100, 0), fg: rgba(255, 200, 0),
		bgOff: rgba(70, 50, 0), fgOff: rgba(100, 75, 0),
		text: "SC ENDING", flash: true,
	},
	"VSC": {bg: rgba(170, 90, 0), fg: rgba(255, 140, 0), text: "VIRTUAL SC"},
	"VSC_ENDING": {
		bg: rgba(170, 90, 0), fg: rgba(255, 140, 0),
		bgOff: rgba(85, 45, 0), fgOff: rgba(100, 60, 0),
		text: "VSC ENDING", flash: true,
	},
	"RED": {
		bg: rgba(150, 0, 0), fg: rgba(255, 255, 255),
		bgOff: rgba(60, 0, 0), fgOff: rgba(100, 100, 100),
		text: "RED  FLAG", flash: true,
	},
}

// ── Sector colours ───────────────────────────────────────────────────────────
var (
	sPurple = rgba(148, 0, 211)
	sGreen  = rgba(0, 180, 0)
	sYellow = rgba(180, 160, 0)
	sGrey   = rgba(45, 45, 45)
)

var sw = [3]int{display.Width / 3, display.Width / 3, display.Width - 2*(display.Width/3)} // 42, 42, 44
var sx = [3]int{0, sw[0], sw[0] + sw[1]}                                                   // 0, 42, 84

// clipCanvas drops Set calls outside [yMin, yMax) — used so scrolling rows
// can never bleed into the static zone or dotted divider.
type clipCanvas struct {
	inner      draw.Image
	yMin, yMax int
}

func (c *clipCanvas) Bounds() image.Rectangle { return c.inner.Bounds() }
func (c *clipCanvas) ColorModel() color.Model { return c.inner.ColorModel() }
func (c *clipCanvas) At(x, y int) color.Color { return c.inner.At(x, y) }
func (c *clipCanvas) Set(x, y int, col color.Color) {
	if y >= c.yMin && y < c.yMax {
		c.inner.Set(x, y, col)
	}
}

type scrollPhase int

const (
	phaseHold scrollPhase = iota
	phaseScroll
)

type scrollState struct {
	group  int
	offset float64
	phase  scrollPhase
	t0     time.Time
}

// Renderer draws one frame of the timing tower. It's stateful (owns the
// scroll engine) — call Render once per frame from the display goroutine.
type Renderer struct {
	scroll scrollState
}

// NewRenderer creates a renderer with a fresh scroll state.
func NewRenderer() *Renderer {
	return &Renderer{scroll: scrollState{phase: phaseHold, t0: time.Now()}}
}

// Render draws state to img.
func (r *Renderer) Render(img draw.Image, state *TimingState) {
	display.ClearCanvas(img)
	r.tick(len(state.Drivers))
	r.header(img, state)
	r.flagBar(img, state.TrackStatus)
	r.staticZone(img, state.Drivers)
	r.dottedDivider(img)
	r.cycleZone(img, state.Drivers)
}

func (r *Renderer) header(img draw.Image, state *TimingState) {
	display.DrawF35(img, 2, 2, 1, state.Circuit, rgba(160, 160, 160), display.Width+1)
	sessW := display.TextWidth35(state.SessionName, 1)
	display.DrawF35(img, display.Width-sessW-2, 2, 1, state.SessionName, rgba(120, 120, 120), display.Width+1)

	if state.TotalLaps > 0 {
		lapStr := fmt.Sprintf("LAP %d / %d", state.CurrentLap, state.TotalLaps)
		display.DrawF35Centered(img, display.Width/2, 9, 1, lapStr, rgba(140, 140, 140))
	} else if timerStr := state.TimerDisplay(); timerStr != "" {
		display.DrawF35Centered(img, display.Width/2, 9, 1, timerStr, rgba(140, 140, 140))
	}
}

func (r *Renderer) flagBar(img draw.Image, status string) {
	style, ok := flagStyles[status]
	if !ok {
		style = flagStyles["GREEN"]
	}
	on := !style.flash || time.Now().Unix()%2 == 0
	bg, fg := style.bg, style.fg
	if !on {
		bg, fg = style.bgOff, style.fgOff
	}
	display.FillRectColor(img, 0, headerH, display.Width, flagH, bg)
	ty := headerH + (flagH-5)/2
	display.DrawF35Centered(img, display.Width/2, ty, 1, style.text, fg)
}

func (r *Renderer) dottedDivider(img draw.Image) {
	for x := 0; x < display.Width; x += 3 {
		display.SetPixel(img, x, dottedY, rgba(50, 50, 50))
		display.SetPixel(img, x, dottedY+1, rgba(30, 30, 30))
	}
}

func (r *Renderer) staticZone(img draw.Image, drivers []DriverRow) {
	n := len(drivers)
	if n > staticN {
		n = staticN
	}
	for i := 0; i < n; i++ {
		r.row(img, drivers[i], staticY+i*rowH)
	}
}

func (r *Renderer) cycleZone(img draw.Image, drivers []DriverRow) {
	if len(drivers) <= staticN {
		return
	}
	cycle := drivers[staticN:]
	nGroups := max(1, (len(cycle)+cycleN-1)/cycleN)
	g := r.scroll.group % nGroups
	gNext := (g + 1) % nGroups
	off := int(r.scroll.offset)

	cur := sliceGroup(cycle, g, cycleN)
	nxt := sliceGroup(cycle, gNext, cycleN)

	clipped := &clipCanvas{inner: img, yMin: cycleY, yMax: display.Height}

	for i, driver := range cur {
		r.row(clipped, driver, cycleY+i*rowH-off)
	}
	if off > 0 {
		for i, driver := range nxt {
			r.row(clipped, driver, cycleY+(i+cycleN)*rowH-off)
		}
	}
}

func sliceGroup(s []DriverRow, group, n int) []DriverRow {
	start := group * n
	if start >= len(s) {
		return nil
	}
	end := start + n
	if end > len(s) {
		end = len(s)
	}
	return s[start:end]
}

func (r *Renderer) row(img draw.Image, driver DriverRow, rowY int) {
	ty := rowY + textDY

	display.FillRectColor(img, 0, rowY, accentW, contentH, driver.TeamColor)

	posStr := strconv.Itoa(driver.Position)
	posX := tlaX - 2 - display.TextWidth57(posStr, 1)
	display.DrawF57(img, posX, ty, 1, posStr, rgba(100, 100, 100), display.Width+1)

	display.DrawF57(img, tlaX, ty, 1, driver.TLA, driver.TeamColor, display.Width+1)

	if t := driver.DisplayTime; t != "" {
		tw := display.TextWidth57(t, 1)
		tx := gapRX - tw
		switch {
		case driver.Penalty:
			display.FillRectColor(img, tx-1, rowY, tw+2, contentH, rgba(180, 20, 20))
			display.DrawF57(img, tx, ty, 1, t, rgba(0, 0, 0), display.Width+1)
		case driver.Investigating:
			display.FillRectColor(img, tx-1, rowY, tw+2, contentH, rgba(180, 150, 0))
			display.DrawF57(img, tx, ty, 1, t, rgba(0, 0, 0), display.Width+1)
		case driver.FastestLap:
			display.FillRectColor(img, tx-1, rowY, tw+2, contentH, rgba(148, 0, 211))
			display.DrawF57(img, tx, ty, 1, t, rgba(0, 0, 0), display.Width+1)
		default:
			display.DrawF57(img, tx, ty, 1, t, rgba(150, 150, 150), display.Width+1)
		}
	}

	sy := rowY + contentH
	for idx, sec := range driver.Sectors {
		var sc color.RGBA
		switch {
		case sec.Purple:
			sc = sPurple
		case sec.Green:
			sc = sGreen
		case sec.Value != "":
			sc = sYellow
		default:
			sc = sGrey
		}
		display.FillRectColor(img, sx[idx], sy, sw[idx], sectorH, sc)
	}
}

func (r *Renderer) tick(nDrivers int) {
	s := &r.scroll
	nCycle := max(0, nDrivers-staticN)
	nGroups := max(1, (nCycle+cycleN-1)/cycleN)
	elapsed := time.Since(s.t0).Seconds()

	if s.phase == phaseHold {
		if elapsed >= holdS {
			s.phase = phaseScroll
			s.t0 = time.Now()
		}
		return
	}

	progress := elapsed / scrollS
	if progress > 1.0 {
		progress = 1.0
	}
	s.offset = progress * float64(rowH)
	if progress >= 1.0 {
		s.group = (s.group + 1) % nGroups
		s.offset = 0
		s.phase = phaseHold
		s.t0 = time.Now()
	}
}
