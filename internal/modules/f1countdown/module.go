// Package f1countdown ports modules/f1_countdown/module.py: a countdown to
// the next F1 session, sourced from the Jolpica (Ergast-compatible) API.
package f1countdown

import (
	"encoding/json"
	"fmt"
	"image/color"
	"image/draw"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"pitwall/internal/display"
	"pitwall/internal/modules"
)

const (
	jolpicaURLTmpl = "https://api.jolpi.ca/ergast/f1/%d/races.json"
	pollInterval   = 4 * time.Hour
)

// sessionKey describes one Jolpica race-object field to look for, in the
// same priority order as Python's _SESSION_KEYS.
type sessionKey struct {
	label  string
	isMain bool
	get    func(r jolpicaRace) *jolpicaSessionTime
}

var sessionKeys = []sessionKey{
	{"FP1", false, func(r jolpicaRace) *jolpicaSessionTime { return r.FirstPractice }},
	{"FP2", false, func(r jolpicaRace) *jolpicaSessionTime { return r.SecondPractice }},
	{"FP3", false, func(r jolpicaRace) *jolpicaSessionTime { return r.ThirdPractice }},
	{"SPRINT QUAL", true, func(r jolpicaRace) *jolpicaSessionTime { return r.SprintShootout }},
	{"SPRINT QUAL", true, func(r jolpicaRace) *jolpicaSessionTime { return r.SprintQualifying }},
	{"SPRINT", true, func(r jolpicaRace) *jolpicaSessionTime { return r.Sprint }},
	{"QUALIFYING", true, func(r jolpicaRace) *jolpicaSessionTime { return r.Qualifying }},
}

var sessionDurationMin = map[string]int{
	"FP1": 90, "FP2": 90, "FP3": 90,
	"SPRINT QUAL": 50, "QUALIFYING": 65,
	"SPRINT": 35, "RACE": 125,
}

var sessionColor = map[string]color.RGBA{
	"FP1":         {0, 110, 200, 255},
	"FP2":         {0, 110, 200, 255},
	"FP3":         {0, 110, 200, 255},
	"QUALIFYING":  {220, 180, 0, 255},
	"SPRINT QUAL": {200, 100, 0, 255},
	"SPRINT":      {220, 130, 0, 255},
	"RACE":        {210, 30, 30, 255},
}

var defaultSessionColor = color.RGBA{180, 180, 180, 255}

func sessionDuration(sessionType string) time.Duration {
	min, ok := sessionDurationMin[sessionType]
	if !ok {
		min = 90
	}
	return time.Duration(min) * time.Minute
}

func colorFor(sessionType string) color.RGBA {
	if c, ok := sessionColor[sessionType]; ok {
		return c
	}
	return defaultSessionColor
}

// Y layout — days hero (>= 24h remaining)
const (
	dhRaceY = 8
	dhSep1Y = 17
	dhSessY = 22
	dhSep2Y = 31
	dhDaysY = 46 // F57 4x = 28px tall
	dhDlblY = 82
	dhSep3Y = 100
	dhDateY = 108
	dhTimeY = 118
)

// Y layout — hours hero (1h - 24h remaining)
const (
	hhRaceY = 8
	hhSep1Y = 17
	hhDateY = 22
	hhTimeY = 30
	hhSep2Y = 38
	hhSessY = 44
	hhSep3Y = 53
	hhHmsY  = 70 // F57 2x = 14px tall
	hhBarY  = 188
)

// Y layout — minutes hero (< 1h remaining)
const (
	mhRaceY = 8
	mhSep1Y = 17
	mhDateY = 22
	mhTimeY = 30
	mhSep2Y = 38
	mhSessY = 44
	mhSep3Y = 53
	mhMsY   = 68 // F57 3x = 21px tall
	mhBarY  = 188
)

func init() {
	modules.Register("f1_countdown", "Countdown to next F1 session", 1, nil, func(cfg map[string]any) modules.Module {
		return newModule(cfg)
	})
}

// f1Session is a single upcoming/live F1 session.
type f1Session struct {
	RaceName    string
	SessionType string
	IsMain      bool
	StartUTC    time.Time
}

// Module is the F1 countdown module.
type Module struct {
	mu         sync.Mutex
	showAll    bool
	sessions   []f1Session
	fetchError string
	stopCh     chan struct{}
}

func newModule(cfg map[string]any) *Module {
	m := &Module{showAll: true}
	if v, ok := cfg["show_all_sessions"]; ok {
		if b, ok := v.(bool); ok {
			m.showAll = b
		}
	}
	return m
}

func (m *Module) Name() string        { return "f1_countdown" }
func (m *Module) Description() string { return "Countdown to next F1 session" }
func (m *Module) DefaultFPS() int     { return 1 }

func (m *Module) Start() {
	stop := make(chan struct{})
	m.mu.Lock()
	m.stopCh = stop
	m.mu.Unlock()
	go m.scheduleLoop(stop)
}

func (m *Module) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
}

func (m *Module) scheduleLoop(stop chan struct{}) {
	m.fetchSchedule()
	for {
		select {
		case <-stop:
			return
		case <-time.After(pollInterval):
			m.fetchSchedule()
		}
	}
}

// ── Rendering ────────────────────────────────────────────────────────────────

func (m *Module) Render(img draw.Image) {
	now := time.Now().UTC()

	m.mu.Lock()
	sessions := append([]f1Session(nil), m.sessions...)
	fetchErr := m.fetchError
	m.mu.Unlock()

	if len(sessions) == 0 {
		display.ClearCanvas(img)
		renderLoading(img, fetchErr)
		return
	}

	target := m.nextSession(sessions, now)
	if target == nil {
		display.ClearCanvas(img)
		display.DrawF35Centered(img, display.Width/2, 88, 1, "NO SESSIONS FOUND", color.RGBA{60, 60, 60, 255})
		return
	}

	delta := target.StartUTC.Sub(now)
	totalSecs := int(delta.Seconds())
	duration := sessionDuration(target.SessionType)

	if delta < 0 && -delta <= duration {
		renderLive(img, *target)
		return
	}

	display.ClearCanvas(img)
	col := colorFor(target.SessionType)
	localDt := target.StartUTC.Local()
	race := abbrevRace(target.RaceName)
	sess := target.SessionType

	switch {
	case totalSecs >= 86400:
		days := totalSecs / 86400
		hh := (totalSecs % 86400) / 3600
		mm := (totalSecs % 3600) / 60
		renderDays(img, race, sess, col, days, hh, mm, localDt)
	case totalSecs >= 3600:
		h := totalSecs / 3600
		mm := (totalSecs % 3600) / 60
		s := totalSecs % 60
		renderHours(img, race, sess, col, h, mm, s, localDt, totalSecs)
	default:
		mm := totalSecs / 60
		s := totalSecs % 60
		renderMinutes(img, race, sess, col, mm, s, localDt, totalSecs)
	}
}

func renderDays(img draw.Image, race, sess string, col color.RGBA, days, hh, mm int, localDt time.Time) {
	display.DrawF35Centered(img, display.Width/2, dhRaceY, 1, race, color.RGBA{180, 180, 180, 255})
	display.DrawHLine(img, 0, dhSep1Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF35Centered(img, display.Width/2, dhSessY, 1, "-- "+sess+" --", col)
	display.DrawHLine(img, 0, dhSep2Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF57Centered(img, display.Width/2, dhDaysY, 4, fmt.Sprintf("%d", days), color.RGBA{255, 255, 255, 255})
	display.DrawF35Centered(img, display.Width/2, dhDlblY, 1, "DAYS", color.RGBA{70, 70, 70, 255})
	display.DrawF35Centered(img, display.Width/2, dhDlblY+9, 1, fmt.Sprintf("%dH %02dM REMAINING", hh, mm), color.RGBA{55, 55, 55, 255})
	display.DrawHLine(img, 0, dhSep3Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF35Centered(img, display.Width/2, dhDateY, 1, strings.ToUpper(localDt.Format("Mon 02 Jan")), color.RGBA{80, 80, 80, 255})
	display.DrawF35Centered(img, display.Width/2, dhTimeY, 1, localDt.Format("3:04 PM MST"), color.RGBA{70, 70, 70, 255})
}

func renderHours(img draw.Image, race, sess string, col color.RGBA, h, mm, s int, localDt time.Time, totalSecs int) {
	display.DrawF35Centered(img, display.Width/2, hhRaceY, 1, race, color.RGBA{180, 180, 180, 255})
	display.DrawHLine(img, 0, hhSep1Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF35Centered(img, display.Width/2, hhDateY, 1, strings.ToUpper(localDt.Format("Mon 02 Jan")), color.RGBA{90, 90, 90, 255})
	display.DrawF35Centered(img, display.Width/2, hhTimeY, 1, localDt.Format("3:04 PM MST"), color.RGBA{75, 75, 75, 255})
	display.DrawHLine(img, 0, hhSep2Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF35Centered(img, display.Width/2, hhSessY, 1, "-- "+sess+" --", col)
	display.DrawHLine(img, 0, hhSep3Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF57Centered(img, display.Width/2, hhHmsY, 2, fmt.Sprintf("%02d:%02d:%02d", h, mm, s), color.RGBA{255, 255, 255, 255})
	drawProgress(img, totalSecs, 86400, hhBarY)
}

func renderMinutes(img draw.Image, race, sess string, col color.RGBA, mm, s int, localDt time.Time, totalSecs int) {
	display.DrawF35Centered(img, display.Width/2, mhRaceY, 1, race, color.RGBA{180, 180, 180, 255})
	display.DrawHLine(img, 0, mhSep1Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF35Centered(img, display.Width/2, mhDateY, 1, strings.ToUpper(localDt.Format("Mon 02 Jan")), color.RGBA{90, 90, 90, 255})
	display.DrawF35Centered(img, display.Width/2, mhTimeY, 1, localDt.Format("3:04 PM MST"), color.RGBA{75, 75, 75, 255})
	display.DrawHLine(img, 0, mhSep2Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF35Centered(img, display.Width/2, mhSessY, 1, "-- "+sess+" --", col)
	display.DrawHLine(img, 0, mhSep3Y, display.Width, color.RGBA{40, 40, 40, 255})
	display.DrawF57Centered(img, display.Width/2, mhMsY, 3, fmt.Sprintf("%02d:%02d", mm, s), color.RGBA{255, 255, 255, 255})
	drawProgress(img, totalSecs, 3600, mhBarY)
}

func renderLive(img draw.Image, session f1Session) {
	flash := time.Now().Unix()%2 == 0
	var fg color.RGBA
	if flash {
		display.FillRectColor(img, 0, 0, display.Width, display.Height, color.RGBA{0, 55, 15, 255})
		fg = color.RGBA{0, 240, 70, 255}
	} else {
		display.FillRectColor(img, 0, 0, display.Width, display.Height, color.RGBA{0, 35, 10, 255})
		fg = color.RGBA{0, 180, 50, 255}
	}
	display.DrawF35Centered(img, display.Width/2, 68, 1, "SESSION", fg)
	display.DrawF57Centered(img, display.Width/2, 80, 1, "LIVE", fg)
	col := colorFor(session.SessionType)
	display.DrawF35Centered(img, display.Width/2, 98, 1, session.SessionType, col)
	display.DrawF35Centered(img, display.Width/2, 112, 1, abbrevRace(session.RaceName), color.RGBA{110, 110, 110, 255})
}

func renderLoading(img draw.Image, fetchErr string) {
	if fetchErr != "" {
		display.DrawF35Centered(img, display.Width/2, 88, 1, "SCHEDULE ERROR", color.RGBA{200, 60, 60, 255})
		msg := fetchErr
		if len(msg) > 20 {
			msg = msg[:20]
		}
		display.DrawF35Centered(img, display.Width/2, 100, 1, msg, color.RGBA{100, 40, 40, 255})
		return
	}
	display.DrawF35Centered(img, display.Width/2, 92, 1, "LOADING...", color.RGBA{60, 60, 60, 255})
}

// drawProgress renders the bottom progress bar, filling left-to-right as
// the session approaches.
func drawProgress(img draw.Image, remaining, total, barY int) {
	filledPx := int(float64(total-remaining) / float64(total) * float64(display.Width))
	display.FillRectColor(img, 0, barY, display.Width, 3, color.RGBA{15, 15, 15, 255})
	if filledPx > 0 {
		display.FillRectColor(img, 0, barY, filledPx, 3, color.RGBA{0, 180, 80, 255})
	}
}

func abbrevRace(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "Grand Prix", "GP"))
}

// nextSession returns the next upcoming or currently-live session, or nil.
// sessions must already be sorted by StartUTC ascending.
func (m *Module) nextSession(sessions []f1Session, now time.Time) *f1Session {
	m.mu.Lock()
	showAll := m.showAll
	m.mu.Unlock()

	for i := range sessions {
		s := &sessions[i]
		if !showAll && !s.IsMain {
			continue
		}
		end := s.StartUTC.Add(sessionDuration(s.SessionType))
		if now.Before(end) {
			return s
		}
	}
	return nil
}

// ── Data fetching ────────────────────────────────────────────────────────────

type jolpicaSessionTime struct {
	Date string `json:"date"`
	Time string `json:"time"`
}

type jolpicaRace struct {
	RaceName         string              `json:"raceName"`
	Date             string              `json:"date"`
	Time             string              `json:"time"`
	FirstPractice    *jolpicaSessionTime `json:"FirstPractice"`
	SecondPractice   *jolpicaSessionTime `json:"SecondPractice"`
	ThirdPractice    *jolpicaSessionTime `json:"ThirdPractice"`
	SprintShootout   *jolpicaSessionTime `json:"SprintShootout"`
	SprintQualifying *jolpicaSessionTime `json:"SprintQualifying"`
	Sprint           *jolpicaSessionTime `json:"Sprint"`
	Qualifying       *jolpicaSessionTime `json:"Qualifying"`
}

type jolpicaResponse struct {
	MRData struct {
		RaceTable struct {
			Races []jolpicaRace `json:"Races"`
		} `json:"RaceTable"`
	} `json:"MRData"`
}

func parseSessionTime(date, timeStr string) (time.Time, error) {
	timeStr = strings.TrimSuffix(timeStr, "Z")
	// No zone in the layout — Parse returns UTC, matching Python's
	// datetime.fromisoformat(...).replace(tzinfo=timezone.utc).
	return time.Parse("2006-01-02T15:04:05", date+"T"+timeStr)
}

func (m *Module) fetchSchedule() {
	now := time.Now().UTC()
	var all []f1Session
	all = append(all, m.fetchYear(now.Year())...)
	if now.Month() >= time.November {
		all = append(all, m.fetchYear(now.Year()+1)...)
	}

	cutoff := now.Add(-3 * time.Hour)
	var future []f1Session
	for _, s := range all {
		if !s.StartUTC.Before(cutoff) {
			future = append(future, s)
		}
	}
	sort.Slice(future, func(i, j int) bool { return future[i].StartUTC.Before(future[j].StartUTC) })

	m.mu.Lock()
	m.sessions = future
	if len(future) > 0 {
		m.fetchError = ""
	}
	m.mu.Unlock()
}

func (m *Module) fetchYear(year int) []f1Session {
	client := http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(fmt.Sprintf(jolpicaURLTmpl, year))
	if err != nil {
		m.recordFetchError(year, err)
		return nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		m.recordFetchError(year, err)
		return nil
	}
	if resp.StatusCode >= 400 {
		m.recordFetchError(year, fmt.Errorf("HTTP %d", resp.StatusCode))
		return nil
	}

	var data jolpicaResponse
	if err := json.Unmarshal(body, &data); err != nil {
		m.recordFetchError(year, err)
		return nil
	}

	var sessions []f1Session
	for _, race := range data.MRData.RaceTable.Races {
		for _, key := range sessionKeys {
			entry := key.get(race)
			if entry == nil {
				continue
			}
			dt, err := parseSessionTime(entry.Date, entry.Time)
			if err != nil {
				continue
			}
			sessions = append(sessions, f1Session{RaceName: race.RaceName, SessionType: key.label, IsMain: key.isMain, StartUTC: dt})
		}
		if dt, err := parseSessionTime(race.Date, race.Time); err == nil {
			sessions = append(sessions, f1Session{RaceName: race.RaceName, SessionType: "RACE", IsMain: true, StartUTC: dt})
		}
	}
	return sessions
}

func (m *Module) recordFetchError(year int, err error) {
	msg := err.Error()
	if strings.Contains(strings.ToLower(msg), "timeout") {
		msg = "TIMEOUT"
	} else if len(msg) > 20 {
		msg = msg[:20]
	}
	fmt.Printf("[f1_countdown] fetch error (%d): %v\n", year, err)

	m.mu.Lock()
	if len(m.sessions) == 0 {
		m.fetchError = msg
	}
	m.mu.Unlock()
}

// ── Config / status ──────────────────────────────────────────────────────────

func (m *Module) GetConfig() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string]any{"show_all_sessions": m.showAll}
}

func (m *Module) SetConfig(cfg map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := cfg["show_all_sessions"].(bool); ok {
		m.showAll = v
	}
}

func (m *Module) GetStatus() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()

	status := map[string]any{
		"sessions_loaded": len(m.sessions),
		"fetch_error":     nil,
		"next_race":       nil,
		"next_session":    nil,
	}
	if m.fetchError != "" {
		status["fetch_error"] = m.fetchError
	}
	if len(m.sessions) > 0 {
		status["next_race"] = m.sessions[0].RaceName
		status["next_session"] = m.sessions[0].SessionType
	}
	return status
}

func (m *Module) SetupFields() []modules.FieldDescriptor { return nil }
