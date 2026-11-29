package f1timing

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"pitwall/internal/display"
	"pitwall/internal/modules/common"
	"strconv"
	"strings"
	"time"
)

const (
	staticRows          = 6
	cycleRows           = 4
	rowHeight           = 16
	rowInfoHeight       = 11 // leaves y+11..12 for mini sectors and y+13 as a spacer
	cycleRowScroll      = 3 * time.Second
	cycleEndHold        = 5 * time.Second
	flagPopupFor        = 3500 * time.Millisecond
	restartFor          = 3 * time.Second
	sessionStartFor     = 5 * time.Second
	qualifyingPodiumFor = 8 * time.Second
	gridStartHoldFor    = 4 * time.Second
	gridPauseFor        = 5 * time.Second
	gridScrollSpeed     = 8 // pixels per second
	gridPairStep        = 20
	gridSlotHeight      = 10
	gridStagger         = 10
	gridSlotWidth       = 48
	preRaceGridFor      = 30 * time.Second
	preRaceMapFor       = 10 * time.Second
)

type flagStyle struct {
	bg, fg color.RGBA
	label  string
}

var flags = map[string]flagStyle{
	"GREEN":      {common.RGB(0, 50, 0), common.RGB(0, 220, 50), "GREEN FLAG"},
	"YELLOW":     {common.RGB(60, 50, 0), common.RGB(220, 180, 0), "YELLOW FLAG"},
	"SC":         {common.RGB(0, 42, 105), common.RGB(210, 235, 255), "SAFETY CAR"},
	"SC_ENDING":  {common.RGB(0, 42, 105), common.RGB(210, 235, 255), "SC ENDING"},
	"VSC":        {common.RGB(142, 65, 0), common.RGB(255, 220, 120), "VIRTUAL SC"},
	"VSC_ENDING": {common.RGB(142, 65, 0), common.RGB(255, 220, 120), "VSC ENDING"},
	"RED":        {common.RGB(120, 0, 0), common.White, "RED FLAG"},
	"CHECKERED":  {common.RGB(0, 0, 0), common.White, "CHECKERED"},
}

func (t *Timing) Render(img draw.Image, now time.Time) {
	t.renderMu.Lock()
	defer t.renderMu.Unlock()
	s, err, _ := t.snapshot()
	if s == nil {
		msg := "WAITING FOR F1MV..."
		if err != "" {
			msg = err
		}
		common.Small(img, 64, 92, common.Trim(msg, 32), common.Dim)
		return
	}
	drawTimingHeader(img, s, now)
	label := sessionLabel(s, now)
	if err != "" {
		label = "F1MV DISCONNECTED"
	}
	common.Small(img, 64, 9, label, common.Dim)
	starting, finished := t.sessionPresentation(s, now)
	if startIsRedResume(s) {
		t.sessionStartUntil = time.Time{}
		starting = false
	}
	wasRedScreen := t.redScreenActive
	t.redScreenActive = s.RedFlagActive
	recentRestart := recentSessionRestart(s, now)
	if !s.RedFlagActive && !s.RestartAt.IsZero() && (wasRedScreen || (recentRestart && !s.RestartAt.Equal(t.renderedRestartAt))) {
		t.restartUntil = now.Add(restartFor)
		t.renderedRestartAt = s.RestartAt
		t.sessionStartUntil = time.Time{}
		starting = false
	}
	if stage := qualifyingBreakStage(s, now); stage != 0 && !s.RedFlagActive && !now.Before(t.restartUntil) {
		if t.qualifyingBreakShown != stage || t.qualifyingBreakAt.IsZero() || now.Before(t.qualifyingBreakAt) {
			t.qualifyingBreakShown, t.qualifyingBreakAt = stage, now
		}
		drawQualifyingBreakAt(img, s, stage, now, now.Sub(t.qualifyingBreakAt))
		return
	}
	t.qualifyingBreakShown, t.qualifyingBreakAt = 0, time.Time{}
	if sessionAwaitingStart(s) {
		if (s.Type == "Race" || s.Type == "Sprint") && !trackTimeForDisplay(s, now).Before(s.StartAt) {
			if t.beforeScreenAt.IsZero() {
				t.beforeScreenAt = now
			}
			drawFormationGridScreen(img, s, now, now.Sub(t.beforeScreenAt))
			return
		}
		t.beforeScreenAt = time.Time{}
		trackMap := trackMapForCircuit(s.Circuit)
		if s.Type == "Race" || s.Type == "Sprint" {
			if rowsHaveGrid(s.GridRows) {
				if t.preRaceGridAt.IsZero() || now.Before(t.preRaceGridAt) {
					t.preRaceGridAt = now
				}
				gridFor := max(preRaceGridFor, gridCycleDuration(gridMaxScrollForViewport(s.GridRows, 136)))
				phase := now.Sub(t.preRaceGridAt) % (gridFor + preRaceMapFor)
				if phase < gridFor || trackMap == nil {
					drawPreRaceStartingGrid(img, s, now, phase)
					return
				}
			} else {
				t.preRaceGridAt = time.Time{}
			}
		}
		if trackMap != nil && (s.Type == "Practice" || s.Type == "Qualifying" || s.Type == "Race" || s.Type == "Sprint") {
			drawSessionBeforeMap(img, s, now, trackMap)
			return
		}
		drawSessionBefore(img, s, now)
		return
	}
	if finished {
		if s.QualStage == 3 && len(s.Rows) > 3 {
			if t.qualifyingFinishAt.IsZero() {
				t.qualifyingFinishAt = now
			}
			if !now.Before(t.qualifyingFinishAt.Add(qualifyingPodiumFor)) {
				drawProvisionalGrid(img, s, now, now.Sub(t.qualifyingFinishAt.Add(qualifyingPodiumFor)))
				return
			}
		}
		drawSessionFinished(img, s, now)
		return
	}
	if starting && !wasRedScreen && !s.RedFlagActive && !recentRestart && !now.Before(t.restartUntil) {
		drawSessionStarted(img, s, now)
		return
	}
	showFormationLap := t.shouldShowFormationLapPopup(s.ExtraFormationLap, now)
	showAlert := t.shouldShowFlagPopup(s.Track, now)
	// The end-of-session checkered celebration is intentionally immersive.
	// Incident flags use a floating card below so the timing tower stays usable.
	if showAlert && s.Track == "CHECKERED" {
		drawFlagPopup(img, s.Track, now)
		return
	}
	// The initial alert is deliberately the same event treatment as SC and
	// VSC. Once it has had its moment, a red flag owns the whole panel so the
	// useful stopped-race context remains readable from across the pit wall.
	if s.RedFlagActive && !showAlert {
		drawRedFlagScreen(img, s, now)
		if showFormationLap {
			drawFormationLapPopup(img, now)
		}
		return
	}
	if !s.RedFlagActive && now.Before(t.restartUntil) {
		drawRestartAnimation(img, s, now)
		return
	}
	if showFormationLap && !s.RedFlagActive {
		drawFormationLapPopup(img, now)
		return
	}
	interval := showInterval(s, now, t.cfg.IntervalCycleSeconds)
	rows := t.towerRows(s, now)
	mode := timingModeLabel(s, interval)
	if qualifyingStageLabel(s, len(rows)) != "" {
		mode = ""
	}
	drawFlagBar(img, s.Track, s.TrackSector, mode, now)
	t.drawFixedRows(img, rows, interval, now)
	drawDottedDivider(img, 126)
	if len(rows) > staticRows {
		cycle := rows[staticRows:]
		first, offset := t.cycleFrame(now, len(cycle))
		clip := common.View{Image: img, Region: image.Rect(0, 128, 128, 192)}
		for i := 0; i < cycleRows+1 && first+i < len(cycle); i++ {
			drawRowAt(clip, cycle[first+i], i*rowHeight-offset, interval, now)
		}
	}
	if showAlert {
		drawFlagPopup(img, s.Track, now)
	}
}

func recentSessionRestart(s *State, now time.Time) bool {
	if s.RestartAt.IsZero() || !strings.EqualFold(s.SessionStatus, "Started") {
		return false
	}
	source := trackTimeForDisplay(s, now)
	return !source.Before(s.RestartAt.Add(-5*time.Second)) && !source.After(s.RestartAt.Add(3*time.Minute))
}

func startIsRedResume(s *State) bool {
	if s.RestartAt.IsZero() || s.SegmentStartedAt.IsZero() || !strings.EqualFold(s.SessionStatus, "Started") {
		return false
	}
	delta := s.SegmentStartedAt.Sub(s.RestartAt)
	return delta >= -2*time.Minute && delta <= 2*time.Minute
}

func qualifyingBreakStage(s *State, now time.Time) int {
	if s.QualStage == 0 || s.RedFlagActive || s.Track == "RED" || s.QualStage > 3 {
		return 0
	}
	status := strings.ToUpper(s.SessionStatus)
	if status == "FINISHED" || status == "FINALISED" || status == "FINALIZED" || status == "ENDED" {
		if s.QualStage < 3 {
			return s.QualStage
		}
		return 0
	}
	if (status == "INACTIVE" || status == "PENDING") && s.QualStage > 1 {
		return s.QualStage - 1
	}
	if status != "STARTED" || s.Track != "GREEN" || s.ClockRunning {
		return 0
	}
	clock := clockLabel(s.Clock, s.ClockAt, s.ClockRunning, now)
	if clock != "00:00" && clock != "00:00:00" {
		return 0
	}
	visible := len(visibleTimingRows(s))
	if len(s.Rows) <= 10 || visible == len(s.Rows) || s.QualStage >= 3 {
		return 0
	}
	return s.QualStage
}

func drawQualifyingBreak(img draw.Image, s *State, stage int, now time.Time) {
	drawQualifyingBreakAt(img, s, stage, now, 2*time.Second)
}

func drawQualifyingBreakAt(img draw.Image, s *State, stage int, now time.Time, elapsed time.Duration) {
	accent := sessionAccent(s)
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(10, 7, 18))
	shift := int(now.UnixNano()/150_000_000) % 20
	for x := -20 + shift; x < 128; x += 20 {
		display.FillRect(img, image.Rect(x, 0, x+7, 15), common.RGB(35, 20, 48))
	}
	display.FillRect(img, image.Rect(0, 15, 128, 18), accent)
	prefix := "Q"
	if strings.Contains(strings.ToUpper(s.Session), "SPRINT") {
		prefix = "SQ"
	}
	drawMarquee(img, 2, 24, 124, venueGlyphs.Replace(s.Circuit+" / "+s.Session), common.Dim, now)
	common.Text(img, 64, 37, 2, prefix+fmt.Sprint(stage), accent)
	common.Small(img, 64, 56, "SEGMENT COMPLETE", common.White)
	field := len(s.Rows)
	cut := max(0, (field-10)/2)
	lo, hi := field-cut+1, field
	cutoff := field - cut
	if stage == 2 {
		lo, hi, cutoff = 11, 10+cut, 10
	}
	cutoffText := ""
	for _, row := range s.Rows {
		if row.Position == cutoff && row.BestLapValue != "" {
			cutoffText = "P" + strconv.Itoa(cutoff) + " " + row.TLA + " " + row.BestLapValue
			break
		}
	}
	if cutoffText != "" {
		common.Small(img, 64, 66, "CUTOFF / "+cutoffText, common.White)
	}
	common.Small(img, 64, 78, "ELIMINATED", common.RGB(220, 100, 100))
	y := 88
	visible := min(cut, 1+max(0, int(elapsed/(180*time.Millisecond))))
	for pos := lo; pos <= hi && pos-lo < visible; pos++ {
		for _, row := range s.Rows {
			if row.Position != pos {
				continue
			}
			display.FillRect(img, image.Rect(18, y, 110, y+11), common.RGB(45, 0, 0))
			display.FillRect(img, image.Rect(18, y, 20, y+11), row.Color)
			display.DrawText(img, 25, y+2, 1, fmt.Sprint(pos), common.Dim)
			display.DrawText(img, 63, y+2, 1, common.Trim(row.TLA, 3), row.Color)
			break
		}
		y += 12
	}
	common.Small(img, 64, 176, prefix+fmt.Sprint(stage+1)+" NEXT / AWAITING START", accent)
}

func qualifyingStageLabel(s *State, visible int) string {
	if s.Type != "Qualifying" && !strings.Contains(strings.ToUpper(s.Session), "SHOOTOUT") && !strings.Contains(strings.ToUpper(s.Session), "SPRINT QUALIFY") {
		return ""
	}
	prefix := "Q"
	if strings.Contains(strings.ToUpper(s.Session), "SPRINT") {
		prefix = "SQ"
	}
	if s.QualStage >= 1 && s.QualStage <= 3 {
		return prefix + fmt.Sprint(s.QualStage)
	}
	if visible <= 10 && len(s.Rows) > 10 {
		return prefix + "3"
	}
	if visible < len(s.Rows) {
		return prefix + "2"
	}
	return prefix + "1"
}

// Knockout flags arrive after a qualifying segment. Require the entire cut
// to be marked before removing that group, so a single early retirement does
// not prematurely shrink the tower. 22 starters means six in each cut;
// older 20-car sessions still have five.
func visibleTimingRows(s *State) []Row {
	if s.Type != "Qualifying" && !strings.Contains(strings.ToUpper(s.Session), "SHOOTOUT") && !strings.Contains(strings.ToUpper(s.Session), "SPRINT QUALIFY") {
		return s.Rows
	}
	field := len(s.Rows)
	if s.QualStage == 3 && field > 10 {
		return s.Rows[:10]
	}
	if field <= 10 {
		return s.Rows
	}
	cut := (field - 10) / 2
	if cut < 1 {
		return s.Rows
	}
	firstCut, secondCut := 0, 0
	for _, row := range s.Rows {
		if !row.KnockedOut {
			continue
		}
		switch {
		case row.Position > field-cut && row.Position <= field:
			firstCut++
		case row.Position > 10 && row.Position <= 10+cut:
			secondCut++
		}
	}
	limit := field
	if firstCut == cut {
		limit = field - cut
	}
	if secondCut == cut {
		limit = 10
	}
	if limit == field {
		return s.Rows
	}
	visible := make([]Row, 0, limit)
	for _, row := range s.Rows {
		if row.Position <= limit {
			visible = append(visible, row)
		}
	}
	return visible
}

func sessionAwaitingStart(s *State) bool {
	if s.StartAt.IsZero() {
		return false
	}
	if s.QualStage > 1 || s.RedFlagActive || !s.RestartAt.IsZero() {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(s.SessionStatus)) {
	case "INACTIVE", "NOTSTARTED", "NOT STARTED", "SCHEDULED", "PENDING":
		return true
	case "":
		return !s.TrackTime.IsZero() && s.TrackTime.Before(s.StartAt)
	}
	return false
}

func beforeCountdown(start, source time.Time) string {
	seconds := int(math.Ceil(start.Sub(source).Seconds()))
	if seconds <= 0 {
		return "AWAITING START"
	}
	if seconds >= 86400 {
		return fmt.Sprintf("%dD %02dH", seconds/86400, (seconds%86400)/3600)
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

var venueGlyphs = strings.NewReplacer(
	"Ã", "A", "Á", "A", "À", "A", "Â", "A", "Ä", "A",
	"É", "E", "È", "E", "Ê", "E", "Ë", "E",
	"Í", "I", "Ì", "I", "Î", "I", "Ï", "I",
	"Õ", "O", "Ó", "O", "Ò", "O", "Ô", "O", "Ö", "O",
	"Ú", "U", "Ù", "U", "Û", "U", "Ü", "U", "Ç", "C", "Ñ", "N",
)

func drawSessionBefore(img draw.Image, s *State, now time.Time) {
	accent := sessionAccent(s)
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(5, 9, 14))
	// Animated starting grid and a running scan line give the waiting screen
	// some motion while preserving the venue, time, and conditions at a glance.
	shift := int(now.UnixNano()/120_000_000) % 24
	for x := -24 + shift; x < 128; x += 24 {
		display.FillRect(img, image.Rect(x, 0, x+8, 10), common.RGB(25, 35, 47))
	}
	display.FillRect(img, image.Rect(0, 10, 128, 12), accent)
	drawMarquee(img, 2, 18, 124, "UP NEXT / "+venueGlyphs.Replace(s.Circuit), accent, now)
	common.Text(img, 64, 34, 1, common.Trim(s.Session, 20), common.White)
	place := s.Venue
	if place == "" {
		place = s.Country
	} else if s.Country != "" {
		place += ", " + s.Country
	}
	if place == "" {
		place = s.Circuit
	}
	drawMarquee(img, 2, 49, 124, venueGlyphs.Replace(place), common.Dim, now)
	start := s.StartAt
	if s.TrackLocation != nil {
		start = start.In(s.TrackLocation)
	}
	common.Small(img, 64, 63, strings.ToUpper(start.Format("Mon 02 Jan 2006")), common.White)
	common.Small(img, 64, 74, start.Format("15:04")+" TRACK LOCAL", common.Dim)
	display.FillRect(img, image.Rect(7, 88, 121, 131), common.RGB(12, 23, 32))
	display.FillRect(img, image.Rect(7, 88, 121, 90), accent)
	countdownLabel := "SESSION START IN"
	if s.Type == "Race" || s.Type == "Sprint" {
		countdownLabel = "FORMATION LAP START IN"
	}
	common.Small(img, 64, 94, countdownLabel, accent)
	remaining := beforeCountdown(s.StartAt, trackTimeForDisplay(s, now))
	scale := 2
	if len(remaining) > 10 {
		scale = 1
	}
	common.Text(img, 64, 107, scale, remaining, common.White)
	if s.AirTemp != "" || s.TrackTemp != "" || s.Humidity != "" || s.WindSpeed != "" {
		common.Small(img, 64, 139, "TRACK CONDITIONS", accent)
		weather := ""
		if s.AirTemp != "" {
			weather = "AIR " + s.AirTemp + "C"
		}
		if s.TrackTemp != "" {
			if weather != "" {
				weather += "  "
			}
			weather += "TRACK " + s.TrackTemp + "C"
		}
		common.Small(img, 64, 150, common.Trim(weather, 30), common.White)
		extra := ""
		if s.Humidity != "" {
			extra = "HUM " + s.Humidity + "%"
		}
		if s.Rainfall != "" {
			if extra != "" {
				extra += "  "
			}
			if s.Rainfall == "0" {
				extra += "DRY"
			} else {
				extra += "RAIN"
			}
		}
		common.Small(img, 64, 161, common.Trim(extra, 30), common.Dim)
		if s.WindSpeed != "" {
			common.Small(img, 64, 170, "WIND "+s.WindSpeed+" M/S", common.Dim)
		}
	}
	for i := 0; i < 5; i++ {
		x := 22 + i*18
		shade := common.RGB(45, 54, 60)
		if i == int(now.UnixNano()/280_000_000)%5 {
			shade = accent
		}
		display.FillRect(img, image.Rect(x, 180, x+10, 186), shade)
	}
}

// A map takes the central area on practice, pre-Q1, and alternating race
// waiting screens. The SVG is rasterized at its final LED resolution at build
// time, so this path only composites an embedded 112x80 bitmap.
func drawSessionBeforeMap(img draw.Image, s *State, now time.Time, trackMap image.Image) {
	accent := sessionAccent(s)
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(5, 9, 14))
	shift := int(now.UnixNano()/120_000_000) % 24
	for x := -24 + shift; x < 128; x += 24 {
		display.FillRect(img, image.Rect(x, 0, x+8, 10), common.RGB(25, 35, 47))
	}
	display.FillRect(img, image.Rect(0, 10, 128, 12), accent)
	drawMarquee(img, 2, 18, 124, "UP NEXT / "+venueGlyphs.Replace(s.Circuit), accent, now)
	common.Text(img, 64, 32, 1, common.Trim(s.Session, 20), common.White)
	start := s.StartAt
	if s.TrackLocation != nil {
		start = start.In(s.TrackLocation)
	}
	common.Small(img, 64, 43, strings.ToUpper(start.Format("Mon 02 Jan 15:04"))+" LOCAL", common.Dim)
	drawTrackGlow(img, trackMap, image.Pt(8, 48), accent)
	draw.Draw(img, image.Rect(8, 48, 120, 128), trackMap, trackMap.Bounds().Min, draw.Over)
	display.FillRect(img, image.Rect(7, 132, 121, 166), common.RGB(12, 23, 32))
	display.FillRect(img, image.Rect(7, 132, 121, 134), accent)
	countdownLabel := "SESSION START IN"
	if s.Type == "Qualifying" {
		countdownLabel = "Q1 STARTS IN"
	} else if s.Type == "Race" || s.Type == "Sprint" {
		countdownLabel = "FORMATION LAP IN"
	}
	common.Small(img, 64, 137, countdownLabel, accent)
	remaining := beforeCountdown(s.StartAt, trackTimeForDisplay(s, now))
	scale := 2
	if len(remaining) > 10 {
		scale = 1
	}
	common.Text(img, 64, 148, scale, remaining, common.White)
	weather := ""
	if s.AirTemp != "" {
		weather = "AIR " + s.AirTemp + "C"
	}
	if s.TrackTemp != "" {
		if weather != "" {
			weather += "  "
		}
		weather += "TRACK " + s.TrackTemp + "C"
	}
	common.Small(img, 64, 173, common.Trim(weather, 30), common.White)
	extra := ""
	if s.Humidity != "" {
		extra = "HUM " + s.Humidity + "%"
	}
	if s.Rainfall != "" {
		if extra != "" {
			extra += "  "
		}
		if s.Rainfall == "0" {
			extra += "DRY"
		} else {
			extra += "RAIN"
		}
	}
	common.Small(img, 64, 183, common.Trim(extra, 30), common.Dim)
}

// Show the complete grid before formation, then briefly yield to the map.
// A tall viewport gives the grid enough time to scroll through every row.
func drawPreRaceStartingGrid(img draw.Image, s *State, now time.Time, elapsed time.Duration) {
	accent := sessionAccent(s)
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(6, 7, 12))
	drawCheckers(img, image.Rect(0, 0, 128, 8), now, 4)
	common.Small(img, 64, 13, "STARTING GRID", accent)
	common.Small(img, 64, 25, common.Trim(s.Circuit, 24), common.Dim)
	const viewportHeight = 136
	clip := common.View{Image: img, Region: image.Rect(0, 38, 128, 174)}
	offset := gridScrollOffset(elapsed, gridMaxScrollForViewport(s.GridRows, viewportHeight))
	drawGridTrackHighlighted(clip, s.GridRows, viewportHeight, offset, elapsed < gridStartHoldFor)
	display.FillRect(img, image.Rect(0, 176, 128, 177), accent)
	common.Small(img, 64, 183, "START IN "+beforeCountdown(s.StartAt, trackTimeForDisplay(s, now)), common.White)
}

// Once the scheduled formation lap begins, the countdown card becomes a
// compact grid. The session and circuit context remain in the same place.
func drawFormationGridScreen(img draw.Image, s *State, now time.Time, elapsed time.Duration) {
	accent := sessionAccent(s)
	display.FillRect(img, img.Bounds(), common.RGB(5, 9, 14))
	display.FillRect(img, image.Rect(0, 0, 128, 3), accent)
	drawMarquee(img, 2, 9, 124, venueGlyphs.Replace(s.Circuit), common.Dim, now)
	common.Text(img, 64, 21, 1, "FORMATION LAP", common.White)
	display.FillRect(img, image.Rect(0, 34, 128, 35), accent)
	rows := s.GridRows
	if !rowsHaveGrid(rows) {
		common.Small(img, 64, 92, "GRID UPDATING", common.Dim)
	} else {
		const viewportHeight = 112
		clip := common.View{Image: img, Region: image.Rect(0, 40, 128, 152)}
		offset := gridScrollOffset(elapsed, gridMaxScrollForViewport(rows, viewportHeight))
		drawGridTrack(clip, rows, viewportHeight, offset)
		if last, completed, total, ok := formationLapProgress(s); ok {
			common.Small(img, 64, 157, "EST. PROGRESS / P"+strconv.Itoa(last.Position)+" "+common.Trim(last.TLA, 3), common.Dim)
			display.FillRect(img, image.Rect(12, 168, 116, 172), common.RGB(27, 39, 48))
			width := 104 * completed / total
			if width > 0 {
				display.FillRect(img, image.Rect(12, 168, 12+width, 172), accent)
			}
		} else {
			common.Small(img, 64, 160, "PROGRESS UNAVAILABLE", common.Dim)
		}
	}
	weather := ""
	if s.AirTemp != "" {
		weather = "AIR " + s.AirTemp + "C"
	}
	if s.TrackTemp != "" {
		if weather != "" {
			weather += "  "
		}
		weather += "TRACK " + s.TrackTemp + "C"
	}
	common.Small(img, 64, 182, common.Trim(weather, 29), common.Dim)
}

// Mini-sector status is filled in by F1MV as a car travels the formation lap.
// GridRows may be a cached qualifying order, so use live Rows for telemetry.
func formationLapProgress(s *State) (Row, int, int, bool) {
	for i := len(s.GridRows) - 1; i >= 0; i-- {
		starter := s.GridRows[i]
		if starter.PitLaneStart {
			continue
		}
		for _, live := range s.Rows {
			if live.Number != starter.Number {
				continue
			}
			completed, total := 0, 0
			for _, sector := range live.Sectors {
				for _, segment := range sector.Segments {
					total++
					if segment.Status != 0 {
						completed++
					}
				}
			}
			if total == 0 {
				return Row{}, 0, 0, false
			}
			return starter, completed, total, true
		}
		return Row{}, 0, 0, false
	}
	return Row{}, 0, 0, false
}

// sessionPresentation turns the live-timing lifecycle into two intentional
// takeovers. The starting screen is deliberately short; the final screen stays
// up until a new session replaces it, so the display remains useful after a
// practice, qualifying, sprint-qualifying, sprint, or race has ended.
func (t *Timing) sessionPresentation(s *State, now time.Time) (starting, finished bool) {
	if s.SessionKey != t.renderSessionKey {
		t.renderSessionKey = s.SessionKey
		t.renderSessionStatus = ""
		t.sessionStartUntil = time.Time{}
		t.redScreenActive = false
		t.restartUntil = time.Time{}
		t.renderedRestartAt = time.Time{}
		t.qualifyingFinishAt = time.Time{}
		t.qualifyingBreakAt = time.Time{}
		t.qualifyingBreakShown = 0
		t.beforeScreenAt = time.Time{}
		t.preRaceGridAt = time.Time{}
	}
	status := strings.ToUpper(strings.TrimSpace(s.SessionStatus))
	if status == "STARTED" || status == "FINISHED" || status == "FINALISED" || status == "FINALIZED" || status == "ENDED" {
		t.beforeScreenAt = time.Time{}
		t.preRaceGridAt = time.Time{}
	}
	if status != "FINISHED" && status != "FINALISED" && status != "FINALIZED" && status != "ENDED" {
		t.qualifyingFinishAt = time.Time{}
	}
	if status != t.renderSessionStatus {
		t.renderSessionStatus = status
		if status == "STARTED" && !t.redScreenActive && !s.RedFlagActive {
			t.sessionStartUntil = now.Add(sessionStartFor)
		}
	}
	if t.redScreenActive || s.RedFlagActive {
		t.sessionStartUntil = time.Time{}
	}
	switch status {
	case "FINISHED", "FINALISED", "FINALIZED", "ENDED":
		return false, true
	}
	return now.Before(t.sessionStartUntil), false
}

func sessionResultLabel(s *State) string {
	if s.Type == "Race" || s.Type == "Sprint" {
		return "WINNER"
	}
	name := strings.ToUpper(s.Session)
	if strings.Contains(name, "QUALIFY") || strings.Contains(name, "SHOOTOUT") {
		return "POLE"
	}
	return "FASTEST"
}

func sessionAccent(s *State) color.RGBA {
	switch sessionResultLabel(s) {
	case "WINNER":
		return common.RGB(230, 45, 45)
	case "POLE":
		return common.RGB(188, 95, 255)
	default:
		return common.RGB(0, 210, 205)
	}
}

func drawSessionStarted(img draw.Image, s *State, now time.Time) {
	accent := sessionAccent(s)
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(0, 15, 8))
	// A moving start-light stripe keeps the moment alive without obscuring the
	// information someone needs when glancing over from the pit wall.
	shift := int(now.UnixNano()/100_000_000) % 28
	for x := -28 + shift; x < 128; x += 28 {
		display.FillRect(img, image.Rect(x, 0, x+10, 192), common.RGB(0, 34, 15))
	}
	display.FillRect(img, image.Rect(0, 0, 128, 3), accent)
	common.Small(img, 64, 12, common.Trim(s.Circuit, 20), common.RGB(130, 190, 155))
	common.Small(img, 64, 29, common.Trim(s.Session, 20), common.White)
	for i := 0; i < 5; i++ {
		lit := i <= int(now.UnixNano()/220_000_000)%5
		shade := common.RGB(0, 65, 27)
		if lit {
			shade = common.RGB(0, 230, 70)
		}
		x := 18 + i*19
		display.FillRect(img, image.Rect(x, 48, x+11, 59), shade)
	}
	common.Text(img, 64, 76, 2, "GREEN FLAG", common.White)
	startLabel := "SESSION"
	if s.QualStage > 0 {
		startLabel = qualifyingStageLabel(s, len(visibleTimingRows(s)))
	}
	common.Text(img, 64, 105, 2, startLabel, common.White)
	common.Text(img, 64, 130, 2, "STARTED", accent)
	common.Small(img, 64, 160, "LIVE TIMING ONLINE", common.RGB(145, 205, 165))
}

func drawSessionFinished(img draw.Image, s *State, now time.Time) {
	accent := sessionAccent(s)
	display.FillRect(img, img.Bounds(), common.RGB(0, 0, 0))
	drawCheckers(img, image.Rect(0, 0, 128, 8), now, 4)
	display.FillRect(img, image.Rect(0, 8, 128, 10), accent)
	drawMarquee(img, 2, 15, 124, venueGlyphs.Replace(s.Circuit), common.Dim, now)
	common.Small(img, 64, 26, common.Trim(s.Session, 28)+" / COMPLETE", accent)
	if len(s.Rows) == 0 {
		common.Small(img, 64, 96, "AWAITING CLASSIFICATION", common.Dim)
		return
	}
	leader := s.Rows[0]
	label := sessionResultLabel(s)
	if label == "POLE" {
		label = "PROVISIONAL POLE"
	}
	common.Small(img, 64, 42, label, common.White)
	display.FillRect(img, image.Rect(8, 53, 120, 105), common.RGB(18, 18, 18))
	display.FillRect(img, image.Rect(8, 53, 11, 105), leader.Color)
	common.Text(img, 64, 61, 2, "P1 "+common.Trim(leader.TLA, 3), leader.Color)
	value := common.Trim(displayedRowTime(leader, false), 10)
	if s.Type == "Race" || s.Type == "Sprint" {
		lastLap := common.Trim(leader.LastLapValue, 10)
		if lastLap != "" {
			common.Small(img, 64, 80, "LAST LAP", common.Dim)
			common.Text(img, 64, 91, 1, lastLap, common.White)
		}
	} else if value != "" {
		common.Text(img, 64, 87, 1, value, common.White)
	}
	for i := 1; i < min(3, len(s.Rows)); i++ {
		drawFinalResultRow(img, s.Rows[i], 115+(i-1)*20)
	}
	if s.Type == "Qualifying" || strings.Contains(strings.ToUpper(s.Session), "QUALIFY") {
		common.Small(img, 64, 165, "SUBJECT TO PENALTIES", common.Dim)
	}
	drawCheckers(img, image.Rect(0, 184, 128, 192), now, 4)
}

// Each car occupies a staggered grid box. Qualifying's result remains
// provisional; the race screen shows the actual grid and pit-lane starters.
func drawProvisionalGrid(img draw.Image, s *State, now time.Time, elapsed time.Duration) {
	accent := sessionAccent(s)
	rows := s.Rows
	if len(s.GridRows) > 0 {
		rows = s.GridRows
	}
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(6, 7, 12))
	drawCheckers(img, image.Rect(0, 0, 128, 8), now, 4)
	title, footer := "PROVISIONAL GRID", "SUBJECT TO PENALTIES"
	if s.Type == "Race" || s.Type == "Sprint" {
		title, footer = "STARTING GRID", "FORMATION LAP"
	}
	common.Small(img, 64, 13, title, accent)
	common.Small(img, 64, 25, common.Trim(s.Circuit, 24), common.Dim)
	const viewportHeight = 136
	maxScroll := gridMaxScrollForViewport(rows, viewportHeight)
	offset := gridScrollOffset(elapsed, maxScroll)
	clip := common.View{Image: img, Region: image.Rect(0, 38, 128, 174)}
	drawGridTrack(clip, rows, viewportHeight, offset)
	display.FillRect(img, image.Rect(0, 176, 128, 177), accent)
	common.Small(img, 64, 183, footer, common.Dim)
}

func drawGridTrack(clip common.View, rows []Row, viewportHeight, offset int) {
	drawGridTrackHighlighted(clip, rows, viewportHeight, offset, false)
}
func drawGridTrackHighlighted(clip common.View, rows []Row, viewportHeight, offset int, highlight bool) {
	display.FillRect(clip, image.Rect(63, 0, 65, viewportHeight), common.RGB(20, 21, 27))
	for y := 2 - offset%10; y < viewportHeight; y += 10 {
		display.FillRect(clip, image.Rect(63, y, 65, y+4), common.RGB(80, 80, 88))
	}
	for _, row := range rows {
		if row.Position < 1 || row.Position > 22 {
			continue
		}
		x, y := 10, gridPairStep*((row.Position-1)/2)-offset
		if row.Position%2 == 0 {
			x, y = 70, y+gridStagger
		}
		shade := row.Color
		if row.PitLaneStart {
			shade = common.RGB(65, 65, 72)
		}
		bg := common.RGB(25, 25, 32)
		if highlight && row.Position <= 2 {
			bg = common.RGB(25+row.Color.R/8, 25+row.Color.G/8, 32+row.Color.B/8)
		}
		display.FillRect(clip, image.Rect(x, y, x+gridSlotWidth, y+gridSlotHeight), bg)
		display.FillRect(clip, image.Rect(x, y, x+2, y+gridSlotHeight), shade)
		display.DrawSmallText(clip, x+4, y+3, "P"+strconv.Itoa(row.Position), common.White)
		name := common.Trim(row.TLA, 3)
		if row.PitLaneStart {
			name = "EMPTY"
		}
		display.DrawSmallText(clip, x+24, y+3, name, shade)
	}
	base := gridBaseHeight(rows)
	pitIndex := 0
	for _, row := range rows {
		if !row.PitLaneStart {
			continue
		}
		if pitIndex == 0 {
			display.DrawSmallText(clip, 18, base+7-offset, "PIT LANE START", common.White)
		}
		y := base + 17 + pitIndex*16 - offset
		display.FillRect(clip, image.Rect(18, y, 110, y+13), common.RGB(25, 25, 32))
		display.FillRect(clip, image.Rect(18, y, 21, y+13), row.Color)
		display.DrawSmallText(clip, 27, y+4, common.Trim(row.TLA, 3), row.Color)
		pitIndex++
	}
}

// A grid needs a complete, unique starting order. A partially populated race
// TimingData payload must not silently turn into a misleading grid.
func rowsHaveGrid(rows []Row) bool {
	if len(rows) < 16 || len(rows) > 22 {
		return false
	}
	seen := make([]bool, len(rows)+1)
	for _, row := range rows {
		if row.Position < 1 || row.Position > len(rows) || seen[row.Position] {
			return false
		}
		seen[row.Position] = true
	}
	return true
}

func gridMaxScroll(rows []Row) int {
	return gridMaxScrollForViewport(rows, 136)
}

func gridBaseHeight(rows []Row) int {
	maxPosition := 0
	for _, row := range rows {
		if row.Position > maxPosition && row.Position <= 22 {
			maxPosition = row.Position
		}
	}
	pairs := (maxPosition + 1) / 2
	contentHeight := max(0, pairs-1)*gridPairStep + gridSlotHeight
	if maxPosition%2 == 0 {
		contentHeight += gridStagger
	}
	return contentHeight
}

func gridMaxScrollForViewport(rows []Row, viewportHeight int) int {
	contentHeight := gridBaseHeight(rows)
	pitCount := 0
	for _, row := range rows {
		if row.PitLaneStart {
			pitCount++
		}
	}
	if pitCount > 0 {
		contentHeight += 17 + (pitCount-1)*16 + 13
	}
	return max(0, contentHeight-viewportHeight)
}

func gridCycleDuration(maxScroll int) time.Duration {
	return gridStartHoldFor + time.Duration(maxScroll)*time.Second/gridScrollSpeed + gridPauseFor
}

func gridScrollOffset(elapsed time.Duration, maxScroll int) int {
	if maxScroll <= 0 || elapsed <= 0 {
		return 0
	}
	travel := time.Duration(maxScroll) * time.Second / gridScrollSpeed
	phase := elapsed % (gridStartHoldFor + travel + gridPauseFor)
	if phase < gridStartHoldFor {
		return 0
	}
	phase -= gridStartHoldFor
	if phase >= travel {
		return maxScroll
	}
	return int(phase * gridScrollSpeed / time.Second)
}

func drawFinalResultRow(img draw.Image, row Row, y int) {
	display.FillRect(img, image.Rect(10, y, 118, y+15), common.RGB(14, 14, 14))
	display.FillRect(img, image.Rect(10, y, 13, y+15), row.Color)
	display.DrawText(img, 18, y+4, 1, fmt.Sprint(row.Position), common.Dim)
	display.DrawText(img, 38, y+4, 1, common.Trim(row.TLA, 3), row.Color)
	value := common.Trim(displayedRowTime(row, false), 11)
	display.DrawText(img, 116-display.TextWidth(value, 1), y+4, 1, value, common.White)
}

// sessionLabel keeps timed sessions (practice, qualifying, and shootouts) on
// the F1MV clock even if LapCount happens to contain a non-zero TotalLaps.
func sessionLabel(s *State, now time.Time) string {
	if (s.Type == "Race" || s.Type == "Sprint") && s.Total > 0 {
		return fmt.Sprintf("LAP %d / %d", s.Lap, s.Total)
	}
	return clockLabel(s.Clock, s.ClockAt, s.ClockRunning, now)
}

func clockLabel(value string, anchor time.Time, running bool, now time.Time) string {
	if value == "" || !running || anchor.IsZero() {
		return value
	}
	parts := strings.Split(value, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return value
	}
	seconds := 0
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return value
		}
		seconds = seconds*60 + n
	}
	seconds = max(0, seconds-max(0, int(now.Sub(anchor).Seconds())))
	if len(parts) == 3 {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func showInterval(s *State, now time.Time, switchSeconds int) bool {
	if (s.Type != "Race" && s.Type != "Sprint") || switchSeconds < 1 || s.GapCycleStarted.IsZero() {
		return false
	}
	return int(now.Sub(s.GapCycleStarted).Seconds())/switchSeconds%2 == 1
}

func timingModeLabel(s *State, interval bool) string {
	if s.Type != "Race" && s.Type != "Sprint" {
		return ""
	}
	if interval {
		return "INTERVAL"
	}
	return "LEADER"
}

func isPopupFlag(track string) bool {
	switch track {
	case "SC", "VSC", "RED", "CHECKERED":
		return true
	}
	return false
}

// shouldShowFlagPopup starts one short, non-repeating alert when a major flag
// arrives. The timing tower returns automatically once the alert expires.
func (t *Timing) shouldShowFlagPopup(track string, now time.Time) bool {
	if track != t.flagStatus {
		t.flagStatus = track
		if isPopupFlag(track) {
			t.flagPopupUntil = now.Add(flagPopupFor)
		} else {
			t.flagPopupUntil = time.Time{}
		}
	}
	return now.Before(t.flagPopupUntil)
}

func (t *Timing) shouldShowFormationLapPopup(active bool, now time.Time) bool {
	if active && !t.formationLapActive {
		t.formationLapActive = true
		t.formationPopupUntil = now.Add(flagPopupFor)
	}
	if !active {
		t.formationLapActive = false
		t.formationPopupUntil = time.Time{}
	}
	return now.Before(t.formationPopupUntil)
}

func drawRedFlagScreen(img draw.Image, s *State, now time.Time) {
	// Full-height banner, with a subtle travelling darker stripe so it still
	// reads as a live panel while the race is stopped.
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(7, 0, 0))
	display.FillRect(img, image.Rect(0, 0, 128, 22), common.RGB(152, 0, 0))
	shift := int(now.UnixNano()/250_000_000) % 32
	for x := -32 + shift; x < 128; x += 32 {
		display.FillRect(img, image.Rect(x, 0, x+12, 22), common.RGB(175, 0, 0))
	}
	common.Text(img, 64, 5, 2, "RED FLAG", common.White)
	trackTime := trackTimeForDisplay(s, now)
	common.Small(img, 64, 27, "TRACK "+trackTime.Format("15:04:05"), common.RGB(255, 130, 130))

	display.FillRect(img, image.Rect(4, 38, 124, 60), common.RGB(45, 0, 0))
	common.Small(img, 64, 41, "INCIDENT", common.RGB(255, 160, 160))
	drawIncidentLabel(img, redFlagCarLabel(s), now)

	common.Small(img, 64, 66, "TOP 3 AT STOPPAGE", common.RGB(255, 160, 160))
	for i, row := range s.Rows[:min(3, len(s.Rows))] {
		drawRedFlagLeader(img, row, 76+i*15)
	}

	display.FillRect(img, image.Rect(4, 124, 124, 188), common.RGB(52, 0, 0))
	display.FillRect(img, image.Rect(4, 124, 124, 126), common.RGB(225, 0, 0))
	if s.RestartAt.IsZero() {
		common.Small(img, 64, 136, "RESTART TIME", common.RGB(255, 170, 170))
		common.Small(img, 64, 158, "AWAITING RACE CONTROL", common.White)
		common.Small(img, 64, 174, "TIMING PAUSED", common.RGB(180, 100, 100))
		return
	}
	common.Small(img, 64, 136, "RESTART IN", common.RGB(255, 170, 170))
	countdownNow := trackTimeForDisplay(s, now)
	common.Text(img, 64, 148, 2, restartCountdown(s.RestartAt, countdownNow), common.White)
	footer := "RACE CONTROL TIME"
	if s.RestartType != "" {
		footer = s.RestartType
	}
	common.Small(img, 64, 174, footer, common.RGB(255, 190, 190))
}

func trackTimeForDisplay(s *State, fallback time.Time) time.Time {
	if !s.TrackTime.IsZero() {
		// Advance between feed samples, re-anchoring when the source changes.
		trackTime := s.TrackTime
		if s.TrackTimeRunning && !s.TrackTimeObservedAt.IsZero() {
			elapsed := fallback.Sub(s.TrackTimeObservedAt)
			if elapsed > 0 {
				trackTime = trackTime.Add(elapsed)
			}
		}
		if s.TrackLocation != nil {
			return trackTime.In(s.TrackLocation)
		}
		return trackTime
	}
	return fallback.UTC() // only reached when F1MV supplies no UTC source
}

func redFlagCarLabel(s *State) string {
	if len(s.RedCars) == 0 {
		if s.TrackConditions {
			return "TRACK CONDITIONS"
		}
		return "IDENTIFYING INCIDENT"
	}
	labels := make([]string, 0, len(s.RedCars))
	for _, number := range s.RedCars {
		label := "CAR " + number
		for _, row := range s.Rows {
			if row.Number == number {
				label = row.Name
				break
			}
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, ", ") + " / INCIDENT"
}

func drawIncidentLabel(img draw.Image, label string, now time.Time) {
	width := display.SmallTextWidth(label)
	if width <= 112 {
		common.Small(img, 64, 51, label, common.White)
		return
	}
	// Long multi-car incidents scroll inside the fixed incident card instead
	// of truncating the later driver's name or the word CRASH.
	gap := 18
	period := width + gap
	offset := int(now.UnixNano()/150_000_000) % period
	x := 4 - offset
	display.DrawSmallText(img, x, 51, label, common.White)
	display.DrawSmallText(img, x+period, 51, label, common.White)
}

func drawRedFlagLeader(img draw.Image, row Row, y int) {
	display.FillRect(img, image.Rect(6, y, 122, y+12), common.RGB(25, 0, 0))
	display.FillRect(img, image.Rect(6, y, 8, y+12), row.Color)
	display.DrawText(img, 12, y+3, 1, fmt.Sprint(row.Position), common.RGB(190, 190, 190))
	display.DrawText(img, 28, y+3, 1, common.Trim(row.TLA, 3), row.Color)
	value := common.Trim(displayedRowTime(row, false), 11)
	display.DrawText(img, 120-display.TextWidth(value, 1), y+3, 1, value, common.White)
}

func restartCountdown(target, now time.Time) string {
	seconds := int(math.Ceil(target.Sub(now).Seconds()))
	if seconds <= 0 {
		return "DUE NOW"
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func drawRestartAnimation(img draw.Image, s *State, now time.Time) {
	display.FillRect(img, image.Rect(0, 0, 128, 192), common.RGB(0, 13, 0))
	phase := int(now.UnixNano()/140_000_000) % 10
	for x := -24 + phase*14; x < 128; x += 70 {
		display.FillRect(img, image.Rect(x, 0, x+18, 192), common.RGB(0, 48, 0))
	}
	common.Text(img, 64, 56, 2, "RESTART", common.White)
	callout := "GREEN FLAG"
	scale := 2
	if s.RestartType != "" {
		callout = s.RestartType
		scale = 1
	}
	common.Text(img, 64, 82, scale, callout, common.RGB(0, 240, 65))
	for i := 0; i < 5; i++ {
		lit := i <= phase/2
		shade := common.RGB(0, 55, 0)
		if lit {
			shade = common.RGB(0, 230, 60)
		}
		x := 18 + i*19
		display.FillRect(img, image.Rect(x, 119, x+11, 130), shade)
	}
	common.Small(img, 64, 148, common.Trim(s.Circuit+"  "+s.Session, 20), common.RGB(150, 220, 150))
}

func drawFormationLapPopup(img draw.Image, now time.Time) {
	card := image.Rect(5, 56, 123, 145)
	display.FillRect(img, image.Rect(3, 54, 125, 147), common.RGB(0, 0, 0))
	display.FillRect(img, card, common.RGB(122, 64, 0))
	shift := int(now.UnixNano()/120_000_000) % 18
	for x := card.Min.X - 18 + shift; x < card.Max.X; x += 18 {
		display.FillRect(img, image.Rect(x, card.Min.Y, x+7, card.Max.Y), common.RGB(177, 93, 0))
	}
	common.Text(img, 64, 69, 2, "EXTRA", common.White)
	common.Text(img, 64, 94, 2, "FORMATION", common.White)
	common.Text(img, 64, 119, 2, "LAP", common.White)
	common.Small(img, 64, 136, "START PROCEDURE EXTENDED", common.RGB(255, 225, 135))
}

func drawFlagBar(img draw.Image, track string, sector int, timingMode string, now time.Time) {
	style, ok := flags[track]
	if !ok {
		style = flags["GREEN"]
	}
	bar := image.Rect(0, 17, 128, 28)
	switch track {
	case "SC", "SC_ENDING":
		display.FillRect(img, bar, style.bg)
		// Blue safety-car chevrons sweep steadily through the compact bar.
		shift := int(now.UnixNano()/120_000_000) % 12
		for x := -12 + shift; x < 128; x += 12 {
			display.FillRect(img, image.Rect(x, 17, x+5, 19), common.RGB(35, 90, 170))
			display.FillRect(img, image.Rect(x+4, 26, x+9, 28), common.RGB(35, 90, 170))
		}
	case "VSC", "VSC_ENDING":
		display.FillRect(img, bar, style.bg)
		// VSC uses a distinct amber dashed pulse rather than SC's blue chevrons.
		shift := int(now.UnixNano()/150_000_000) % 10
		for x := -10 + shift; x < 128; x += 10 {
			display.FillRect(img, image.Rect(x, 17, x+3, 28), common.RGB(205, 115, 0))
		}
	case "RED":
		display.FillRect(img, bar, style.bg)
		// A fast red scan makes the ongoing stoppage visible even after its popup.
		x := int(now.UnixNano()/90_000_000) % 140
		display.FillRect(img, image.Rect(x-12, 17, x, 28), common.RGB(230, 0, 0))
	case "CHECKERED":
		drawCheckers(img, bar, now, 4)
		display.FillRect(img, image.Rect(34, 18, 94, 27), common.RGB(0, 0, 0))
	}
	label := style.label
	if track == "YELLOW" && sector > 0 {
		label = fmt.Sprintf("YELLOW S%d", sector)
	}
	common.Small(img, 64, 20, label, style.fg)
	if timingMode != "" {
		x := 126 - display.SmallTextWidth(timingMode)
		display.DrawSmallText(img, x, 20, timingMode, style.fg)
	}
}

func drawDottedDivider(img draw.Image, y int) {
	for x := 0; x < 128; x += 3 {
		img.Set(x, y, common.RGB(50, 50, 50))
		img.Set(x, y+1, common.RGB(30, 30, 30))
	}
}

func drawFlagPopup(img draw.Image, track string, now time.Time) {
	area := image.Rect(0, 17, 128, 192)
	card := image.Rect(8, 58, 120, 142)
	switch track {
	case "SC":
		// An opaque, animated floating card preserves the surrounding tower.
		display.FillRect(img, image.Rect(5, 62, 123, 146), common.RGB(0, 0, 0))
		display.FillRect(img, card, common.RGB(0, 54, 134))
		for y := card.Min.Y; y < card.Max.Y; y += 14 {
			display.FillRect(img, image.Rect(card.Min.X, y, card.Max.X, y+3), common.RGB(0, 84, 175))
		}
		common.Text(img, 64, 72, 2, "SAFETY", common.White)
		common.Text(img, 64, 98, 2, "CAR", common.White)
		common.Small(img, 64, 126, "TRACK NEUTRALISED", common.RGB(205, 235, 255))
	case "VSC":
		display.FillRect(img, image.Rect(5, 62, 123, 146), common.RGB(0, 0, 0))
		display.FillRect(img, card, common.RGB(156, 70, 0))
		for x := card.Min.X - 12 + int(now.UnixNano()/120_000_000)%12; x < card.Max.X; x += 12 {
			display.FillRect(img, image.Rect(x, card.Min.Y, x+5, card.Max.Y), common.RGB(195, 95, 0))
		}
		common.Text(img, 64, 72, 2, "VIRTUAL", common.White)
		common.Text(img, 64, 98, 2, "SAFETY CAR", common.White)
		common.Small(img, 64, 126, "REDUCE SPEED", common.RGB(255, 225, 135))
	case "RED":
		base := common.RGB(115, 0, 0)
		if now.UnixNano()/180_000_000%2 == 0 {
			base = common.RGB(175, 0, 0)
		}
		display.FillRect(img, image.Rect(5, 62, 123, 146), common.RGB(0, 0, 0))
		display.FillRect(img, card, base)
		for y := card.Min.Y; y < card.Max.Y; y += 18 {
			display.FillRect(img, image.Rect(card.Min.X, y, card.Max.X, y+5), common.RGB(55, 0, 0))
		}
		common.Text(img, 64, 81, 2, "RED FLAG", common.White)
		common.Small(img, 64, 119, "SESSION STOPPED", common.White)
	case "CHECKERED":
		drawCheckers(img, area, now, 8)
		display.FillRect(img, card, common.RGB(0, 0, 0))
		common.Text(img, 64, 82, 2, "CHECKERED", common.White)
		common.Small(img, 64, 120, "SESSION COMPLETE", common.White)
	}
}

func drawCheckers(img draw.Image, rect image.Rectangle, now time.Time, tile int) {
	shift := int(now.UnixNano()/100_000_000) % (tile * 2)
	for y := rect.Min.Y - tile; y < rect.Max.Y; y += tile {
		for x := rect.Min.X - tile*2; x < rect.Max.X+tile; x += tile {
			black := ((x+shift)/(tile)+(y/tile))%2 == 0
			shade := common.White
			if black {
				shade = common.RGB(0, 0, 0)
			}
			display.FillRect(img, image.Rect(x, y, x+tile, y+tile), shade)
		}
	}
}

// cycleFrame scrolls to the last complete set of rows, holds it, and restarts.
func (t *Timing) cycleFrame(now time.Time, cycleLen int) (int, int) {
	if t.scrollStart.IsZero() || t.scrollCycleRows != cycleLen || now.Before(t.scrollStart) {
		t.scrollStart = now
		t.scrollCycleRows = cycleLen
	}
	steps := max(0, cycleLen-cycleRows)
	if steps == 0 {
		return 0, 0
	}
	travel := time.Duration(steps) * cycleRowScroll
	phase := now.Sub(t.scrollStart) % (travel + cycleEndHold)
	if phase >= travel {
		return steps, 0
	}
	first := int(phase / cycleRowScroll)
	offset := int((phase % cycleRowScroll) * rowHeight / cycleRowScroll)
	return first, offset
}

// Long names pan across the available header, holding both ends for readability.
func drawTimingHeader(img draw.Image, s *State, now time.Time) {
	name := venueGlyphs.Replace(strings.ToUpper(strings.TrimSpace(s.Circuit)))
	stage := qualifyingStageLabel(s, len(visibleTimingRows(s)))
	if stage == "" {
		drawMarquee(img, 2, 2, 124, name, common.RGB(160, 160, 160), now)
		return
	}
	label := "QUALI " + stage
	x := 126 - display.SmallTextWidth(label)
	drawMarquee(img, 2, 2, max(0, x-5), name, common.RGB(160, 160, 160), now)
	display.DrawSmallText(img, x, 2, label, common.RGB(188, 95, 255))
}

func drawMarquee(img draw.Image, x, y, available int, value string, shade color.RGBA, now time.Time) {
	name := strings.ToUpper(strings.TrimSpace(value))
	width := display.SmallTextWidth(name)
	offset := 0
	if width > available {
		distance := width - available
		const hold = 2 * time.Second
		travel := time.Duration(distance) * time.Second / 12
		phase := time.Duration(now.UnixNano()) % (2*hold + 2*travel)
		switch {
		case phase < hold:
		case phase < hold+travel:
			offset = int((phase - hold) * 12 / time.Second)
		case phase < 2*hold+travel:
			offset = distance
		default:
			offset = distance - int((phase-2*hold-travel)*12/time.Second)
		}
	} else if y != 2 {
		offset = -(available - width) / 2
	}
	clip := common.View{Image: img, Region: image.Rect(x, y, x+available, y+5)}
	display.DrawSmallText(clip, -offset, 0, name, shade)
}

// An understated one-pixel halo emphasizes the map without obscuring its shape.
func drawTrackGlow(img draw.Image, track image.Image, origin image.Point, accent color.RGBA) {
	b := track.Bounds()
	glow := common.RGB(accent.R/6, accent.G/6, accent.B/6)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := track.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			for _, d := range []image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				px, py := origin.X+x-b.Min.X+d.X, origin.Y+y-b.Min.Y+d.Y
				if image.Pt(px, py).In(img.Bounds()) {
					img.Set(px, py, glow)
				}
			}
		}
	}
}

const swapDuration = 600 * time.Millisecond
const purpleSweepDuration = 1200 * time.Millisecond
const sectorSweepDuration = 3 * time.Second
const leadAccentDuration = 3 * time.Second

type towerSignal struct {
	fastest  bool
	bestLap  string
	sectors  [3]Sector
	sectorAt [3]time.Time
	lapAt    time.Time
}
type towerSwap struct {
	first, second         string
	firstFrom, secondFrom int
	started               time.Time
}

type positionChange struct {
	direction int
	until     time.Time
}

// Changes are tracked per driver and session, not inferred from overtaking telemetry.
func (t *Timing) towerRows(s *State, now time.Time) []Row {
	if t.positionSession != s.SessionKey || t.positions == nil {
		t.positionSession = s.SessionKey
		t.positions = make(map[string]int)
		t.positionChanges = make(map[string]positionChange)
		t.towerSignals = make(map[string]towerSignal)
		t.swap = towerSwap{}
		t.leader = ""
		t.leadChangedAt = time.Time{}
	}
	if s.Type == "Race" || s.Type == "Sprint" {
		for _, row := range s.Rows {
			if row.Position == 1 && row.Number != "" {
				if t.leader != "" && t.leader != row.Number {
					t.leadChangedAt = now
				}
				t.leader = row.Number
				break
			}
		}
	}
	// Animate only an unambiguous adjacent exchange inside the fixed rows.
	changed := []Row{}
	for _, row := range s.Rows {
		if prev, ok := t.positions[row.Number]; ok && prev != row.Position && prev >= 1 && prev <= staticRows && row.Position >= 1 && row.Position <= staticRows {
			changed = append(changed, row)
		}
	}
	if len(changed) == 2 && t.positions[changed[0].Number] == changed[1].Position && t.positions[changed[1].Number] == changed[0].Position && absInt(changed[0].Position-changed[1].Position) == 1 {
		t.swap = towerSwap{changed[0].Number, changed[1].Number, t.positions[changed[0].Number], t.positions[changed[1].Number], now}
	}
	rows := append([]Row(nil), visibleTimingRows(s)...)
	for i := range rows {
		r := &rows[i]
		if r.Position == 1 && r.Number == t.leader {
			r.leadAccentAt = t.leadChangedAt
		}
		if r.Number != "" && r.Position > 0 && r.Position < 99 {
			if previous, ok := t.positions[r.Number]; ok && previous != r.Position {
				direction := -1
				if r.Position < previous {
					direction = 1
				}
				t.positionChanges[r.Number] = positionChange{direction, now.Add(8 * time.Second)}
			}
			t.positions[r.Number] = r.Position
			if change, ok := t.positionChanges[r.Number]; ok && now.Before(change.until) {
				r.PositionChange = change.direction
			}
		}
		if r.Number != "" {
			old, exists := t.towerSignals[r.Number]
			if exists {
				if r.Fastest && r.BestLapValue != "" && (!old.fastest || old.bestLap != r.BestLapValue) {
					old.lapAt = now
				}
				for j, sec := range r.Sectors {
					if sec.Purple && sec.Value != "" && (!old.sectors[j].Purple || old.sectors[j].Value != sec.Value) {
						old.sectorAt[j] = now
					}
				}
			}
			old.fastest, old.bestLap, old.sectors = r.Fastest, r.BestLapValue, r.Sectors
			r.lapSweepAt, r.sectorSweepAt = old.lapAt, old.sectorAt
			t.towerSignals[r.Number] = old
		}
		if s.QualStage == 1 || s.QualStage == 2 {
			if s.Type == "Qualifying" || strings.Contains(strings.ToUpper(s.Session), "SHOOTOUT") || strings.Contains(strings.ToUpper(s.Session), "SPRINT QUALIFY") {
				field := len(s.Rows)
				if field > 10 {
					cutoff := 10
					if s.QualStage == 1 {
						cutoff = field - (field-10)/2
					}
					r.DropZone = r.Position > cutoff && r.Position <= field
				}
			}
		}
	}
	return rows
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Swapping rows leave their old slots before entering their new ones.
func (t *Timing) drawFixedRows(img draw.Image, rows []Row, interval bool, now time.Time) {
	elapsed := now.Sub(t.swap.started)
	active := !t.swap.started.IsZero() && elapsed >= 0 && elapsed < swapDuration
	fixed := min(staticRows, len(rows))
	if active {
		seen := 0
		for _, r := range rows[:fixed] {
			if r.Number == t.swap.first || r.Number == t.swap.second {
				seen++
			}
		}
		active = seen == 2
	}
	for i := 0; i < fixed; i++ {
		r := rows[i]
		if active && (r.Number == t.swap.first || r.Number == t.swap.second) {
			continue
		}
		drawRowAt(img, r, 30+i*rowHeight, interval, now)
	}
	if !active {
		return
	}
	progress := float64(elapsed) / float64(swapDuration)
	clip := common.View{Image: img, Region: image.Rect(0, 30, 128, 126)}
	for i := 0; i < fixed; i++ {
		r := rows[i]
		from := 0
		switch r.Number {
		case t.swap.first:
			from = t.swap.firstFrom
		case t.swap.second:
			from = t.swap.secondFrom
		default:
			continue
		}
		tile := image.NewRGBA(image.Rect(0, 0, 128, rowHeight))
		drawRowAt(tile, r, 0, interval, now)
		y, x := i*rowHeight, 0
		if progress < 0.5 {
			y = (from - 1) * rowHeight
			x = int(256 * progress)
		} else {
			x = int(256 * (1 - progress))
		}
		if r.Position > from {
			x = -x
		}

		draw.Draw(clip, image.Rect(x, y, x+128, y+rowHeight), tile, image.Point{}, draw.Over)
	}
}

func sweepX(start, now time.Time, width int) (int, bool) {
	elapsed := now.Sub(start)
	if start.IsZero() || elapsed < 0 || elapsed >= purpleSweepDuration {
		return 0, false
	}
	return int(elapsed*time.Duration(width+12)/purpleSweepDuration) - 12, true
}

// A taller sweep travels across the sector and its mini-sectors, then clears.
func sectorSweepX(start, now time.Time) (int, bool) {
	elapsed := now.Sub(start)
	if start.IsZero() || elapsed < 0 || elapsed >= sectorSweepDuration {
		return 0, false
	}
	return int(elapsed*60/sectorSweepDuration) - 18, true
}

func tyreColor(compound string) (color.RGBA, string) {
	switch compound {
	case "SOFT":
		return common.RGB(240, 55, 55), "S"
	case "MEDIUM":
		return common.RGB(240, 200, 40), "M"
	case "HARD":
		return common.RGB(225, 225, 225), "H"
	case "INTERMEDIATE":
		return common.RGB(40, 190, 80), "I"
	case "WET":
		return common.RGB(45, 120, 230), "W"
	}
	return color.RGBA{}, ""
}

func drawRow(img draw.Image, r Row, y int, interval bool) {
	drawRowAt(img, r, y, interval, time.Time{})
}

func drawRowAt(img draw.Image, r Row, y int, interval bool, now time.Time) {
	teamColor := r.Color
	if r.DropZone {
		display.FillRect(img, image.Rect(0, y, 128, y+rowInfoHeight), common.RGB(45, 0, 0))
	}
	if r.Retired {
		display.FillRect(img, image.Rect(0, y, 128, y+rowInfoHeight), common.RGB(20, 20, 20))
		teamColor = common.RGB(r.Color.R/3, r.Color.G/3, r.Color.B/3)
	}
	if r.KnockedOut {
		teamColor = common.RGB(r.Color.R/3, r.Color.G/3, r.Color.B/3)
		display.FillRect(img, image.Rect(0, y, 128, y+rowInfoHeight), common.RGB(18, 18, 18))
	}
	display.FillRect(img, image.Rect(0, y, 2, y+rowInfoHeight), teamColor)
	position := fmt.Sprint(r.Position)
	display.DrawText(img, 18-display.TextWidth(position, 1), y+3, 1, position, common.Dim)
	display.DrawText(img, 20, y+3, 1, common.Trim(r.TLA, 3), teamColor)
	rowTime := displayedRowTime(r, interval)
	text := common.Trim(rowTime, 14)
	width := display.TextWidth(text, 1)
	x := 126 - width
	if r.PositionChange != 0 {
		c := common.RGB(230, 50, 50)
		if r.PositionChange > 0 {
			c = common.RGB(0, 210, 80)
		}
		for dy := 0; dy < 3; dy++ {
			width := dy
			py := y + 2 + dy
			if r.PositionChange < 0 {
				py = y + 8 - dy
			}
			display.FillRect(img, image.Rect(4-width, py, 5+width, py+1), c)
		}
		display.FillRect(img, image.Rect(3, y+5, 6, y+7), c)
	}

	if shade, letter := tyreColor(r.TyreCompound); letter != "" && x >= 65 && !r.Retired {
		display.FillRect(img, image.Rect(45, y+2, 52, y+10), shade)
		if r.TyreUsedKnown && r.TyreUsed {
			dark := common.RGB(shade.R/3, shade.G/3, shade.B/3)
			for py := 0; py < 8; py++ {
				for px := 0; px < 7; px++ {
					if (px+py)%4 == 0 {
						img.Set(45+px, y+2+py, dark)
					}
				}
			}
		}
		display.DrawSmallText(img, 47, y+3, letter, common.RGB(0, 0, 0))
		if r.TyreLapsKnown {
			display.DrawSmallText(img, 54, y+3, strconv.Itoa(r.TyreLaps), common.Dim)
		}
	}
	fg := common.RGB(150, 150, 150)
	if r.Retired {
		fg = common.RGB(100, 100, 100)
	}
	var bg color.RGBA
	switch {
	case r.Penalty:
		bg = common.RGB(180, 20, 20)
	case r.Investigating:
		bg = common.RGB(180, 150, 0)
	case r.Fastest && !r.Retired:
		bg = common.RGB(148, 0, 211)
	case r.KnockedOut:
		bg = common.RGB(55, 55, 55)
	}
	if bg.A != 0 && text != "" {
		display.FillRect(img, image.Rect(x-1, y, x+width+1, y+rowInfoHeight), bg)
		fg = common.RGB(0, 0, 0)
		if r.Fastest && !r.Penalty && !r.Investigating {
			if dx, ok := sweepX(r.lapSweepAt, now, width+2); ok {
				left, right := max(x-1, x-1+dx), min(x+width+1, x-1+dx+12)
				if left < right {
					display.FillRect(img, image.Rect(left, y, right, y+rowInfoHeight), common.RGB(225, 120, 255))
				}
			}
		}
	}
	display.DrawText(img, x, y+3, 1, text, fg)
	if !r.leadAccentAt.IsZero() {
		elapsed := now.Sub(r.leadAccentAt)
		if elapsed >= 0 && elapsed < leadAccentDuration {
			// A moving team-colored accent stays above the row's text and sectors.
			start := int(elapsed*144/leadAccentDuration) - 16
			left, right := max(2, start), min(128, start+16)
			if left < right {
				display.FillRect(img, image.Rect(left, y, right, y+2), teamColor)
			}
		}
	}
	if r.Retired {
		return
	}
	for i, s := range r.Sectors {
		x := i * 43
		drawMiniSectors(img, x, y+11, 42, s.Segments)
		col := common.RGB(45, 45, 45)
		switch {
		case s.Purple:
			col = common.RGB(148, 0, 211)
		case s.Green:
			col = common.RGB(0, 180, 0)
		case s.Value != "":
			col = common.RGB(180, 160, 0)
		}
		display.FillRect(img, image.Rect(x, y+14, x+42, y+16), col)
		if s.Purple {
			if dx, ok := sectorSweepX(r.sectorSweepAt[i], now); ok {
				left, right := max(x, x+dx), min(x+42, x+dx+18)
				if left < right {
					display.FillRect(img, image.Rect(left, y+11, right, y+16), common.RGB(225, 120, 255))
				}
			}
		}
	}
}

func drawMiniSectors(img draw.Image, x, y, width int, segments []MiniSector) {
	if len(segments) == 0 {
		display.FillRect(img, image.Rect(x, y, x+width, y+2), common.RGB(45, 45, 45))
		return
	}
	gapCount := min(len(segments)-1, width-1)
	available := width - gapCount
	base, extra := available/len(segments), available%len(segments)
	cursor := x
	for i, segment := range segments {
		segmentWidth := base
		if i < extra {
			segmentWidth++
		}
		display.FillRect(img, image.Rect(cursor, y, cursor+segmentWidth, y+2), miniSectorColor(segment.Status))
		cursor += segmentWidth
		if i < gapCount {
			cursor++
		}
	}
}

func miniSectorColor(status int) color.RGBA {
	switch status {
	case 2048:
		return common.RGB(180, 160, 0)
	case 2049:
		return common.RGB(0, 180, 0)
	case 2051:
		return common.RGB(148, 0, 211)
	default:
		return common.RGB(45, 45, 45)
	}
}

// displayedRowTime keeps a leader gap as the fallback when F1MV has not
// supplied an interval yet (common for the final classified driver).
func displayedRowTime(r Row, interval bool) string {
	if r.GapRow && interval && r.Interval != "" {
		return r.Interval
	}
	return r.Time
}
