package f1timing

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"net"
	"net/http"
	"pitwall/internal/modules"
	"pitwall/internal/modules/common"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const query = `{"query":"{ f1LiveTimingClock { paused systemTime trackTime } f1LiveTimingState { DriverList TimingData TimingAppData SessionInfo LapCount TrackStatus RaceControlMessages SessionStatus SessionData ExtrapolatedClock Heartbeat WeatherData } }"}`

type settings struct {
	Host                 string `json:"host"`
	Port                 int    `json:"port"`
	FrameRate            int    `json:"fps"`
	IntervalCycleSeconds int    `json:"interval_cycle_seconds"`
}
type Sector struct {
	Value         string
	Purple, Green bool
	Segments      []MiniSector
}
type MiniSector struct{ Status int }
type Row struct {
	Number, TLA, Name, Time, Leader, Interval             string
	Position, CompletedLaps                               int
	HasLapCount                                           bool
	Color                                                 color.RGBA
	Fastest, Investigating, Penalty, KnockedOut, Overtake bool
	PitLaneStart                                          bool
	Retired, DropZone, TyreUsed                           bool
	TyreCompound                                          string
	TyreLaps                                              int
	TyreLapsKnown, TyreUsedKnown                          bool
	PositionChange                                        int
	BestLapValue, LastLapValue                            string
	sectorSweepAt                                         [3]time.Time
	lapSweepAt                                            time.Time
	leadAccentAt                                          time.Time
	Stopped                                               bool
	GapRow                                                bool
	Sectors                                               [3]Sector
}
type State struct {
	Session, Circuit, Type, Track, Clock, RaceControl                 string
	SessionKey, SessionStatus                                         string
	Venue, Country, AirTemp, TrackTemp, Humidity, Rainfall, WindSpeed string
	StartAt                                                           time.Time
	ClockAt, GapCycleStarted                                          time.Time
	// TrackTime is the estimated replay position for Race Control messages.
	// TrackTimeObservedAt anchors the display clock between F1MV samples.
	TrackTime, TrackTimeObservedAt time.Time
	SegmentStartedAt               time.Time
	TrackTimeRunning               bool
	ClockRunning                   bool
	Lap, Total, TrackSector        int
	QualStage                      int
	Rows                           []Row
	GridRows                       []Row
	// RedCars contains the cars named in the incident that led to the current
	// red flag. RestartAt is only set once Race Control has announced a time.
	RedCars           []string
	RestartAt         time.Time
	RestartType       string
	RedFlagActive     bool
	TrackConditions   bool
	ExtraFormationLap bool
	TrackLocation     *time.Location
}
type Timing struct {
	cfg                      settings
	worker                   common.Worker
	client                   *http.Client
	mu                       sync.RWMutex
	state                    *State
	err                      string
	fetched                  time.Time // normalizer fields owned by polling worker
	sessionKey, fastest      string
	gridMeetingKey           string
	qualifiedGrid            []Row
	pitLaneStarters          map[string]bool
	seen                     map[string]bool
	investigating, penalties map[string]bool
	renderMu                 sync.Mutex
	positionSession          string
	positions                map[string]int
	positionChanges          map[string]positionChange
	towerSignals             map[string]towerSignal
	swap                     towerSwap
	leader                   string
	leadChangedAt            time.Time
	scrollStart              time.Time
	scrollCycleRows          int
	flagStatus               string
	flagPopupUntil           time.Time
	restartUntil             time.Time
	renderedRestartAt        time.Time
	clockValue               string
	clockAt                  time.Time
	clockRunning             bool
	gapCycleStarted          time.Time
	redEventActive           bool
	redStartedAt             time.Time
	redCars                  []string
	redRestartAt             time.Time
	redRestartGuardUntil     time.Time
	redRestartType           string
	redRestartLaps           map[string]int
	extraFormationLap        bool
	lastSourceTime           time.Time
	lastTrackTime            time.Time
	trackTimeObservedAt      time.Time
	redScreenActive          bool // render-owned state, protected by renderMu
	formationLapActive       bool // render-owned state, protected by renderMu
	formationPopupUntil      time.Time
	renderSessionKey         string // render-owned session transition state
	renderSessionStatus      string
	sessionStartUntil        time.Time
	qualifyingFinishAt       time.Time
	qualifyingBreakAt        time.Time
	qualifyingBreakShown     int
	beforeScreenAt           time.Time
	preRaceGridAt            time.Time
}

func Spec() modules.Spec {
	return modules.Spec{Name: "f1_timing", Description: "Live F1 timing tower (requires F1MV)", DefaultFPS: 25, New: New, Fields: []modules.Field{{"key": "host", "label": "MultiViewer Host", "type": "text", "required": false, "placeholder": "localhost", "hint": "Leave blank to use the global MultiViewer host"}, {"key": "port", "label": "MultiViewer Port", "type": "number", "required": false, "placeholder": "10101"}, {"key": "interval_cycle_seconds", "label": "Leader / Interval switch (seconds)", "type": "number", "required": false, "default": 10, "hint": "Race gaps alternate between leader gap and interval after this many seconds"}}}
}
func New(raw json.RawMessage) (modules.Module, error) {
	cfg := settings{Host: "localhost", Port: 10101, FrameRate: 25, IntervalCycleSeconds: 10}
	if err := common.Decode(raw, &cfg); err != nil {
		return nil, err
	}
	if cfg.Host == "" {
		cfg.Host = "localhost"
	}
	if strings.ContainsAny(cfg.Host, "/ ?#@") || cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("invalid MultiViewer host or port")
	}
	if err := common.ValidateFPS(cfg.FrameRate); err != nil {
		return nil, err
	}
	if cfg.IntervalCycleSeconds < 1 || cfg.IntervalCycleSeconds > 120 {
		return nil, fmt.Errorf("leader / interval switch must be 1..120 seconds")
	}
	return &Timing{cfg: cfg, client: &http.Client{Timeout: 3 * time.Second}}, nil
}
func (t *Timing) Start(ctx context.Context) { t.worker.Start(ctx, 500*time.Millisecond, t.fetch) }
func (t *Timing) Stop()                     { t.worker.Stop() }
func (t *Timing) FPS() int                  { return t.cfg.FrameRate }
func (t *Timing) Config() map[string]any {
	return map[string]any{"host": t.cfg.Host, "port": t.cfg.Port, "fps": t.cfg.FrameRate, "interval_cycle_seconds": t.cfg.IntervalCycleSeconds, "__schema__": map[string]any{"interval_cycle_seconds": map[string]any{"type": "number", "step": "1"}}}
}
func (t *Timing) snapshot() (*State, string, time.Time) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.state, t.err, t.fetched
}
func (t *Timing) Status() map[string]any {
	s, err, fetched := t.snapshot()
	result := map[string]any{"connected": s != nil && err == "", "error": common.Nullable(err), "session": nil, "circuit": nil, "lap": nil, "age_s": nil, "track_status": nil, "f1mv_utc": nil, "red_flag_active": nil, "restart_at": nil, "race_control": nil, "red_cars": nil, "track_conditions": nil}
	if s != nil {
		result["session"] = s.Session
		result["circuit"] = s.Circuit
		result["lap"] = fmt.Sprintf("%d/%d", s.Lap, s.Total)
		result["age_s"] = int(time.Since(fetched).Seconds())
		result["track_status"] = s.Track
		result["f1mv_utc"] = s.TrackTime.UTC().Format(time.RFC3339Nano)
		result["red_flag_active"] = s.RedFlagActive
		result["race_control"] = s.RaceControl
		result["red_cars"] = s.RedCars
		result["track_conditions"] = s.TrackConditions
		if !s.RestartAt.IsZero() {
			result["restart_at"] = s.RestartAt.UTC().Format(time.RFC3339Nano)
		}
	}
	return result
}
func (t *Timing) fetch(ctx context.Context) {
	var response struct {
		Data struct {
			State json.RawMessage `json:"f1LiveTimingState"`
			Clock json.RawMessage `json:"f1LiveTimingClock"`
		}
		Errors []json.RawMessage `json:"errors"`
	}
	err := common.JSON(ctx, t.client, "POST", "http://"+net.JoinHostPort(strings.Trim(t.cfg.Host, "[]"), strconv.Itoa(t.cfg.Port))+"/api/graphql", strings.NewReader(query), &response)
	var state *State
	if err == nil {
		if len(response.Errors) > 0 || len(response.Data.State) == 0 || string(response.Data.State) == "null" {
			err = fmt.Errorf("NO LIVE TIMING DATA")
		} else {
			var raw map[string]any
			err = json.Unmarshal(response.Data.State, &raw)
			if err == nil {
				var sourceClock map[string]any
				if json.Unmarshal(response.Data.Clock, &sourceClock) == nil && sourceClock != nil {
					raw["_TimingClock"] = sourceClock
				}
				state = t.normalize(raw)
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		t.err = err.Error()
		return
	}
	t.state = state
	t.err = ""
	t.fetched = time.Now()
}
func object(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	if s, ok := v.(string); ok {
		var m map[string]any
		_ = json.Unmarshal([]byte(s), &m)
		return m
	}
	return nil
}
func text(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func integer(v any) int { f, _ := strconv.ParseFloat(text(v), 64); return int(f) }
func boolean(v any) bool {
	switch value := v.(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(value, "true") || value == "1" || strings.EqualFold(value, "active") || strings.EqualFold(value, "enabled")
	case float64:
		return value != 0
	case int:
		return value != 0
	default:
		return false
	}
}
func timingValue(v any) string {
	if m := object(v); m != nil {
		return text(m["Value"])
	}
	return text(v)
}

// overtakeActive only accepts explicit overtake fields. Active-aero/DRS
// telemetry is not an overtake signal and must not light this marker.
func overtakeActive(line, mv map[string]any) bool {
	for _, source := range []map[string]any{line, mv} {
		for _, key := range []string{"Overtake", "OvertakeActive", "OvertakeAvailable", "OvertakeSystemActive", "OvertakeSystemEnabled"} {
			value := source[key]
			if boolean(value) {
				return true
			}
			if detail := object(value); detail != nil && (boolean(detail["Active"]) || boolean(detail["Available"]) || boolean(detail["Enabled"])) {
				return true
			}
		}
	}
	return false
}
func values(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	m := object(v)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, ea := strconv.Atoi(keys[i])
		b, eb := strconv.Atoi(keys[j])
		if ea == nil && eb == nil {
			return a < b
		}
		return keys[i] < keys[j]
	})
	out := []any{}
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}
func parseColor(s string) color.RGBA {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 24)
	if err != nil || len(strings.TrimPrefix(s, "#")) != 6 {
		return common.RGB(180, 180, 180)
	}
	return common.RGB(uint8(n>>16), uint8(n>>8), uint8(n))
}

var carRE = regexp.MustCompile(`(?i)CAR\s+(\d+)`)
var sectorRE = regexp.MustCompile(`(?i)\b(TRACK\s+)?SECTOR\s+(\d{1,2})\b`)
var resumeTimeRE = regexp.MustCompile(`(?i)\b(?:RESUME|RESTART)(?:D|ING)?(?:\s+\w+){0,8}?\s+AT\s+(\d{1,2}):(\d{2})(?::(\d{2}))?\b`)

// F1's timing feed marks a car affected by a red-flag incident with this
// mini-sector status. In F1MV's official data this is 2052 (red), which is
// more specific than the broad Stopped flag that can include pit-lane cars.
const redMiniSectorStatus = 2052

func (t *Timing) normalize(raw map[string]any) *State {
	now := time.Now()
	info := object(raw["SessionInfo"])
	meeting := object(info["Meeting"])
	lap := object(raw["LapCount"])
	track := object(raw["TrackStatus"])
	trackSector := sectorNumber(track["Sector"])
	key := text(info["Key"]) + text(info["StartDate"]) + text(info["Name"]) + text(meeting["Key"])
	meetingKey := text(meeting["Key"])
	if meetingKey == "" || meetingKey != t.gridMeetingKey {
		t.gridMeetingKey = meetingKey
		t.qualifiedGrid = nil
	}
	if key != t.sessionKey || t.seen == nil {
		t.sessionKey = key
		t.fastest = ""
		t.seen = map[string]bool{}
		t.investigating = map[string]bool{}
		t.penalties = map[string]bool{}
		t.clockValue = ""
		t.clockAt = time.Time{}
		t.clockRunning = false
		t.gapCycleStarted = now
		t.redEventActive = false
		t.redStartedAt = time.Time{}
		t.redCars = nil
		t.redRestartAt = time.Time{}
		t.redRestartGuardUntil = time.Time{}
		t.redRestartType = ""
		t.redRestartLaps = nil
		t.extraFormationLap = false
		t.lastSourceTime = time.Time{}
		t.lastTrackTime = time.Time{}
		t.trackTimeObservedAt = time.Time{}
		t.pitLaneStarters = map[string]bool{}
	}
	trackLocation := locationForOffset(firstNonEmpty(text(info["GmtOffset"]), text(meeting["GmtOffset"])))
	s := &State{Session: strings.ToUpper(text(info["Name"])), Type: text(info["Type"]), SessionKey: key, Circuit: strings.ToUpper(text(object(meeting["Circuit"])["ShortName"])), Lap: integer(lap["CurrentLap"]), Total: integer(lap["TotalLaps"]), TrackSector: trackSector, TrackLocation: trackLocation, Track: map[string]string{"1": "GREEN", "2": "YELLOW", "4": "SC", "5": "RED", "6": "VSC", "7": "VSC_ENDING"}[text(track["Status"])]}
	s.Venue, s.Country = strings.ToUpper(text(meeting["Location"])), strings.ToUpper(text(object(meeting["Country"])["Name"]))
	if start, ok := sessionStartTime(text(info["StartDate"]), trackLocation); ok {
		s.StartAt = start
	}
	weather := object(raw["WeatherData"])
	s.AirTemp, s.TrackTemp, s.Humidity = text(weather["AirTemp"]), text(weather["TrackTemp"]), text(weather["Humidity"])
	s.Rainfall, s.WindSpeed = text(weather["Rainfall"]), text(weather["WindSpeed"])
	if s.Track == "" {
		s.Track = "GREEN"
	}
	// A completed session carries its flag in SessionStatus rather than
	// TrackStatus. Preserve red/yellow/etc. while a session is live, but use a
	// checkered flag once MultiViewer reports it as finished.
	sessionStatus := strings.ToUpper(text(object(raw["SessionStatus"])["Status"]))
	s.SessionStatus = sessionStatus
	switch sessionStatus {
	case "FINISHED", "FINALISED", "FINALIZED", "ENDED":
		s.Track = "CHECKERED"
	}
	clock := object(raw["ExtrapolatedClock"])
	heartbeat := object(raw["Heartbeat"])
	trackTime := f1MVTime(text(heartbeat["Utc"]), f1MVTime(text(clock["Utc"]), now))
	sourceClock := object(raw["_TimingClock"])
	if position, running, ok := playbackTime(sourceClock, now); ok {
		trackTime, s.TrackTimeRunning = position, running
	}
	if !t.lastSourceTime.IsZero() && trackTime.Before(t.lastSourceTime.Add(-2*time.Second)) {
		t.resetReplayState(now)
	}
	t.lastSourceTime = trackTime
	if !trackTime.Equal(t.lastTrackTime) || t.trackTimeObservedAt.IsZero() {
		t.lastTrackTime = trackTime
		t.trackTimeObservedAt = now
	}
	if _, _, ok := playbackTime(sourceClock, now); ok {
		t.trackTimeObservedAt = now
	}
	timelineTime := trackTime
	if s.Type == "Qualifying" || strings.Contains(s.Session, "SHOOTOUT") || strings.Contains(s.Session, "SPRINT QUALIFY") {
		s.QualStage = qualifyingStage(raw["SessionData"], sessionStatus, timelineTime)
		s.SegmentStartedAt = latestSegmentStart(raw["SessionData"], timelineTime)
	}
	clockValue := text(clock["Remaining"])
	clockRunning := boolean(clock["Extrapolating"])
	if _, _, ok := playbackTime(sourceClock, now); ok {
		if clockAt, ok := raceControlTime(text(clock["Utc"])); ok && clockRunning {
			clockValue = clockLabel(clockValue, clockAt, true, trackTime)
		}
		t.clockValue, t.clockRunning, t.clockAt = clockValue, clockRunning && s.TrackTimeRunning, now
	} else if clockValue != t.clockValue || clockRunning != t.clockRunning || t.clockAt.IsZero() {
		t.clockValue, t.clockRunning, t.clockAt = clockValue, clockRunning, now
	}
	s.Clock, s.ClockRunning, s.ClockAt, s.GapCycleStarted, s.TrackTime, s.TrackTimeObservedAt = t.clockValue, t.clockRunning, t.clockAt, t.gapCycleStarted, trackTime, t.trackTimeObservedAt
	messages := messagesAtOrBefore(values(object(raw["RaceControlMessages"])["Messages"]), timelineTime)
	for _, message := range messages {
		m := object(message)
		body := strings.ToUpper(text(m["Message"]))
		if body != "" {
			s.RaceControl = body
		}
		identity := text(m["Utc"]) + text(m["Category"]) + text(m["SubCategory"]) + body
		if t.seen[identity] {
			continue
		}
		t.seen[identity] = true
		if isExtraFormationLap(body) {
			t.extraFormationLap = true
			// An extra formation lap is itself a new restart delay. Re-baseline
			// the cars here so a prior lap cannot dismiss the red screen.
			if t.redEventActive {
				t.redRestartLaps = nil
				t.redRestartGuardUntil = timelineTime.Add(3 * time.Minute)
			}
		}
		category := text(m["SubCategory"])
		for _, match := range carRE.FindAllStringSubmatch(body, -1) {
			num := match[1]
			switch category {
			case "IncidentUnderInvestigation":
				t.investigating[num] = true
			case "IncidentNoFurtherAction", "IncidentNoted":
				delete(t.investigating, num)
			default:
				if strings.Contains(body, "PENALTY") {
					delete(t.investigating, num)
					t.penalties[num] = true
				}
			}
		}
	}
	if s.Track == "YELLOW" && s.TrackSector == 0 {
		s.TrackSector = sectorFromMessage(s.RaceControl)
	}
	if s.Track == "SC" {
		for i := len(messages) - 1; i >= max(0, len(messages)-10); i-- {
			if strings.Contains(strings.ToUpper(text(object(messages[i])["Message"])), "SAFETY CAR IN THIS LAP") {
				s.Track = "SC_ENDING"
				break
			}
		}
	}
	// A red flag is more useful as a dedicated panel than a frozen timing
	// tower. Capture the cars mentioned around the red-flag call once, then
	// keep that context while later Race Control messages arrive.
	// The service can start partway through a live session or replay, after
	// TrackStatus has already switched from RED to yellow/green. Reconstruct
	// that active stoppage from the visible Race Control history instead of
	// requiring this process to have observed the original RED poll.
	if !t.redEventActive && s.Track != "CHECKERED" {
		redAt, found := latestRedFlagTime(messages)
		resumedAt, resumed := sessionRestartedAfter(raw["SessionData"], raw["SessionStatus"], redAt)
		alreadyResumed := resumed && !resumedAt.After(timelineTime.Add(2*time.Second))
		scheduledRestart, hasScheduledRestart := announcedRestart(messages, timelineTime, text(info["GmtOffset"]), text(meeting["GmtOffset"]))
		recentRed := found && !redAt.IsZero() && !timelineTime.Before(redAt) && timelineTime.Sub(redAt) <= 20*time.Minute
		awaitingScheduledRestart := hasScheduledRestart && !timelineTime.After(scheduledRestart.Add(3*time.Minute))
		if s.Track == "RED" || (!alreadyResumed && (awaitingScheduledRestart || recentRed)) {
			t.redEventActive = true
			t.redStartedAt = timelineTime
			if found && !redAt.IsZero() {
				t.redStartedAt = redAt
			}
			t.redCars = redFlagCars(messages)
			t.redRestartAt = time.Time{}
			t.redRestartGuardUntil = time.Time{}
			t.redRestartType = ""
			t.redRestartLaps = nil
		}
	}
	if t.redEventActive {
		if len(t.redCars) == 0 {
			t.redCars = redFlagCars(messages)
		}
		if restart, ok := announcedRestart(messages, timelineTime, text(info["GmtOffset"]), text(meeting["GmtOffset"])); ok {
			if !restart.Equal(t.redRestartAt) {
				t.redRestartAt = restart
				t.redRestartGuardUntil = restart.Add(3 * time.Minute)
			}
		}
		if restartType := restartTypeFromMessages(messages); restartType != "" {
			t.redRestartType = restartType
		}
	}
	drivers := object(raw["DriverList"])
	tyreLines := object(object(raw["TimingAppData"])["Lines"])
	lines := object(object(raw["TimingData"])["Lines"])
	numbers := make([]string, 0, len(drivers))
	for num := range drivers {
		numbers = append(numbers, num)
	}
	sort.Strings(numbers)
	for _, num := range numbers {
		driver := object(drivers[num])
		if driver == nil {
			continue
		}
		line := object(lines[num])
		mv := object(line["MVStatus"])
		pos := integer(line["Line"])
		if pos == 0 {
			pos = integer(line["Position"])
		}
		if pos == 0 {
			pos = 99
		}
		last, best := object(line["LastLapTime"]), object(line["BestLapTime"])
		knockedOut := boolean(mv["KnockedOut"]) || boolean(line["KnockedOut"])
		if (s.Type == "Race" || s.Type == "Sprint") && sessionStatus == "INACTIVE" && !s.StartAt.IsZero() && !timelineTime.Before(s.StartAt) && (boolean(mv["InPit"]) || boolean(line["InPit"])) {
			t.pitLaneStarters[num] = true
		}
		_, hasLapCount := line["NumberOfLaps"]
		stopped := boolean(mv["Stopped"]) || boolean(line["Stopped"])
		r := Row{Number: num, TLA: text(driver["Tla"]), Name: text(driver["FullName"]), Position: pos, CompletedLaps: integer(line["NumberOfLaps"]), HasLapCount: hasLapCount, Color: parseColor(text(driver["TeamColour"])), Investigating: t.investigating[num], Penalty: t.penalties[num], KnockedOut: knockedOut, Stopped: stopped, Overtake: overtakeActive(line, mv), PitLaneStart: t.pitLaneStarters[num]}
		r.Retired = (s.Type == "Race" || s.Type == "Sprint") && (boolean(mv["Retired"]) || boolean(line["Retired"]))
		stints := values(object(tyreLines[num])["Stints"])
		if len(stints) > 0 {
			stint := object(stints[len(stints)-1])
			r.TyreCompound = strings.ToUpper(text(stint["Compound"]))
			if value, ok := stint["TotalLaps"]; ok && text(value) != "" {
				r.TyreLaps, r.TyreLapsKnown = integer(value), true
			}
			if value, ok := stint["New"]; ok && (strings.EqualFold(text(value), "true") || strings.EqualFold(text(value), "false")) {
				r.TyreUsed, r.TyreUsedKnown = !boolean(value), true
			}
		}
		r.BestLapValue = text(best["Value"])
		r.LastLapValue = text(last["Value"])
		if r.BestLapValue == "" && boolean(last["OverallFastest"]) {
			r.BestLapValue = text(last["Value"])
		}
		if r.TLA == "" {
			r.TLA = num
		}
		if r.Name == "" {
			r.Name = r.TLA
		}
		switch {
		case knockedOut:
			r.Time = "KO"
		case boolean(mv["Retired"]) || boolean(line["Retired"]):
			r.Time = "DNF"
		case boolean(mv["InPit"]) || boolean(line["InPit"]):
			r.Time = "IN PIT"
		case boolean(mv["PitOut"]) || boolean(line["PitOut"]) || boolean(mv["Outlap"]):
			r.Time = "PIT OUT"
		case s.Type == "Race" || s.Type == "Sprint":
			if pos == 1 {
				r.Time = text(last["Value"])
				if r.Time == "" {
					r.Time = text(best["Value"])
				}
			} else {
				r.GapRow = true
				r.Leader = timingValue(line["GapToLeader"])
				r.Interval = timingValue(line["IntervalToPositionAhead"])
				r.Time = r.Leader
			}
		default:
			r.Time = text(best["Value"])
			if r.Time == "" {
				r.Time = text(last["Value"])
			}
		}
		sectors := values(line["Sectors"])
		for i := 0; i < min(3, len(sectors)); i++ {
			sec := object(sectors[i])
			purple := boolean(sec["OverallFastest"])
			segmentValues := values(sec["Segments"])
			if len(segmentValues) == 0 {
				segmentValues = values(sec["Segment"])
			}
			segments := make([]MiniSector, 0, len(segmentValues))
			for _, segment := range segmentValues {
				status := integer(segment)
				if segmentData := object(segment); segmentData != nil {
					status = integer(segmentData["Status"])
				}
				segments = append(segments, MiniSector{Status: status})
			}
			r.Sectors[i] = Sector{Value: text(sec["Value"]), Purple: purple, Green: boolean(sec["PersonalFastest"]) && !purple, Segments: segments}
		}
		if boolean(last["OverallFastest"]) {
			t.fastest = num
		}
		s.Rows = append(s.Rows, r)
	}
	for i := range s.Rows {
		s.Rows[i].Fastest = s.Rows[i].Number == t.fastest
	}
	sort.SliceStable(s.Rows, func(i, j int) bool { return s.Rows[i].Position < s.Rows[j].Position })
	if s.QualStage == 3 && (sessionStatus == "FINISHED" || sessionStatus == "FINALISED" || sessionStatus == "FINALIZED") && rowsHaveGrid(s.Rows) {
		t.qualifiedGrid = append([]Row(nil), s.Rows...)
	}
	if (s.Type == "Race" || s.Type == "Sprint") && rowsHaveGrid(s.Rows) {
		s.GridRows = s.Rows
	} else if (s.Type == "Race" || s.Type == "Sprint") && len(t.qualifiedGrid) > 0 {
		s.GridRows = append([]Row(nil), t.qualifiedGrid...)
		for i := range s.GridRows {
			s.GridRows[i].PitLaneStart = t.pitLaneStarters[s.GridRows[i].Number]
		}
	}
	if t.redEventActive && !t.redRestartAt.IsZero() && t.redRestartLaps == nil {
		t.redRestartLaps = restartLapBaseline(s.Rows)
	}
	if t.redEventActive && len(t.redCars) == 0 {
		t.redCars = redFlagSectorCars(s.Rows)
	}
	// F1's raw track state turns green while the restart is merely being
	// prepared. Release this screen only after the announced time and either
	// every tracked car has crossed the control line or the three-minute guard
	// period has elapsed. The guard keeps the panel useful if a feed omits lap
	// counters or a car is stranded in the pits.
	_, sessionResumed := sessionRestartedAfter(raw["SessionData"], raw["SessionStatus"], t.redStartedAt)
	if t.redEventActive && sessionResumed {
		// SessionData marks the actual restart. A green pit-exit light is only
		// a PitExit message and must not dismiss the red screen on its own.
		t.redEventActive = false
	} else if t.redEventActive && !t.redRestartAt.IsZero() && s.Track == "GREEN" && !timelineTime.Before(t.redRestartAt) {
		if allCarsPastRestartLine(s.Rows, t.redRestartLaps) || !timelineTime.Before(t.redRestartGuardUntil) {
			t.redEventActive = false
		}
	}
	s.RestartAt = t.redRestartAt
	s.RestartType = t.redRestartType
	if t.redEventActive {
		s.RedCars = append([]string(nil), t.redCars...)
		s.RedFlagActive = true
		s.TrackConditions = len(t.redCars) == 0 && !t.redStartedAt.IsZero() && !timelineTime.Before(t.redStartedAt.Add(5*time.Minute))
	}
	s.ExtraFormationLap = t.extraFormationLap
	return s
}

// A red-flag resume adds another Started event but no Finished event. Count
// completed segments instead, so Q1 remains Q1 through a stoppage and Q2/Q3
// are identified even though SessionInfo keeps the same session name/key.
func qualifyingStage(sessionData any, status string, sourceTime time.Time) int {
	finished := 0
	for _, value := range values(object(sessionData)["StatusSeries"]) {
		entry := object(value)
		if !strings.EqualFold(text(entry["SessionStatus"]), "Finished") {
			continue
		}
		at, ok := raceControlTime(text(entry["Utc"]))
		if ok && !sourceTime.IsZero() && at.After(sourceTime.Add(2*time.Second)) {
			continue
		}
		finished++
	}
	if strings.EqualFold(status, "Finished") || strings.EqualFold(status, "Finalised") || strings.EqualFold(status, "Finalized") || strings.EqualFold(status, "Ended") {
		return min(3, max(1, finished))
	}
	return min(3, finished+1)
}

func latestSegmentStart(sessionData any, sourceTime time.Time) time.Time {
	var latest time.Time
	for _, value := range values(object(sessionData)["StatusSeries"]) {
		entry := object(value)
		if !strings.EqualFold(text(entry["SessionStatus"]), "Started") {
			continue
		}
		at, ok := raceControlTime(text(entry["Utc"]))
		if ok && (sourceTime.IsZero() || !at.After(sourceTime.Add(2*time.Second))) && at.After(latest) {
			latest = at
		}
	}
	return latest
}

// MultiViewer's systemTime and trackTime are paired anchors in milliseconds.
func playbackTime(clock map[string]any, now time.Time) (time.Time, bool, bool) {
	track, err := strconv.ParseInt(text(clock["trackTime"]), 10, 64)
	if err != nil || track <= 0 {
		return time.Time{}, false, false
	}
	system, err := strconv.ParseInt(text(clock["systemTime"]), 10, 64)
	if err != nil || system <= 0 {
		return time.Time{}, false, false
	}
	paused := boolean(clock["paused"])
	position := time.UnixMilli(track)
	if !paused {
		position = position.Add(now.Sub(time.UnixMilli(system)))
	}
	return position, !paused, true
}

// resetReplayState discards incremental latches when a replay is scrubbed
// backwards. The current poll then rebuilds them from Race Control entries
// visible at the new F1MV source time.
func (t *Timing) resetReplayState(now time.Time) {
	t.fastest = ""
	t.seen = map[string]bool{}
	t.investigating = map[string]bool{}
	t.penalties = map[string]bool{}
	t.clockValue = ""
	t.clockAt = time.Time{}
	t.clockRunning = false
	t.gapCycleStarted = now
	t.redEventActive = false
	t.redStartedAt = time.Time{}
	t.redCars = nil
	t.redRestartAt = time.Time{}
	t.redRestartGuardUntil = time.Time{}
	t.redRestartType = ""
	t.redRestartLaps = nil
	t.extraFormationLap = false
	t.pitLaneStarters = map[string]bool{}
}

func isExtraFormationLap(message string) bool {
	message = strings.ToUpper(message)
	return strings.Contains(message, "EXTRA FORMATION LAP") || strings.Contains(message, "ADDITIONAL FORMATION LAP")
}

func restartTypeFromMessages(messages []any) string {
	for i := len(messages) - 1; i >= 0; i-- {
		message := strings.ToUpper(text(object(messages[i])["Message"]))
		switch {
		case strings.Contains(message, "STANDING RESTART"), strings.Contains(message, "STANDING START"):
			return "STANDING RESTART"
		case strings.Contains(message, "ROLLING RESTART"), strings.Contains(message, "ROLLING START"), strings.Contains(message, "BEHIND THE SAFETY CAR"):
			return "ROLLING RESTART"
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func f1MVTime(value string, fallback time.Time) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed
	}
	return fallback
}

// F1MV exposes the complete Race Control archive during replays, including
// messages that lie ahead of the replay cursor. Only hand messages to the
// state machine once their F1MV timestamp has been reached.
func messagesAtOrBefore(messages []any, sourceTime time.Time) []any {
	visible := make([]any, 0, len(messages))
	for _, message := range messages {
		at, ok := raceControlTime(text(object(message)["Utc"]))
		if !ok || !at.After(sourceTime.Add(2*time.Second)) {
			visible = append(visible, message)
		}
	}
	return visible
}

func raceControlTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed, true
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, true
	}
	// Official Race Control timestamps omit an offset, while F1MV's
	// ExtrapolatedClock.Utc is explicitly UTC.
	if parsed, err := time.ParseInLocation("2006-01-02T15:04:05.999999999", value, time.UTC); err == nil {
		return parsed, true
	}
	return time.Time{}, false
}

// SessionInfo.StartDate is a track-local timestamp without an offset in the
// F1MV feed. Its GmtOffset supplies the location for both display and math.
func sessionStartTime(value string, location *time.Location) (time.Time, bool) {
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed, true
	}
	if location == nil {
		location = time.UTC
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, value, location); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func restartLapBaseline(rows []Row) map[string]int {
	baseline := map[string]int{}
	for _, row := range rows {
		if row.HasLapCount {
			baseline[row.Number] = row.CompletedLaps
		}
	}
	if len(baseline) == 0 {
		return nil
	}
	return baseline
}

func allCarsPastRestartLine(rows []Row, baseline map[string]int) bool {
	if len(baseline) == 0 {
		return false
	}
	current := make(map[string]Row, len(rows))
	for _, row := range rows {
		current[row.Number] = row
	}
	checked := false
	for number, lap := range baseline {
		row, found := current[number]
		if !found || row.Time == "DNF" || row.KnockedOut || row.Stopped {
			continue
		}
		if !row.HasLapCount || row.CompletedLaps <= lap {
			return false
		}
		checked = true
	}
	return checked
}

func redFlagSectorCars(rows []Row) []string {
	marked := make([]string, 0, 2)
	for _, row := range rows {
		redMarker := false
		for _, sector := range row.Sectors {
			for _, segment := range sector.Segments {
				if segment.Status == redMiniSectorStatus {
					redMarker = true
					break
				}
			}
			if redMarker {
				break
			}
		}
		if redMarker {
			marked = append(marked, row.Number)
		}
	}
	return marked
}

// redFlagCars uses the nearest incident notice, not unrelated car notices
// such as deleted laps, which often arrive just before a red flag.
func redFlagCars(messages []any) []string {
	start := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if isRedFlagAnnouncement(text(object(messages[i])["Message"])) {
			start = i
			break
		}
	}
	if start < 0 {
		return nil
	}
	redAt, hasRedTime := raceControlTime(text(object(messages[start])["Utc"]))
	for i := start; i >= max(0, start-6); i-- {
		m := object(messages[i])
		body := strings.ToUpper(text(m["Message"]))
		if at, ok := raceControlTime(text(m["Utc"])); hasRedTime && ok && redAt.Sub(at) > 2*time.Minute {
			break
		}
		if !strings.Contains(body, "STOPPED") && !strings.Contains(body, "CRASH") && !strings.Contains(body, "COLLISION") && !strings.Contains(body, "OFF TRACK") {
			continue
		}
		cars := make([]string, 0, 2)
		seen := map[string]bool{}
		for _, match := range carRE.FindAllStringSubmatch(body, -1) {
			if !seen[match[1]] {
				seen[match[1]] = true
				cars = append(cars, match[1])
			}
		}
		if len(cars) > 0 {
			return cars
		}
	}
	return nil
}

func isRedFlagAnnouncement(message string) bool {
	message = strings.ToUpper(strings.TrimSpace(message))
	return message == "RED FLAG" || strings.HasPrefix(message, "RED FLAG - RACE SUSPENDED") || strings.HasPrefix(message, "RED FLAG - SESSION SUSPENDED")
}

func latestRedFlagTime(messages []any) (time.Time, bool) {
	for i := len(messages) - 1; i >= 0; i-- {
		message := text(object(messages[i])["Message"])
		if !isRedFlagAnnouncement(message) {
			continue
		}
		if at, ok := raceControlTime(text(object(messages[i])["Utc"])); ok {
			return at, true
		}
		return time.Time{}, true
	}
	return time.Time{}, false
}

func sessionRestartedAfter(sessionData, sessionStatus any, after time.Time) (time.Time, bool) {
	// SessionStatus is the current live-timing state and can lead Heartbeat by
	// a few seconds in replays. Do not wait for the lagging heartbeat once it
	// confirms that the session has actually started.
	if !strings.EqualFold(text(object(sessionStatus)["Status"]), "Started") {
		return time.Time{}, false
	}
	series := values(object(sessionData)["StatusSeries"])
	for i := len(series) - 1; i >= 0; i-- {
		entry := object(series[i])
		at, ok := raceControlTime(text(entry["Utc"]))
		if !ok || (!after.IsZero() && !at.After(after)) {
			continue
		}
		if strings.EqualFold(text(entry["SessionStatus"]), "Started") {
			return at, true
		}
	}
	return time.Time{}, false
}

// announcedRestart returns a local countdown target only for explicit Race
// Control "resume/restart at HH:MM" messages. F1 timing messages state their
// time in the meeting's GMT offset, which is supplied by SessionInfo on the
// live feed; UTC is respected when it is explicitly written in the message.
func announcedRestart(messages []any, now time.Time, offsets ...string) (time.Time, bool) {
	offset := ""
	for _, value := range offsets {
		if value != "" {
			offset = value
			break
		}
	}
	meetingLocation := locationForOffset(offset)
	for i := len(messages) - 1; i >= 0; i-- {
		m := object(messages[i])
		body := strings.ToUpper(text(m["Message"]))
		match := resumeTimeRE.FindStringSubmatch(body)
		if len(match) != 4 {
			continue
		}
		loc := meetingLocation
		if strings.Contains(body, " UTC") {
			loc = time.UTC
		}
		hour, _ := strconv.Atoi(match[1])
		minute, _ := strconv.Atoi(match[2])
		second, _ := strconv.Atoi(match[3])
		if hour > 23 || minute > 59 || second > 59 {
			continue
		}
		reference := now.In(loc)
		if at, ok := raceControlTime(text(m["Utc"])); ok {
			reference = at.In(loc)
		}
		candidate := time.Date(reference.Year(), reference.Month(), reference.Day(), hour, minute, second, 0, loc)
		if candidate.Before(reference.Add(-10 * time.Minute)) {
			candidate = candidate.AddDate(0, 0, 1)
		}
		if candidate.After(now.Add(-10*time.Minute)) && candidate.Before(now.Add(36*time.Hour)) {
			return candidate, true
		}
	}
	return time.Time{}, false
}

func locationForOffset(value string) *time.Location {
	if value == "" {
		return time.UTC
	}
	value = strings.TrimSpace(value)
	sign := 1
	if strings.HasPrefix(value, "-") {
		sign = -1
	}
	value = strings.TrimLeft(value, "+-")
	parts := strings.Split(value, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return time.UTC
	}
	hours, hourErr := strconv.Atoi(parts[0])
	minutes, minuteErr := strconv.Atoi(parts[1])
	seconds := 0
	if len(parts) == 3 {
		seconds, _ = strconv.Atoi(parts[2])
	}
	if hourErr != nil || minuteErr != nil || hours > 14 || minutes > 59 || seconds > 59 {
		return time.UTC
	}
	return time.FixedZone("MEETING", sign*(hours*3600+minutes*60+seconds))
}

func sectorNumber(value any) int {
	sector := integer(value)
	if sector < 1 || sector > 99 {
		return 0
	}
	return sector
}

func sectorFromMessage(message string) int {
	match := sectorRE.FindStringSubmatch(message)
	if len(match) != 3 {
		return 0
	}
	return sectorNumber(match[2])
}
