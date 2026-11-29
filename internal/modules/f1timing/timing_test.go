package f1timing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"pitwall/internal/display"
	"pitwall/internal/modules/common"
	"testing"
	"time"
)

func fixture(t *testing.T) map[string]any {
	t.Helper()
	var raw map[string]any
	err := json.Unmarshal([]byte(`{"SessionInfo":{"Key":1,"Name":"Race","Type":"Race","Meeting":{"Circuit":{"ShortName":"Monza"}}},"LapCount":{"CurrentLap":4,"TotalLaps":53},"TrackStatus":{"Status":"4"},"ExtrapolatedClock":{"Remaining":"00:20:00","Extrapolating":true,"Utc":"2026-09-26T12:00:00Z"},"DriverList":{"1":{"Tla":"VER","TeamColour":"3671C6"},"16":{"Tla":"LEC","TeamColour":"E8002D"}},"TimingData":{"Lines":{"1":{"Line":1,"LastLapTime":{"Value":"1:22.000","OverallFastest":true},"Sectors":[{"Value":"20.0","OverallFastest":true}]},"16":{"Line":2,"GapToLeader":"+1.2","MVStatus":{"InPit":true}}}},"RaceControlMessages":{"Messages":[{"SubCategory":"IncidentUnderInvestigation","Message":"CAR 16 - INVESTIGATION"},{"Message":"SAFETY CAR IN THIS LAP"}]}}`), &raw)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func TestNormalizeLatchesSessionResetAndClock(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	s := timing.normalize(raw)
	if len(s.Rows) != 2 || s.Rows[0].TLA != "VER" || !s.Rows[0].Fastest || !s.Rows[1].Investigating || s.Rows[1].Time != "IN PIT" || s.Track != "SC_ENDING" || s.Clock != "00:20:00" {
		t.Fatalf("wrong state: %+v %+v", s, s.Rows)
	}
	object(object(object(raw["TimingData"])["Lines"])["1"])["LastLapTime"] = map[string]any{"Value": "1:23.000"}
	msgs := object(raw["RaceControlMessages"])
	msgs["Messages"] = append(values(msgs["Messages"]), map[string]any{"Message": "CAR 16 - 5 SECOND PENALTY"})
	s = timing.normalize(raw)
	if !s.Rows[0].Fastest || !s.Rows[1].Penalty || s.Rows[1].Investigating {
		t.Fatal("latches lost")
	}
	object(raw["SessionInfo"])["Key"] = 2
	raw["RaceControlMessages"] = nil
	s = timing.normalize(raw)
	if s.Rows[0].Fastest || s.Rows[1].Penalty {
		t.Fatal("previous session latches retained")
	}
	raw["ExtrapolatedClock"] = map[string]any{"Remaining": "10:00", "Extrapolating": false}
	s = timing.normalize(raw)
	if s.Clock != "10:00" {
		t.Fatal("clock was not copied directly from F1MV")
	}
}

func TestPitStatesUseUnambiguousLabels(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	lines := object(object(raw["TimingData"])["Lines"])
	lec := object(lines["16"])
	if got := timing.normalize(raw).Rows[1].Time; got != "IN PIT" {
		t.Fatalf("in-pit label = %q, want IN PIT", got)
	}
	lec["MVStatus"] = map[string]any{"PitOut": true}
	if got := timing.normalize(raw).Rows[1].Time; got != "PIT OUT" {
		t.Fatalf("pit-out label = %q, want PIT OUT", got)
	}
}

func TestPracticeClockTicksOnlyWhenF1MVExtrapolates(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	info := object(raw["SessionInfo"])
	info["Name"], info["Type"] = "Practice 1", "Practice"
	object(raw["LapCount"])["TotalLaps"] = 0
	object(raw["TrackStatus"])["Status"] = "1"
	start := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	s := timing.normalize(raw)
	s.ClockAt = start
	s.ClockRunning = true
	if got := sessionLabel(s, start.Add(2*time.Second)); got != "00:19:58" {
		t.Fatalf("running practice clock = %q, want 00:19:58", got)
	}
	s.ClockRunning = false
	if got := sessionLabel(s, start.Add(2*time.Minute)); got != "00:20:00" {
		t.Fatalf("paused practice clock = %q, want source value", got)
	}
}

func TestTimedSessionsPreferF1MVClockOverLapCount(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	info := object(raw["SessionInfo"])
	info["Type"] = "Qualifying"
	object(raw["LapCount"])["TotalLaps"] = 99 // must not hide the session clock
	s := timing.normalize(raw)
	if got := sessionLabel(s, s.ClockAt); got != "00:20:00" {
		t.Fatalf("qualifying header = %q, want F1MV clock", got)
	}
	s.Type = "Race"
	if got := sessionLabel(s, s.ClockAt); got != "LAP 4 / 99" {
		t.Fatalf("race header = %q, want lap count", got)
	}
}

func TestQualifyingKnockoutAndRaceGapModes(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	lines := object(object(raw["TimingData"])["Lines"])
	lec := object(lines["16"])
	lec["MVStatus"] = map[string]any{"KnockedOut": true}
	object(raw["SessionInfo"])["Type"] = "Qualifying"
	s := timing.normalize(raw)
	if !s.Rows[1].KnockedOut || s.Rows[1].Time != "KO" {
		t.Fatalf("qualifying knockout = %+v, want dark KO row", s.Rows[1])
	}

	object(raw["SessionInfo"])["Type"] = "Race"
	lec["MVStatus"] = map[string]any{}
	lec["GapToLeader"] = "+8.400"
	lec["IntervalToPositionAhead"] = map[string]any{"Value": "+1.200"}
	lec["OvertakeAvailable"] = true
	s = timing.normalize(raw)
	if !s.Rows[1].GapRow || s.Rows[1].Leader != "+8.400" || s.Rows[1].Interval != "+1.200" || !s.Rows[1].Overtake {
		t.Fatalf("race gap state = %+v", s.Rows[1])
	}
	start := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	s.GapCycleStarted = start
	if showInterval(s, start.Add(9*time.Second), 10) || !showInterval(s, start.Add(10*time.Second), 10) || showInterval(s, start.Add(20*time.Second), 10) {
		t.Fatal("leader/interval cadence did not alternate every 10 seconds")
	}
	if got := displayedRowTime(s.Rows[1], showInterval(s, start.Add(9*time.Second), 10)); got != "+8.400" {
		t.Fatalf("leader display = %q, want +8.400", got)
	}
	if got := displayedRowTime(s.Rows[1], showInterval(s, start.Add(10*time.Second), 10)); got != "+1.200" {
		t.Fatalf("interval display = %q, want +1.200", got)
	}
	if timingModeLabel(s, false) != "LEADER" || timingModeLabel(s, true) != "INTERVAL" {
		t.Fatal("leader/interval header labels are wrong")
	}
	s.Rows[1].Interval = ""
	if got := displayedRowTime(s.Rows[1], true); got != "+8.400" {
		t.Fatalf("missing interval fallback = %q, want +8.400", got)
	}
	s.Type = "Qualifying"
	if timingModeLabel(s, false) != "" {
		t.Fatal("non-race session must not show a race-gap header")
	}
}

func TestQualifyingCuts22CarFieldFrom22To16To10(t *testing.T) {
	for _, session := range []State{{Type: "Qualifying", Session: "QUALIFYING"}, {Type: "Qualifying", Session: "SPRINT QUALIFYING"}, {Type: "Sprint Shootout", Session: "SPRINT SHOOTOUT"}} {
		s := session
		for pos := 1; pos <= 22; pos++ {
			s.Rows = append(s.Rows, Row{Position: pos})
		}
		if got := len(visibleTimingRows(&s)); got != 22 {
			t.Fatalf("%s Q1 has %d cars, want 22", s.Session, got)
		}
		if got := qualifyingStageLabel(&s, 22); got != "Q1" && got != "SQ1" {
			t.Fatalf("first segment label = %q", got)
		}
		s.Rows[21].KnockedOut = true // an isolated KO is not a complete cut
		if got := len(visibleTimingRows(&s)); got != 22 {
			t.Fatalf("%s early KO hid cars: %d", s.Session, got)
		}
		for pos := 17; pos <= 22; pos++ {
			s.Rows[pos-1].KnockedOut = true
		}
		rows := visibleTimingRows(&s)
		if len(rows) != 16 || rows[len(rows)-1].Position != 16 {
			t.Fatalf("%s Q2 tower = %d cars, last position %d", s.Session, len(rows), rows[len(rows)-1].Position)
		}
		s.SessionStatus, s.Track, s.Clock = "Started", "GREEN", "00:00:00"
		s.QualStage = 1
		if got := qualifyingBreakStage(&s, time.Now()); got != 1 {
			t.Fatalf("%s Q1 break stage = %d", s.Session, got)
		}
		s.Clock = "00:15:00"
		if got := qualifyingBreakStage(&s, time.Now()); got != 0 {
			t.Fatalf("%s active Q2 showed intermission: %d", s.Session, got)
		}
		s.Clock = "00:00:00"
		s.Track = "RED"
		if got := qualifyingBreakStage(&s, time.Now()); got != 0 {
			t.Fatalf("%s red flag showed intermission: %d", s.Session, got)
		}
		s.Track = "GREEN"
		s.QualStage = 2
		if got := qualifyingStageLabel(&s, len(rows)); got != "Q2" && got != "SQ2" {
			t.Fatalf("second segment label = %q", got)
		}
		for pos := 11; pos <= 16; pos++ {
			s.Rows[pos-1].KnockedOut = true
		}
		rows = visibleTimingRows(&s)
		if len(rows) != 10 || rows[len(rows)-1].Position != 10 {
			t.Fatalf("%s Q3 tower = %d cars, last position %d", s.Session, len(rows), rows[len(rows)-1].Position)
		}
		if got := qualifyingBreakStage(&s, time.Now()); got != 2 {
			t.Fatalf("%s Q2 break stage = %d", s.Session, got)
		}
		s.QualStage = 3
		for i := range s.Rows {
			s.Rows[i].KnockedOut = false
		}
		if got := len(visibleTimingRows(&s)); got != 10 {
			t.Fatalf("%s Q3 without knockout flags has %d cars", s.Session, got)
		}
		if got := qualifyingStageLabel(&s, len(rows)); got != "Q3" && got != "SQ3" {
			t.Fatalf("third segment label = %q", got)
		}
		s.Type = "Practice"
		s.Session = "PRACTICE 1"
		if got := len(visibleTimingRows(&s)); got != 22 {
			t.Fatalf("practice tower lost cars: %d", got)
		}
	}
}

func TestQualifyingStageSurvivesRedFlagAndTracksSegments(t *testing.T) {
	base := time.Date(2026, 10, 31, 21, 0, 0, 0, time.UTC)
	series := []any{
		map[string]any{"Utc": base.Add(1 * time.Minute).Format(time.RFC3339), "SessionStatus": "Started"},
		map[string]any{"Utc": base.Add(5 * time.Minute).Format(time.RFC3339), "SessionStatus": "Aborted"},
		map[string]any{"Utc": base.Add(10 * time.Minute).Format(time.RFC3339), "SessionStatus": "Started"},
		map[string]any{"Utc": base.Add(25 * time.Minute).Format(time.RFC3339), "SessionStatus": "Finished"},
		map[string]any{"Utc": base.Add(33 * time.Minute).Format(time.RFC3339), "SessionStatus": "Started"},
		map[string]any{"Utc": base.Add(48 * time.Minute).Format(time.RFC3339), "SessionStatus": "Finished"},
		map[string]any{"Utc": base.Add(55 * time.Minute).Format(time.RFC3339), "SessionStatus": "Started"},
		map[string]any{"Utc": base.Add(67 * time.Minute).Format(time.RFC3339), "SessionStatus": "Finished"},
	}
	data := map[string]any{"StatusSeries": series}
	for _, test := range []struct {
		minute int
		status string
		want   int
	}{
		{10, "Started", 1}, {25, "Finished", 1}, {32, "Inactive", 2},
		{33, "Started", 2}, {48, "Finished", 2}, {54, "Inactive", 3},
		{55, "Started", 3}, {67, "Finished", 3},
	} {
		if got := qualifyingStage(data, test.status, base.Add(time.Duration(test.minute)*time.Minute)); got != test.want {
			t.Fatalf("minute %d status %s: stage %d, want %d", test.minute, test.status, got, test.want)
		}
	}
}

func TestQualifyingBreakTakesPriorityOverFinalAndBeforeScreens(t *testing.T) {
	now := time.Date(2026, 10, 31, 21, 25, 0, 0, time.UTC)
	m, _ := New(nil)
	timing := m.(*Timing)
	s := &State{SessionKey: "qual", Session: "QUALIFYING", Type: "Qualifying", Circuit: "INTERLAGOS", SessionStatus: "Finished", Track: "CHECKERED", QualStage: 1, Clock: "00:00:00"}
	for pos := 1; pos <= 22; pos++ {
		s.Rows = append(s.Rows, Row{Position: pos, TLA: "CAR", Color: common.RGB(80, 90, 100), KnockedOut: pos >= 17})
	}
	timing.state = s
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(img, now)
	want := image.NewRGBA(img.Bounds())
	drawQualifyingBreakAt(want, s, 1, now, 0)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("Q1 finished did not show eliminated drivers")
	}
	s.SessionStatus, s.QualStage = "Inactive", 2
	timing.Render(img, now.Add(time.Second))
	want = image.NewRGBA(img.Bounds())
	drawQualifyingBreakAt(want, s, 1, now.Add(time.Second), time.Second)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("Q2 inactive did not retain Q1 eliminated drivers")
	}
}

func TestQ3PodiumHandsOffToLoopingFullGrid(t *testing.T) {
	now := time.Date(2026, 11, 7, 15, 0, 0, 0, time.UTC)
	m, _ := New(nil)
	timing := m.(*Timing)
	s := &State{SessionKey: "qual-final", Session: "QUALIFYING", Type: "Qualifying", Circuit: "INTERLAGOS", SessionStatus: "Finished", Track: "CHECKERED", QualStage: 3}
	for pos := 1; pos <= 22; pos++ {
		s.Rows = append(s.Rows, Row{Position: pos, TLA: "CAR", Color: common.RGB(20, 100, 180)})
	}
	timing.state = s
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(img, now)
	want := image.NewRGBA(img.Bounds())
	drawSessionFinished(want, s, now)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("Q3 finish should start with the top three")
	}
	startGrid := now.Add(qualifyingPodiumFor)
	timing.Render(img, startGrid)
	want = image.NewRGBA(img.Bounds())
	drawProvisionalGrid(want, s, startGrid, 0)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("Q3 finish did not hand off to provisional grid")
	}
	const maxScroll = 84 // 11 compact staggered pairs, clipped to 136 px
	travel := time.Duration(maxScroll) * time.Second / gridScrollSpeed
	if gridScrollOffset(gridStartHoldFor-time.Millisecond, maxScroll) != 0 {
		t.Fatal("grid did not hold on P1 at the start")
	}
	if gridScrollOffset(gridStartHoldFor+travel, maxScroll) != maxScroll || gridScrollOffset(gridCycleDuration(maxScroll)-time.Millisecond, maxScroll) != maxScroll {
		t.Fatal("grid did not pause on the final P21/P22 pair")
	}
	if gridScrollOffset(gridCycleDuration(maxScroll), maxScroll) != 0 {
		t.Fatal("grid did not restart from pole after five-second pause")
	}
	endFrame := image.NewRGBA(img.Bounds())
	drawProvisionalGrid(endFrame, s, startGrid.Add(gridStartHoldFor+travel), gridStartHoldFor+travel)
	if got := endFrame.RGBAAt(70, 164); got != s.Rows[21].Color {
		t.Fatalf("P22 grid slot missing at end of scroll: %v", got)
	}
}

func TestPreRaceGridAndMapBecomeFormationGrid(t *testing.T) {
	now := time.Date(2026, 11, 7, 15, 0, 0, 0, time.UTC)
	m, _ := New(nil)
	timing := m.(*Timing)
	s := &State{SessionKey: "race", Session: "RACE", Type: "Race", Circuit: "INTERLAGOS", Venue: "SAO PAULO", SessionStatus: "Inactive", StartAt: now.Add(time.Hour), AirTemp: "25.0", TrackTemp: "38.0"}
	for pos := 1; pos <= 22; pos++ {
		s.GridRows = append(s.GridRows, Row{Position: pos, TLA: "CAR", Color: common.RGB(20, 100, 180)})
	}
	timing.state = s
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(img, now)
	want := image.NewRGBA(img.Bounds())
	drawPreRaceStartingGrid(want, s, now, 0)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("pre-race should begin with the starting grid")
	}
	mapAt := now.Add(preRaceGridFor)
	timing.Render(img, mapAt)
	want = image.NewRGBA(img.Bounds())
	drawSessionBeforeMap(want, s, mapAt, trackMapForCircuit(s.Circuit))
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("pre-race should switch from the grid to the circuit map")
	}
	gridAgain := mapAt.Add(preRaceMapFor)
	timing.Render(img, gridAgain)
	want = image.NewRGBA(img.Bounds())
	drawPreRaceStartingGrid(want, s, gridAgain, 0)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("pre-race should return to the starting grid")
	}
	gridAt := s.StartAt
	timing.Render(img, gridAt)
	want = image.NewRGBA(img.Bounds())
	drawFormationGridScreen(want, s, gridAt, 0)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("scheduled formation lap did not replace countdown with embedded grid")
	}
	if bytes.Equal(img.Pix, image.NewRGBA(img.Bounds()).Pix) {
		t.Fatal("formation screen is empty")
	}
	end := gridAt.Add(gridStartHoldFor + time.Duration(gridMaxScrollForViewport(s.GridRows, 112))*time.Second/gridScrollSpeed)
	timing.Render(img, end)
	want = image.NewRGBA(img.Bounds())
	drawFormationGridScreen(want, s, end, end.Sub(gridAt))
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("embedded grid did not scroll to the final row")
	}

	s.GridRows = nil
	timing.Render(img, end.Add(time.Second))
	want = image.NewRGBA(img.Bounds())
	drawFormationGridScreen(want, s, end.Add(time.Second), end.Add(time.Second).Sub(gridAt))
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("missing grid should show updating state in formation card")
	}
}

func TestPracticeAndPreQ1UseCircuitMap(t *testing.T) {
	now := time.Date(2026, 11, 7, 15, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, session, sessionType string
		qualStage                  int
	}{
		{"fp1", "PRACTICE 1", "Practice", 0},
		{"fp2", "PRACTICE 2", "Practice", 0},
		{"fp3", "PRACTICE 3", "Practice", 0},
		{"before-q1", "QUALIFYING", "Qualifying", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := New(nil)
			timing := m.(*Timing)
			s := &State{SessionKey: tc.name, Session: tc.session, Type: tc.sessionType, Circuit: "INTERLAGOS", SessionStatus: "Inactive", QualStage: tc.qualStage, StartAt: now.Add(time.Hour)}
			timing.state = s
			img := image.NewRGBA(image.Rect(0, 0, 128, 192))
			timing.Render(img, now)
			want := image.NewRGBA(img.Bounds())
			drawSessionBeforeMap(want, s, now, trackMapForCircuit(s.Circuit))
			if !bytes.Equal(img.Pix, want.Pix) {
				t.Fatal("pre-start session did not show its circuit map")
			}
		})
	}
}

func TestPrestartMapFallsBackWhenArtworkIsMissing(t *testing.T) {
	now := time.Date(2026, 11, 7, 15, 0, 0, 0, time.UTC)
	m, _ := New(nil)
	timing := m.(*Timing)
	s := &State{SessionKey: "new-circuit", Session: "PRACTICE 1", Type: "Practice", Circuit: "NEW CIRCUIT", SessionStatus: "Inactive", StartAt: now.Add(time.Hour)}
	timing.state = s
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(img, now)
	want := image.NewRGBA(img.Bounds())
	drawSessionBefore(want, s, now)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("missing artwork did not fall back to the countdown screen")
	}
}

func TestQualifyingBreakKeepsEliminatedDrivers(t *testing.T) {
	now := time.Date(2026, 11, 7, 15, 0, 0, 0, time.UTC)
	m, _ := New(nil)
	timing := m.(*Timing)
	s := &State{SessionKey: "qual", Session: "QUALIFYING", Type: "Qualifying", Circuit: "INTERLAGOS", SessionStatus: "Inactive", QualStage: 2, StartAt: now.Add(time.Hour)}
	for pos := 1; pos <= 22; pos++ {
		s.Rows = append(s.Rows, Row{Position: pos, TLA: fmt.Sprintf("%03d", pos), Color: common.RGB(20, 100, 180)})
	}
	timing.state = s
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(img, now)
	want := image.NewRGBA(img.Bounds())
	drawQualifyingBreakAt(want, s, 1, now, 0)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("Q1 break lost its eliminated-driver screen")
	}
}

func TestRaceGridSeparatesPitLaneStarter(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	info := object(raw["SessionInfo"])
	info["StartDate"] = "2026-11-01T14:00:00"
	info["GmtOffset"] = "-06:00:00"
	raw["SessionStatus"] = map[string]any{"Status": "Inactive"}
	raw["Heartbeat"] = map[string]any{"Utc": "2026-11-01T20:03:02Z"}
	drivers := map[string]any{}
	lines := map[string]any{}
	for pos := 1; pos <= 22; pos++ {
		num := fmt.Sprint(pos)
		if pos == 22 {
			num = "30"
		}
		drivers[num] = map[string]any{"Tla": "CAR", "TeamColour": "335577"}
		lines[num] = map[string]any{"Line": pos}
	}
	drivers["30"] = map[string]any{"Tla": "LAW", "TeamColour": "335577"}
	lines["30"] = map[string]any{"Line": 22, "MVStatus": map[string]any{"InPit": true}}
	raw["DriverList"] = drivers
	raw["TimingData"] = map[string]any{"Lines": lines}
	s := timing.normalize(raw)
	if len(s.GridRows) != 22 || !s.GridRows[21].PitLaneStart || s.GridRows[21].Number != "30" || s.GridRows[0].PitLaneStart {
		t.Fatalf("pit-lane starter missing from complete race grid: %+v", s.GridRows)
	}
	if got := gridMaxScroll(s.GridRows); got <= gridMaxScroll(s.GridRows[:21]) {
		t.Fatalf("grid does not extend to pit-lane section: %d", got)
	}
	end := gridStartHoldFor + time.Duration(gridMaxScrollForViewport(s.GridRows, 112))*time.Second/gridScrollSpeed
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	drawFormationGridScreen(img, s, time.Now(), end)
	if got := img.RGBAAt(18, 140); got != s.GridRows[21].Color {
		t.Fatalf("pit-lane car missing at end of embedded scroll: %v", got)
	}
}

func TestFormationProgressTracksLastOnGridCar(t *testing.T) {
	s := &State{Type: "Race", GridRows: []Row{
		{Number: "1", Position: 20, TLA: "VER", Color: common.RGB(20, 90, 180)},
		{Number: "30", Position: 21, TLA: "LAW", Color: common.RGB(80, 120, 180)},
		{Number: "16", Position: 22, TLA: "LEC", PitLaneStart: true},
	}}
	s.Rows = []Row{
		{Number: "30", Sectors: [3]Sector{
			{Segments: []MiniSector{{Status: 2064}, {Status: 2048}, {Status: 0}}},
			{Segments: []MiniSector{{Status: 0}}},
		}},
		{Number: "16", Sectors: [3]Sector{{Segments: []MiniSector{{Status: 2048}, {Status: 2048}, {Status: 2048}, {Status: 2048}}}}},
	}
	last, completed, total, ok := formationLapProgress(s)
	if !ok || last.Number != "30" || completed != 2 || total != 4 {
		t.Fatalf("last grid car progress = %s %d/%d available=%v", last.Number, completed, total, ok)
	}
	s.Rows[0].Sectors = [3]Sector{}
	if _, _, _, ok := formationLapProgress(s); ok {
		t.Fatal("missing mini-sector data should hide progress bar")
	}
}

func TestRaceCanUseSameMeetingsFinishedQualifyingGrid(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	info := object(raw["SessionInfo"])
	meeting := object(info["Meeting"])
	meeting["Key"] = 1299
	info["Type"], info["Name"] = "Qualifying", "Qualifying"
	raw["SessionStatus"] = map[string]any{"Status": "Finished"}
	raw["SessionData"] = map[string]any{"StatusSeries": []any{
		map[string]any{"Utc": "2026-09-26T11:00:00Z", "SessionStatus": "Finished"},
		map[string]any{"Utc": "2026-09-26T11:20:00Z", "SessionStatus": "Finished"},
		map[string]any{"Utc": "2026-09-26T11:40:00Z", "SessionStatus": "Finished"},
	}}
	drivers := object(raw["DriverList"])
	lines := object(object(raw["TimingData"])["Lines"])
	for pos := 1; pos <= 22; pos++ {
		num := fmt.Sprint(pos)
		drivers[num] = map[string]any{"Tla": "CAR", "TeamColour": "335577"}
		lines[num] = map[string]any{"Line": pos}
	}
	if s := timing.normalize(raw); s.QualStage != 3 || len(timing.qualifiedGrid) != 22 {
		t.Fatalf("completed qualifying order not cached: stage %d grid %d", s.QualStage, len(timing.qualifiedGrid))
	}
	info["Key"], info["Type"], info["Name"] = 2, "Race", "Race"
	raw["SessionStatus"] = map[string]any{"Status": "Inactive"}
	object(raw["TimingData"])["Lines"] = map[string]any{}
	if s := timing.normalize(raw); len(s.GridRows) != 22 || s.GridRows[0].Position != 1 {
		t.Fatalf("race lost same-meeting qualifying grid: %d rows", len(s.GridRows))
	}
	meeting["Key"] = 1300
	if s := timing.normalize(raw); len(s.GridRows) != 0 {
		t.Fatalf("grid carried into a different meeting: %d rows", len(s.GridRows))
	}
}

func TestNormalizeClockKeepsAnchorForUnchangedPolls(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	first := timing.normalize(raw)
	second := timing.normalize(raw)
	if first.ClockAt != second.ClockAt {
		t.Fatal("unchanged clock poll reset the local countdown anchor")
	}
}

func TestFinishedSessionUsesCheckeredFlag(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	raw["SessionStatus"] = map[string]any{"Status": "Finalised"}
	if s := timing.normalize(raw); s.Track != "CHECKERED" {
		t.Fatalf("finished session flag = %q, want CHECKERED", s.Track)
	}
}

func TestSessionPresentationLifecycle(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	state := &State{SessionKey: "practice-1", SessionStatus: "Started"}
	starting, finished := timing.sessionPresentation(state, now)
	if !starting || finished {
		t.Fatalf("started session presentation = starting:%v finished:%v", starting, finished)
	}
	starting, finished = timing.sessionPresentation(state, now.Add(sessionStartFor))
	if starting || finished {
		t.Fatalf("intro did not expire: starting:%v finished:%v", starting, finished)
	}
	state.SessionStatus = "Finalised"
	starting, finished = timing.sessionPresentation(state, now.Add(10*time.Second))
	if starting || !finished {
		t.Fatalf("final session presentation = starting:%v finished:%v", starting, finished)
	}
	state.SessionKey, state.SessionStatus = "sprint", "Started"
	starting, finished = timing.sessionPresentation(state, now.Add(20*time.Second))
	if !starting || finished {
		t.Fatalf("new session did not receive intro: starting:%v finished:%v", starting, finished)
	}
}

func TestSessionResultLabelsCoverAllSessionKinds(t *testing.T) {
	tests := []struct {
		name  string
		state State
		want  string
	}{
		{"practice", State{Type: "Practice", Session: "PRACTICE 1"}, "FASTEST"},
		{"qualifying", State{Type: "Qualifying", Session: "QUALIFYING"}, "POLE"},
		{"sprint qualifying", State{Type: "Qualifying", Session: "SPRINT SHOOTOUT"}, "POLE"},
		{"sprint", State{Type: "Sprint", Session: "SPRINT"}, "WINNER"},
		{"race", State{Type: "Race", Session: "RACE"}, "WINNER"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sessionResultLabel(&test.state); got != test.want {
				t.Fatalf("session label = %q, want %q", got, test.want)
			}
		})
	}
}

func TestPreSessionUsesTrackLocalTimeAndOptionalWeather(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	info := object(raw["SessionInfo"])
	info["StartDate"] = "2026-11-06T12:30:00"
	info["GmtOffset"] = "-03:00:00"
	meeting := object(info["Meeting"])
	meeting["Location"] = "São Paulo"
	meeting["Country"] = map[string]any{"Name": "Brazil"}
	raw["SessionStatus"] = map[string]any{"Status": "Inactive"}
	raw["WeatherData"] = map[string]any{"AirTemp": "24.1", "TrackTemp": "49.0", "Humidity": "74.6", "Rainfall": "0"}
	s := timing.normalize(raw)
	if !sessionAwaitingStart(s) || !s.StartAt.Equal(time.Date(2026, 11, 6, 15, 30, 0, 0, time.UTC)) {
		t.Fatalf("pre-session or track-local start wrong: %+v", s)
	}
	if s.Venue != "SÃO PAULO" || s.Country != "BRAZIL" || s.AirTemp != "24.1" || s.TrackTemp != "49.0" || s.Humidity != "74.6" {
		t.Fatalf("venue/weather metadata missing: %+v", s)
	}
	if got := beforeCountdown(s.StartAt, s.StartAt.Add(-90*time.Minute)); got != "01:30:00" {
		t.Fatalf("countdown = %q", got)
	}
	raw["WeatherData"] = nil
	if next := timing.normalize(raw); next.AirTemp != "" || next.TrackTemp != "" {
		t.Fatal("missing weather should leave optional panel empty")
	}
	raw["SessionStatus"] = map[string]any{"Status": "Started"}
	if sessionAwaitingStart(timing.normalize(raw)) {
		t.Fatal("start screen should replace before screen")
	}
}

func TestMajorFlagsShowOneBriefPopup(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	start := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	if timing.shouldShowFlagPopup("GREEN", start) {
		t.Fatal("green flag must stay in the compact bar")
	}
	if !timing.shouldShowFlagPopup("SC", start) {
		t.Fatal("safety car should open a popup")
	}
	if timing.shouldShowFlagPopup("SC", start.Add(flagPopupFor)) {
		t.Fatal("safety car popup did not expire")
	}
	if !timing.shouldShowFlagPopup("RED", start.Add(flagPopupFor)) {
		t.Fatal("red flag should open a new popup")
	}
}

func TestRedFlagContextFindsIncidentCarsAndRestartTime(t *testing.T) {
	messages := []any{
		map[string]any{"Message": "CAR 16 AND CAR 55 STOPPED ON TRACK"},
		map[string]any{"Message": "RED FLAG"},
	}
	cars := redFlagCars(messages)
	if len(cars) != 2 || cars[0] != "16" || cars[1] != "55" {
		t.Fatalf("red-flag cars = %#v, want [16 55]", cars)
	}
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	messages = append(messages, map[string]any{
		"Utc":     "2026-10-02T12:01:00Z",
		"Message": "THE RACE WILL RESUME AT 12:15 UTC",
	})
	restart, ok := announcedRestart(messages, now, "+02:00:00")
	if !ok || !restart.Equal(time.Date(2026, 10, 2, 12, 15, 0, 0, time.UTC)) {
		t.Fatalf("restart = %v, %v; want 12:15 UTC", restart, ok)
	}
	if got := restartCountdown(restart, now); got != "15:00" {
		t.Fatalf("countdown = %q, want 15:00", got)
	}
}

func TestOldQualifyingResumeDoesNotBecomeTomorrowRestart(t *testing.T) {
	messages := []any{map[string]any{
		"Utc":         "2026-10-31T21:10:48",
		"SubCategory": "SessionResume",
		"Message":     "Q1 WILL RESUME AT 15:14",
	}}
	if at, ok := announcedRestart(messages, time.Date(2026, 10, 31, 21, 12, 0, 0, time.UTC), "-06:00:00"); !ok || !at.Equal(time.Date(2026, 10, 31, 21, 14, 0, 0, time.UTC)) {
		t.Fatalf("Q1 announced restart = %v, %v", at, ok)
	}
	if at, ok := announcedRestart(messages, time.Date(2026, 10, 31, 21, 39, 0, 0, time.UTC), "-06:00:00"); ok {
		t.Fatalf("old Q1 restart moved to tomorrow: %v", at)
	}
}

func TestRedFlagIgnoresUnrelatedCarNotices(t *testing.T) {
	messages := []any{
		map[string]any{"Utc": "2026-11-06T15:37:44", "Message": "CAR 25 TIME DELETED - TRACK LIMITS"},
		map[string]any{"Utc": "2026-11-06T15:41:23", "Message": "CAR 18 TIME DELETED - TRACK LIMITS"},
		map[string]any{"Utc": "2026-11-06T15:42:08", "Message": "RED FLAG"},
	}
	if got := redFlagCars(messages); len(got) != 0 {
		t.Fatalf("unrelated notices identified as incident: %v", got)
	}
	messages = append(messages[:2], map[string]any{"Utc": "2026-11-06T15:42:00", "Message": "CAR 3 STOPPED ON TRACK"}, messages[2])
	if got := redFlagCars(messages); len(got) != 1 || got[0] != "3" {
		t.Fatalf("incident cars = %v, want [3]", got)
	}
}

func TestRedFlagPanelAndRestartTransition(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	if !timing.shouldShowFlagPopup("RED", now) {
		t.Fatal("red flag must begin with the event alert")
	}
	if timing.shouldShowFlagPopup("GREEN", now.Add(flagPopupFor)) {
		t.Fatal("green flag must not use a popup")
	}
	if !timing.restartUntil.IsZero() {
		t.Fatal("track colour alone must not start a red-flag restart animation")
	}
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	drawRedFlagScreen(img, &State{RedCars: []string{"16"}, RestartAt: now.Add(2 * time.Minute)}, now)
	if got := img.RGBAAt(0, 0); got.R < 100 || got.G != 0 {
		t.Fatalf("red-flag banner pixel = %v", got)
	}
	drawRestartAnimation(img, &State{Circuit: "MONZA", Session: "RACE"}, now)
	if got := img.RGBAAt(0, 0); got.G == 0 {
		t.Fatalf("restart animation background = %v, want green", got)
	}
}

func TestResumedSessionShowsRestartInsteadOfSessionStart(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	timing.state = &State{SessionKey: "practice", SessionStatus: "Aborted", Track: "YELLOW", RedFlagActive: true, RestartAt: now}
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(img, now)
	timing.state.SessionStatus = "Started"
	timing.state.RedFlagActive = false
	timing.Render(img, now.Add(time.Second))
	want := image.NewRGBA(img.Bounds())
	drawRestartAnimation(want, timing.state, now.Add(time.Second))
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("resumed session did not render restart animation")
	}
	if !timing.sessionStartUntil.IsZero() {
		t.Fatal("restart must not start the new-session intro")
	}
	timing.Render(img, now.Add(restartFor+2*time.Second))
	if !timing.sessionStartUntil.IsZero() {
		t.Fatal("new-session intro must not appear after restart animation")
	}
}

func TestQualifyingRedRestartWinsOverSegmentStart(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	now := time.Date(2026, 10, 31, 21, 14, 1, 0, time.UTC)
	s := &State{SessionKey: "qual", Session: "QUALIFYING", Type: "Qualifying", QualStage: 1, SessionStatus: "Started", Track: "GREEN", TrackTime: now, RestartAt: now.Add(-time.Second)}
	timing.state = s
	img := image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(img, now)
	want := image.NewRGBA(img.Bounds())
	drawRestartAnimation(want, s, now)
	if !bytes.Equal(img.Pix, want.Pix) {
		t.Fatal("Q1 red restart displayed session start instead of restart")
	}
	if !timing.sessionStartUntil.IsZero() {
		t.Fatal("red restart left a pending session start animation")
	}
}

func TestLateJoinAfterQualifyingRedRestartSkipsSessionStart(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	resume := time.Date(2026, 10, 31, 21, 14, 0, 0, time.UTC)
	now := resume.Add(5 * time.Minute)
	s := &State{SessionKey: "qual", Session: "QUALIFYING", Type: "Qualifying", QualStage: 1, SessionStatus: "Started", Track: "GREEN", TrackTime: now, RestartAt: resume, SegmentStartedAt: resume}
	if !startIsRedResume(s) {
		t.Fatal("red-flag Started event was not identified as a resumption")
	}
	timing.state = s
	timing.Render(image.NewRGBA(image.Rect(0, 0, 128, 192)), now)
	if !timing.sessionStartUntil.IsZero() {
		t.Fatal("late join displayed the session start screen after red restart")
	}
	s.QualStage, s.SegmentStartedAt = 2, resume.Add(19*time.Minute)
	if startIsRedResume(s) {
		t.Fatal("Q2 start was mistaken for the earlier Q1 red restart")
	}
}

func TestRedFlagStaysActiveThroughYellowUntilRaceControlResumption(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	sourceNow := time.Now().UTC()
	raw["ExtrapolatedClock"] = map[string]any{"Remaining": "00:20:00", "Extrapolating": true, "Utc": sourceNow.Format(time.RFC3339)}
	track := object(raw["TrackStatus"])
	track["Status"] = "5"
	messages := []any{
		map[string]any{"Message": "CAR 16 STOPPED"},
		map[string]any{"Message": "RED FLAG"},
	}
	raw["RaceControlMessages"] = map[string]any{"Messages": messages}
	if s := timing.normalize(raw); !s.RedFlagActive || len(s.RedCars) != 1 {
		t.Fatalf("initial red state = %+v", s)
	}
	track["Status"] = "2"
	if s := timing.normalize(raw); !s.RedFlagActive || !s.RestartAt.IsZero() {
		t.Fatalf("yellow without resumption must remain red panel: %+v", s)
	}
	future := sourceNow.Add(15 * time.Minute)
	messages = append(messages, map[string]any{
		"Utc":     sourceNow.Format(time.RFC3339),
		"Message": "RACE WILL RESUME AT " + future.Format("15:04") + " UTC WITH A STANDING START",
	})
	raw["RaceControlMessages"] = map[string]any{"Messages": messages}
	s := timing.normalize(raw)
	if !s.RedFlagActive || s.RestartAt.IsZero() || s.RestartType != "STANDING RESTART" {
		t.Fatalf("resumption announcement state = %+v", s)
	}
	track["Status"] = "1"
	s = timing.normalize(raw)
	if !s.RedFlagActive || s.RestartAt.IsZero() || s.RestartType != "STANDING RESTART" {
		t.Fatalf("early green must remain on red screen: %+v", s)
	}
	raw["RaceControlMessages"] = map[string]any{"Messages": messages[:2]}
	timing.redRestartAt = sourceNow.Add(-3*time.Minute - time.Second)
	timing.redRestartGuardUntil = sourceNow.Add(-time.Second)
	s = timing.normalize(raw)
	if s.RedFlagActive || s.RestartAt.IsZero() || s.RestartType != "STANDING RESTART" {
		t.Fatalf("green after the guard period did not hand off to restart: %+v", s)
	}
}

func TestReplayAfterQ1RestartDoesNotReopenOldRedFlag(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	object(raw["SessionInfo"])["Type"] = "Qualifying"
	object(raw["SessionInfo"])["GmtOffset"] = "-06:00:00"
	object(raw["TrackStatus"])["Status"] = "1"
	raw["SessionStatus"] = map[string]any{"Status": "Started"}
	raw["ExtrapolatedClock"] = map[string]any{"Utc": "2026-10-31T21:24:03Z", "Remaining": "00:06:00", "Extrapolating": true}
	raw["RaceControlMessages"] = map[string]any{"Messages": []any{
		map[string]any{"Utc": "2026-10-31T21:06:54", "Message": "RED FLAG"},
		map[string]any{"Utc": "2026-10-31T21:10:48", "SubCategory": "SessionResume", "Message": "Q1 WILL RESUME AT 15:14"},
		map[string]any{"Utc": "2026-10-31T21:14:00", "SubCategory": "PitExit", "Message": "GREEN LIGHT - PIT EXIT OPEN"},
	}}
	raw["SessionData"] = map[string]any{"StatusSeries": []any{
		map[string]any{"Utc": "2026-10-31T21:00:00.131Z", "SessionStatus": "Started"},
		map[string]any{"Utc": "2026-10-31T21:06:54.117Z", "SessionStatus": "Aborted"},
		map[string]any{"Utc": "2026-10-31T21:14:00.125Z", "SessionStatus": "Started"},
	}}
	if s := timing.normalize(raw); s.RedFlagActive || !s.RestartAt.IsZero() {
		t.Fatalf("late replay reconstructed completed red flag: %+v", s)
	}
	timing.redEventActive = true
	timing.redStartedAt = time.Date(2026, 10, 31, 21, 6, 54, 0, time.UTC)
	timing.redRestartAt = time.Time{} // old announcement is outside the parser window
	if s := timing.normalize(raw); s.RedFlagActive {
		t.Fatalf("latched red flag survived an explicit session restart: %+v", s)
	}
}

func TestExtraFormationLapCalloutDetection(t *testing.T) {
	if !isExtraFormationLap("AN ADDITIONAL FORMATION LAP WILL BE UNDERTAKEN") {
		t.Fatal("additional formation lap was not detected")
	}
	if isExtraFormationLap("FORMATION LAP HAS STARTED") {
		t.Fatal("ordinary formation lap must not trigger the extra-lap callout")
	}
	if got := restartTypeFromMessages([]any{map[string]any{"Message": "RACE WILL RESUME WITH A ROLLING START"}}); got != "ROLLING RESTART" {
		t.Fatalf("restart type = %q", got)
	}
}

func TestRestartLapBaselineWaitsForEveryActiveCar(t *testing.T) {
	rows := []Row{
		{Number: "1", HasLapCount: true, CompletedLaps: 4},
		{Number: "16", HasLapCount: true, CompletedLaps: 4},
	}
	baseline := restartLapBaseline(rows)
	if allCarsPastRestartLine(rows, baseline) {
		t.Fatal("cars have not crossed the line since the restart call")
	}
	rows[0].CompletedLaps++
	if allCarsPastRestartLine(rows, baseline) {
		t.Fatal("the final active car has not crossed the line")
	}
	rows[1].CompletedLaps++
	if !allCarsPastRestartLine(rows, baseline) {
		t.Fatal("all cars crossing the line was not detected")
	}
}

func TestF1MVTimePrefersReplayTimestamp(t *testing.T) {
	fallback := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	want := time.Date(2024, 7, 7, 14, 32, 15, 0, time.UTC)
	if got := f1MVTime("2024-07-07T14:32:15Z", fallback); !got.Equal(want) {
		t.Fatalf("F1MV timestamp = %v, want %v", got, want)
	}
	if got := f1MVTime("invalid", fallback); !got.Equal(fallback) {
		t.Fatalf("invalid timestamp fallback = %v, want %v", got, fallback)
	}
}

func TestReplayHidesFutureRaceControlMessages(t *testing.T) {
	source := time.Date(2026, 8, 23, 13, 33, 0, 0, time.UTC)
	messages := []any{
		map[string]any{"Utc": "2026-08-23T13:22:29", "Message": "RACE WILL RESUME AT 15:33"},
		map[string]any{"Utc": "2026-08-23T13:36:27", "Message": "EXTRA FORMATION LAP"},
	}
	visible := messagesAtOrBefore(messages, source)
	if len(visible) != 1 || text(object(visible[0])["Message"]) != "RACE WILL RESUME AT 15:33" {
		t.Fatalf("replay visibility = %#v", visible)
	}
	visible = messagesAtOrBefore(messages, source.Add(4*time.Minute))
	if len(visible) != 2 {
		t.Fatalf("extra formation lap did not appear at its replay timestamp: %#v", visible)
	}
}

func TestReplayCanStartBetweenRedFlagAndResumption(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	source := time.Date(2026, 8, 23, 13, 22, 55, 0, time.UTC)
	raw["ExtrapolatedClock"] = map[string]any{"Utc": source.Format(time.RFC3339), "Remaining": "01:58:00", "Extrapolating": true}
	object(raw["SessionInfo"])["GmtOffset"] = "02:00:00"
	object(raw["TrackStatus"])["Status"] = "2"
	raw["RaceControlMessages"] = map[string]any{"Messages": []any{
		map[string]any{"Utc": "2026-08-23T13:05:28", "Message": "RED FLAG - RACE SUSPENDED"},
		map[string]any{"Utc": "2026-08-23T13:22:29", "SubCategory": "SessionResume", "Message": "RACE WILL RESUME AT 15:33"},
	}}
	s := timing.normalize(raw)
	got := s.RestartAt.UTC().Format("15:04:05")
	if !s.RedFlagActive || s.RestartAt.IsZero() || got != "13:33:00" {
		t.Fatalf("mid-replay red reconstruction = %+v", s)
	}
}

func TestReplaySeekBackwardsRebuildsTimingState(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	source := time.Date(2026, 8, 23, 13, 5, 28, 0, time.UTC)
	timing.lastSourceTime = source.Add(10 * time.Minute)
	timing.extraFormationLap = true
	timing.redEventActive = true
	timing.redCars = []string{"99"}
	raw := fixture(t)
	raw["ExtrapolatedClock"] = map[string]any{"Utc": source.Format(time.RFC3339), "Remaining": "01:58:00", "Extrapolating": true}
	object(raw["TrackStatus"])["Status"] = "5"
	raw["RaceControlMessages"] = map[string]any{"Messages": []any{
		map[string]any{"Utc": "2026-08-23T13:05:28", "Message": "RED FLAG - RACE SUSPENDED"},
	}}
	s := timing.normalize(raw)
	if !s.RedFlagActive || s.ExtraFormationLap || len(s.RedCars) != 0 {
		t.Fatalf("seek state was not rebuilt: %+v", s)
	}
	if !timing.lastSourceTime.Equal(source) {
		t.Fatalf("source time after seek = %v, want %v", timing.lastSourceTime, source)
	}
}

func TestTrackTimeDisplayAdvancesBetweenF1MVSamples(t *testing.T) {
	source := time.Date(2026, 8, 23, 15, 48, 33, 0, time.UTC)
	anchor := time.Date(2026, 11, 2, 16, 0, 0, 0, time.UTC)
	track := time.FixedZone("TRACK", -3*60*60)
	s := &State{TrackTime: source, TrackTimeObservedAt: anchor, TrackLocation: track, TrackTimeRunning: true}
	if got, want := trackTimeForDisplay(s, anchor.Add(400*time.Millisecond)), time.Date(2026, 8, 23, 12, 48, 33, 400000000, track); !got.Equal(want) {
		t.Fatalf("interpolated track time = %v, want %v", got, want)
	}
	if got, want := trackTimeForDisplay(s, anchor.Add(2300*time.Millisecond)), time.Date(2026, 8, 23, 12, 48, 35, 300000000, track); !got.Equal(want) {
		t.Fatalf("track time = %v, want %v", got, want)
	}
	s.TrackTimeRunning = false
	if got := trackTimeForDisplay(s, anchor.Add(10*time.Second)); !got.Equal(source) {
		t.Fatalf("paused track time = %v, want %v", got, source)
	}
}

func TestRedFlagInfringementDoesNotStartStoppage(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	raw["Heartbeat"] = map[string]any{"Utc": "2026-11-06T15:42:09Z"}
	object(raw["TrackStatus"])["Status"] = "1"
	raw["RaceControlMessages"] = map[string]any{"Messages": []any{map[string]any{"Utc": "2026-11-06T15:42:08Z", "Message": "CAR 16 RED FLAG INFRINGEMENT"}}}
	if s := timing.normalize(raw); s.RedFlagActive {
		t.Fatal("infringement must not start red flag display")
	}
}

func TestHeartbeatOverridesSessionClockForReplayTime(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	raw["Heartbeat"] = map[string]any{"Utc": "2026-09-26T12:18:45Z"}
	s := timing.normalize(raw)
	want := time.Date(2026, 9, 26, 12, 18, 45, 0, time.UTC)
	if !s.TrackTime.Equal(want) {
		t.Fatalf("track time = %v, want heartbeat %v", s.TrackTime, want)
	}
}

func TestTimingClockControlsReplayTimeAndPause(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	raw["_TimingClock"] = map[string]any{"trackTime": "1793980103147", "systemTime": time.Now().Add(-10 * time.Second).UnixMilli(), "paused": true}
	s := timing.normalize(raw)
	if !s.TrackTime.Equal(time.UnixMilli(1793980103147)) || s.TrackTimeRunning {
		t.Fatalf("paused timing clock = %v, running %v", s.TrackTime, s.TrackTimeRunning)
	}
	object(raw["_TimingClock"])["paused"] = false
	if s = timing.normalize(raw); !s.TrackTimeRunning {
		t.Fatal("playing timing clock must advance")
	}
	if elapsed := s.TrackTime.Sub(time.UnixMilli(1793980103147)); elapsed < 10*time.Second || elapsed > 11*time.Second {
		t.Fatalf("running replay elapsed = %v, want about 10s", elapsed)
	}
}

func TestSessionCountdownFollowsReplayPosition(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	object(raw["SessionInfo"])["Type"] = "Practice"
	base := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	raw["_TimingClock"] = map[string]any{"trackTime": base.Add(5 * time.Minute).UnixMilli(), "systemTime": time.Now().Add(-10 * time.Second).UnixMilli(), "paused": false}
	s := timing.normalize(raw)
	if got := sessionLabel(s, s.ClockAt); got != "00:14:50" {
		t.Fatalf("playing countdown = %s, want 00:14:50", got)
	}
	object(raw["_TimingClock"])["trackTime"] = base.Add(6 * time.Minute).UnixMilli()
	object(raw["_TimingClock"])["paused"] = true
	s = timing.normalize(raw)
	if got := sessionLabel(s, s.ClockAt.Add(time.Minute)); got != "00:14:00" {
		t.Fatalf("paused countdown = %s, want 00:14:00", got)
	}
}

func TestSessionStatusStartedDismissesRedScreenAfterResumption(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	// Heartbeat can lag the current SessionStatus transition in F1MV replay.
	raw["Heartbeat"] = map[string]any{"Utc": "2026-11-06T15:48:48Z"}
	object(raw["SessionInfo"])["GmtOffset"] = "-03:00:00"
	object(raw["TrackStatus"])["Status"] = "1"
	raw["SessionStatus"] = map[string]any{"Status": "Started"}
	raw["RaceControlMessages"] = map[string]any{"Messages": []any{
		map[string]any{"Utc": "2026-11-06T15:42:08", "Message": "RED FLAG"},
		map[string]any{"Utc": "2026-11-06T15:47:44", "SubCategory": "SessionResume", "Message": "SESSION WILL RESUME AT 12:49"},
		map[string]any{"Utc": "2026-11-06T15:49:00", "SubCategory": "PitExit", "Message": "GREEN LIGHT - PIT EXIT OPEN"},
	}}
	raw["SessionData"] = map[string]any{"StatusSeries": []any{
		map[string]any{"Utc": "2026-11-06T15:42:07", "SessionStatus": "Aborted"},
		map[string]any{"Utc": "2026-11-06T15:49:00", "SessionStatus": "Started"},
	}}
	s := timing.normalize(raw)
	if s.RedFlagActive || s.RestartAt.IsZero() || s.RestartAt.UTC().Format("15:04") != "15:49" {
		t.Fatalf("session restart state = %+v", s)
	}
}

func TestRedFlagUsesRedMiniSectorsWhenRaceControlNamesNoCar(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	object(raw["TrackStatus"])["Status"] = "5"
	raw["RaceControlMessages"] = map[string]any{"Messages": []any{map[string]any{"Message": "RED FLAG - RACE SUSPENDED"}}}
	lines := object(object(raw["TimingData"])["Lines"])
	object(lines["16"])["Sectors"] = []any{
		map[string]any{"Segments": []any{map[string]any{"Status": redMiniSectorStatus}}},
	}
	s := timing.normalize(raw)
	if len(s.RedCars) != 1 || s.RedCars[0] != "16" {
		t.Fatalf("red mini-sector car = %#v, want [16]", s.RedCars)
	}
	if got := redFlagSectorCars([]Row{{Number: "1", Stopped: true}, {Number: "16", Sectors: [3]Sector{{Segments: []MiniSector{{Status: redMiniSectorStatus}}}}}}); len(got) != 1 || got[0] != "16" {
		t.Fatalf("red mini-sector marker = %#v", got)
	}
}

func TestIncidentLabelUsesFullNamesAndTrackConditionsFallback(t *testing.T) {
	if got := redFlagCarLabel(&State{RedCars: []string{"3"}, Rows: []Row{{Number: "3", Name: "Max Verstappen"}}}); got != "Max Verstappen / INCIDENT" {
		t.Fatalf("full-name incident label = %q", got)
	}
	if got := redFlagCarLabel(&State{TrackConditions: true}); got != "TRACK CONDITIONS" {
		t.Fatalf("track-conditions incident label = %q", got)
	}
	if got := redFlagCarLabel(&State{}); got != "IDENTIFYING INCIDENT" {
		t.Fatalf("pending incident label = %q", got)
	}
}

func TestScrollingDoesNotBleedIntoStaticRows(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	s := timing.normalize(fixture(t))
	base := s.Rows[0]
	for i := 3; i <= 20; i++ {
		r := base
		r.Position = i
		r.Number = fmt.Sprintf("test-%d", i)
		s.Rows = append(s.Rows, r)
	}
	timing.state = s
	start := time.Now()
	timing.scrollStart = start
	first, scroll := image.NewRGBA(image.Rect(0, 0, 128, 192)), image.NewRGBA(image.Rect(0, 0, 128, 192))
	timing.Render(first, start)
	timing.Render(scroll, start.Add(5250*time.Millisecond))
	for y := 30; y < 128; y++ {
		for x := 0; x < 128; x++ {
			if first.RGBAAt(x, y) != scroll.RGBAAt(x, y) {
				t.Fatalf("scroll bled into static zone at %d,%d", x, y)
			}
		}
	}
}

func TestFooterCarouselHoldsLastRowsAndWraps(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	start := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)

	first, offset := timing.cycleFrame(start, 5)
	if first != 0 || offset != 0 {
		t.Fatalf("initial frame = (%d, %d), want (0, 0)", first, offset)
	}
	first, offset = timing.cycleFrame(start.Add(cycleRowScroll/2), 5)
	if first != 0 || offset <= 0 || offset >= rowHeight {
		t.Fatalf("mid-transition frame = (%d, %d), want first row moving by less than one row", first, offset)
	}
	first, offset = timing.cycleFrame(start.Add(cycleRowScroll), 5)
	if first != 1 || offset != 0 {
		t.Fatalf("next frame = (%d, %d), want (1, 0)", first, offset)
	}
	first, offset = timing.cycleFrame(start.Add(cycleRowScroll+cycleEndHold/2), 5)
	if first != 1 || offset != 0 {
		t.Fatalf("end hold frame = (%d, %d), want (1, 0)", first, offset)
	}
	first, offset = timing.cycleFrame(start.Add(cycleRowScroll+cycleEndHold), 5)
	if first != 0 || offset != 0 {
		t.Fatalf("wrapped frame = (%d, %d), want (0, 0)", first, offset)
	}
}

func TestYellowSectorMiniSectorsAndRaceControl(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	track := object(raw["TrackStatus"])
	track["Status"], track["Sector"] = "2", "15"
	lines := object(object(raw["TimingData"])["Lines"])
	ver := object(lines["1"])
	ver["Sectors"] = []any{map[string]any{"Value": "20.0", "Segments": []any{map[string]any{"Status": 2048}, map[string]any{"Status": 2049}, map[string]any{"Status": 2051}}}}
	raw["RaceControlMessages"] = map[string]any{"Messages": []any{map[string]any{"Message": "YELLOW IN TRACK SECTOR 15"}}}
	s := timing.normalize(raw)
	if s.Track != "YELLOW" || s.TrackSector != 15 || s.RaceControl != "YELLOW IN TRACK SECTOR 15" {
		t.Fatalf("yellow state = %+v", s)
	}
	if got := s.Rows[0].Sectors[0].Segments; len(got) != 3 || got[0].Status != 2048 || got[1].Status != 2049 || got[2].Status != 2051 {
		t.Fatalf("mini sectors = %+v", got)
	}
	img := image.NewRGBA(image.Rect(0, 0, 128, 16))
	drawRow(img, s.Rows[0], 0, false)
	if got := img.RGBAAt(0, 11); got != common.RGB(180, 160, 0) {
		t.Fatalf("first mini sector = %v, want yellow", got)
	}
	if got := img.RGBAAt(14, 11); got.A != 0 {
		t.Fatalf("mini-sector gap was painted: %v", got)
	}
	if got := img.RGBAAt(80, 11); got != common.RGB(45, 45, 45) {
		t.Fatalf("timing-status box covered a mini sector: %v", got)
	}
	if got := img.RGBAAt(42, 14); got.A != 0 {
		t.Fatalf("full-sector gap was painted: %v", got)
	}
	if miniSectorColor(2049) != common.RGB(0, 180, 0) || miniSectorColor(2051) != common.RGB(148, 0, 211) {
		t.Fatal("mini-sector status colours are wrong")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestTimingCancellation(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	started := make(chan struct{})
	timing.client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	timing.Start(context.Background())
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	done := make(chan struct{})
	go func() { timing.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("not cancelled")
	}
}

func TestTyreDataAndPositionChanges(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	raw := fixture(t)
	raw["TimingAppData"] = map[string]any{"Lines": map[string]any{"1": map[string]any{"Stints": []any{map[string]any{"Compound": "MEDIUM", "New": "false", "TotalLaps": float64(8)}}}}}
	s := timing.normalize(raw)
	var tyre Row
	for _, r := range s.Rows {
		if r.Number == "1" {
			tyre = r
		}
	}
	if tyre.TyreCompound != "MEDIUM" || !tyre.TyreUsedKnown || !tyre.TyreUsed || !tyre.TyreLapsKnown || tyre.TyreLaps != 8 {
		t.Fatalf("tyre = %+v", tyre)
	}
	start := time.Now()
	timing.towerRows(s, start)
	s.Rows[0].Position, s.Rows[1].Position = s.Rows[1].Position, s.Rows[0].Position
	rows := timing.towerRows(s, start.Add(time.Second))
	if rows[0].PositionChange != -1 || rows[1].PositionChange != 1 {
		t.Fatalf("position changes = %d, %d", rows[0].PositionChange, rows[1].PositionChange)
	}
	rows = timing.towerRows(s, start.Add(10*time.Second))
	if rows[0].PositionChange != 0 || rows[1].PositionChange != 0 {
		t.Fatal("position arrows did not expire")
	}
	s.SessionKey = "new"
	rows = timing.towerRows(s, start.Add(11*time.Second))
	if rows[0].PositionChange != 0 {
		t.Fatal("position changes carried between sessions")
	}
}

func TestQualifyingDropZoneAndRetirement(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	s := &State{SessionKey: "q", Type: "Qualifying", QualStage: 1}
	for i := 1; i <= 22; i++ {
		s.Rows = append(s.Rows, Row{Position: i, Number: fmt.Sprint(i)})
	}
	rows := timing.towerRows(s, time.Now())
	if rows[15].DropZone || !rows[16].DropZone {
		t.Fatal("Q1 cutoff must be after P16")
	}
	s.QualStage = 2
	rows = timing.towerRows(s, time.Now())
	if rows[9].DropZone || !rows[10].DropZone {
		t.Fatal("Q2 cutoff must be after P10")
	}
	raw := fixture(t)
	lines := object(object(raw["TimingData"])["Lines"])
	object(lines["1"])["Retired"] = true
	state := timing.normalize(raw)
	for _, r := range state.Rows {
		if r.Number == "1" && (!r.Retired || r.Time != "DNF") {
			t.Fatalf("retired row = %+v", r)
		}
	}
}

func TestSwapAndPurpleSweepTriggerOnlyOnChanges(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &State{SessionKey: "test", Rows: []Row{{Number: "1", Position: 1, BestLapValue: "1:20.000", Fastest: true, Sectors: [3]Sector{{Value: "25.000", Purple: true}}}, {Number: "2", Position: 2}}}
	rows := timing.towerRows(s, now)
	if !rows[0].lapSweepAt.IsZero() || !rows[0].sectorSweepAt[0].IsZero() {
		t.Fatal("initial snapshot triggered a sweep")
	}
	s.Rows[0].Position = 2
	s.Rows[1].Position = 1
	s.Rows[0].BestLapValue = "1:19.900"
	s.Rows[0].Sectors[0].Value = "24.900"
	rows = timing.towerRows(s, now.Add(time.Second))
	if timing.swap.started.IsZero() || rows[0].lapSweepAt.IsZero() || rows[0].sectorSweepAt[0].IsZero() {
		t.Fatal("swap or new best did not trigger")
	}
	started := timing.swap.started
	sweep := rows[0].lapSweepAt
	rows = timing.towerRows(s, now.Add(2*time.Second))
	if timing.swap.started != started || rows[0].lapSweepAt != sweep {
		t.Fatal("unchanged data restarted animation")
	}
	if _, ok := sweepX(sweep, now.Add(3*time.Second), 42); ok {
		t.Fatal("sweep did not expire")
	}
	s.SessionKey = "other"
	rows = timing.towerRows(s, now.Add(4*time.Second))
	if !timing.swap.started.IsZero() || !rows[0].lapSweepAt.IsZero() {
		t.Fatal("effects carried into another session")
	}
}

func TestLeadChangeCueAndArrowSpacing(t *testing.T) {
	m, _ := New(nil)
	timing := m.(*Timing)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &State{SessionKey: "race", Type: "Race", Rows: []Row{{Number: "1", Position: 1}, {Number: "2", Position: 2}}}
	rows := timing.towerRows(s, now)
	if !rows[0].leadAccentAt.IsZero() {
		t.Fatal("initial leader triggered cue")
	}
	s.Rows[0].Position = 2
	s.Rows[1].Position = 1
	rows = timing.towerRows(s, now.Add(time.Second))
	if !rows[1].leadAccentAt.Equal(now.Add(time.Second)) {
		t.Fatal("lead change did not trigger cue")
	}
	rows = timing.towerRows(s, now.Add(2*time.Second))
	if !rows[1].leadAccentAt.Equal(now.Add(time.Second)) {
		t.Fatal("unchanged leader restarted cue")
	}
	s.SessionKey = "new"
	rows = timing.towerRows(s, now.Add(3*time.Second))
	if !rows[1].leadAccentAt.IsZero() {
		t.Fatal("lead cue carried across sessions")
	}
	for _, pos := range []int{1, 10, 22} {
		for _, direction := range []int{-1, 1} {
			a, b := image.NewRGBA(image.Rect(0, 0, 128, 16)), image.NewRGBA(image.Rect(0, 0, 128, 16))
			row := Row{Position: pos, TLA: "VER", Color: common.White}
			drawRow(a, row, 0, false)
			row.PositionChange = direction
			drawRow(b, row, 0, false)
			for y := 0; y < 16; y++ {
				for x := 7; x < 128; x++ {
					if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
						t.Fatalf("arrow overwrote position or row at %d,%d", x, y)
					}
				}
			}
		}
	}
}

func TestRaceResultDoesNotLabelFallbackAsLastLap(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &State{Type: "Race", Session: "RACE", Rows: []Row{{Position: 1, TLA: "VER", Time: "1:20.123", Color: common.White}}}
	first := image.NewRGBA(image.Rect(0, 0, 128, 192))
	drawSessionFinished(first, s, now)
	s.Rows[0].Time = "1:21.999"
	second := image.NewRGBA(first.Bounds())
	drawSessionFinished(second, s, now)
	if !bytes.Equal(first.Pix, second.Pix) {
		t.Fatal("race fallback time was displayed as the last lap")
	}
	s.Rows[0].LastLapValue = "1:21.999"
	drawSessionFinished(second, s, now)
	if bytes.Equal(first.Pix, second.Pix) {
		t.Fatal("reported last lap was not displayed")
	}
}

func TestQualifyingHeaderKeepsStageSeparateFromLongCircuit(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		session string
		stage   int
		label   string
	}{{"QUALIFYING", 1, "QUALI Q1"}, {"QUALIFYING", 3, "QUALI Q3"}, {"SPRINT QUALIFYING", 2, "QUALI SQ2"}} {
		s := &State{Type: "Qualifying", Session: tc.session, QualStage: tc.stage, Circuit: "AUTODROMO HERMANOS RODRIGUEZ"}
		img := image.NewRGBA(image.Rect(0, 0, 128, 192))
		drawTimingHeader(img, s, now)
		want := image.NewRGBA(img.Bounds())
		x := 126 - display.SmallTextWidth(tc.label)
		display.DrawSmallText(want, x, 2, tc.label, common.RGB(188, 95, 255))
		for y := 2; y < 7; y++ {
			for px := x; px < 128; px++ {
				if img.RGBAAt(px, y) != want.RGBAAt(px, y) {
					t.Fatalf("%s header overlaps or omits label at %d,%d", tc.label, px, y)
				}
			}
		}
	}
}

func TestPurpleSectorSweepAppearsAndClears(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	m, _ := New(nil)
	v := m.(*Timing)
	s := &State{SessionKey: "qual", Type: "Qualifying", Session: "QUALIFYING", QualStage: 2, Rows: []Row{{Number: "1", Position: 1, TLA: "VER", Color: common.White, Sectors: [3]Sector{{Value: "30.5"}}}}}
	v.towerRows(s, now)
	s.Rows[0].Sectors[0] = Sector{Value: "30.2", Purple: true, Segments: []MiniSector{{Status: 2049}, {Status: 2051}}}
	rows := v.towerRows(s, now.Add(time.Second))
	start := rows[0].sectorSweepAt[0]
	if start.IsZero() {
		t.Fatal("purple sector failed to trigger")
	}
	frame := image.NewRGBA(image.Rect(0, 0, 128, 16))
	drawRowAt(frame, rows[0], 0, false, start.Add(1500*time.Millisecond))
	if got := frame.RGBAAt(15, 11); got != common.RGB(225, 120, 255) {
		t.Fatalf("sweep pixel = %v", got)
	}
	rows = v.towerRows(s, start.Add(4*time.Second))
	frame = image.NewRGBA(frame.Bounds())
	drawRowAt(frame, rows[0], 0, false, start.Add(4*time.Second))
	if got := frame.RGBAAt(15, 11); got == common.RGB(225, 120, 255) {
		t.Fatal("sweep did not clear")
	}
	if rows[0].sectorSweepAt[0] != start {
		t.Fatal("unchanged sector restarted sweep")
	}
}
