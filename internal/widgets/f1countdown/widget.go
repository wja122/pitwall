// Package f1countdown ports widgets/f1_countdown/widget.py: a compact
// next-session countdown for a Home module slot. Independent of
// internal/modules/f1countdown — same duplication Python has between the
// full module and this widget.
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
	"pitwall/internal/widgets"
)

const (
	jolpicaURLTmpl = "https://api.jolpi.ca/ergast/f1/%d/races.json"
	pollInterval   = 4 * time.Hour
)

type sessionKey struct {
	label string
	get   func(r jolpicaRace) *jolpicaSessionTime
}

var sessionKeys = []sessionKey{
	{"FP1", func(r jolpicaRace) *jolpicaSessionTime { return r.FirstPractice }},
	{"FP2", func(r jolpicaRace) *jolpicaSessionTime { return r.SecondPractice }},
	{"FP3", func(r jolpicaRace) *jolpicaSessionTime { return r.ThirdPractice }},
	{"SPRINT QUAL", func(r jolpicaRace) *jolpicaSessionTime { return r.SprintShootout }},
	{"SPRINT QUAL", func(r jolpicaRace) *jolpicaSessionTime { return r.SprintQualifying }},
	{"SPRINT", func(r jolpicaRace) *jolpicaSessionTime { return r.Sprint }},
	{"QUALIFYING", func(r jolpicaRace) *jolpicaSessionTime { return r.Qualifying }},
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

var defaultColor = color.RGBA{160, 160, 160, 255}

var sessionDurationMin = map[string]int{
	"FP1": 90, "FP2": 90, "FP3": 90,
	"SPRINT QUAL": 50, "QUALIFYING": 65,
	"SPRINT": 35, "RACE": 125,
}

func sessionDuration(sessionType string) time.Duration {
	m, ok := sessionDurationMin[sessionType]
	if !ok {
		m = 90
	}
	return time.Duration(m) * time.Minute
}

func colorFor(sessionType string) color.RGBA {
	if c, ok := sessionColor[sessionType]; ok {
		return c
	}
	return defaultColor
}

func rgba(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

func init() {
	widgets.Register("f1_countdown", "Next F1 session countdown", []int{55, 111}, func(cfg map[string]any) widgets.Widget {
		return &Widget{}
	})
}

type session struct {
	RaceName    string
	SessionType string
	StartUTC    time.Time
}

// Widget is the compact F1 countdown widget.
type Widget struct {
	mu       sync.Mutex
	sessions []session
	err      string
	stopCh   chan struct{}
}

func (w *Widget) Name() string            { return "f1_countdown" }
func (w *Widget) Description() string     { return "Next F1 session countdown" }
func (w *Widget) SupportedHeights() []int { return []int{55, 111} }

func (w *Widget) Start() {
	stop := make(chan struct{})
	w.mu.Lock()
	w.stopCh = stop
	w.mu.Unlock()
	go w.loop(stop)
}

func (w *Widget) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopCh != nil {
		close(w.stopCh)
		w.stopCh = nil
	}
}

func (w *Widget) loop(stop chan struct{}) {
	w.fetch()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			w.fetch()
		}
	}
}

// ── Rendering ────────────────────────────────────────────────────────────────

func (w *Widget) Render(img draw.Image, x, y, wid, h int) {
	cx := x + wid/2
	now := time.Now().UTC()

	w.mu.Lock()
	sessions := append([]session(nil), w.sessions...)
	errMsg := w.err
	w.mu.Unlock()

	if len(sessions) == 0 {
		msg := errMsg
		if msg == "" {
			msg = "LOADING..."
		}
		display.DrawF35Centered(img, cx, y+h/2-2, 1, msg, rgba(60, 60, 60))
		return
	}

	var target *session
	for i := range sessions {
		if now.Before(sessions[i].StartUTC.Add(sessionDuration(sessions[i].SessionType))) {
			target = &sessions[i]
			break
		}
	}
	if target == nil {
		display.DrawF35Centered(img, cx, y+h/2-2, 1, "SEASON COMPLETE", rgba(50, 50, 50))
		return
	}

	totalS := int(target.StartUTC.Sub(now).Seconds())
	col := colorFor(target.SessionType)
	race := abbrev(target.RaceName)
	sess := target.SessionType
	localDt := target.StartUTC.Local()

	if h >= 90 {
		renderTall(img, x, y, wid, h, cx, race, sess, col, totalS, localDt)
	} else {
		renderCompact(img, x, y, wid, h, cx, race, sess, col, totalS, localDt)
	}
}

func renderCompact(img draw.Image, x, y, wid, h, cx int, race, sess string, col color.RGBA, totalS int, localDt time.Time) {
	if totalS < 0 {
		display.DrawF35Centered(img, cx, y+3, 1, "LIVE NOW", rgba(0, 200, 60))
		display.DrawF35Centered(img, cx, y+11, 1, sess, col)
		display.DrawHLine(img, x, y+18, wid, rgba(22, 22, 22))
		display.DrawF35Centered(img, cx, y+22, 1, race, rgba(130, 130, 130))
		return
	}

	display.DrawF35Centered(img, cx, y+3, 1, race, rgba(140, 140, 140))
	display.DrawHLine(img, x, y+10, wid, rgba(22, 22, 22))
	display.DrawF35Centered(img, cx, y+13, 1, sess, col)

	var countdown string
	switch {
	case totalS >= 86400:
		d := totalS / 86400
		hh := (totalS % 86400) / 3600
		countdown = fmt.Sprintf("%dD %02dH", d, hh)
	case totalS >= 3600:
		hh := totalS / 3600
		mm := (totalS % 3600) / 60
		countdown = fmt.Sprintf("%02d:%02d:%02d", hh, mm, totalS%60)
	default:
		mm := totalS / 60
		countdown = fmt.Sprintf("%02d:%02d", mm, totalS%60)
	}

	display.DrawF57Centered(img, cx, y+21, 2, countdown, rgba(255, 255, 255))
	dateStr := strings.ToUpper(localDt.Format("Mon 2 Jan  3:04 PM"))
	display.DrawF35Centered(img, cx, y+37, 1, dateStr, rgba(60, 60, 60))
	display.DrawHLine(img, x, y+h-2, wid, rgba(22, 22, 22))
}

func renderTall(img draw.Image, x, y, wid, h, cx int, race, sess string, col color.RGBA, totalS int, localDt time.Time) {
	if totalS < 0 {
		display.DrawF35Centered(img, cx, y+10, 1, "SESSION LIVE", rgba(0, 220, 70))
		display.DrawF35Centered(img, cx, y+22, 1, sess, col)
		display.DrawF35Centered(img, cx, y+34, 1, race, rgba(110, 110, 110))
		return
	}

	display.DrawF35Centered(img, cx, y+5, 1, race, rgba(150, 150, 150))
	display.DrawHLine(img, x, y+13, wid, rgba(22, 22, 22))
	display.DrawF35Centered(img, cx, y+17, 1, "-- "+sess+" --", col)
	display.DrawHLine(img, x, y+25, wid, rgba(22, 22, 22))

	switch {
	case totalS >= 86400:
		d := totalS / 86400
		hh := (totalS % 86400) / 3600
		display.DrawF57Centered(img, cx, y+32, 3, fmt.Sprintf("%d", d), rgba(255, 255, 255))
		display.DrawF35Centered(img, cx, y+57, 1, fmt.Sprintf("DAYS  %02dH REMAINING", hh), rgba(70, 70, 70))
	case totalS >= 3600:
		hh := totalS / 3600
		mm := (totalS % 3600) / 60
		display.DrawF57Centered(img, cx, y+32, 2, fmt.Sprintf("%02d:%02d:%02d", hh, mm, totalS%60), rgba(255, 255, 255))
		display.DrawF35Centered(img, cx, y+50, 1, "HOURS REMAINING", rgba(70, 70, 70))
	default:
		mm := totalS / 60
		display.DrawF57Centered(img, cx, y+32, 3, fmt.Sprintf("%02d:%02d", mm, totalS%60), rgba(255, 255, 255))
		display.DrawF35Centered(img, cx, y+57, 1, "MINUTES REMAINING", rgba(70, 70, 70))
	}

	display.DrawHLine(img, x, y+65, wid, rgba(22, 22, 22))
	dateStr := strings.ToUpper(localDt.Format("Mon 2 Jan  3:04 PM MST"))
	display.DrawF35Centered(img, cx, y+69, 1, dateStr, rgba(65, 65, 65))
	display.DrawHLine(img, x, y+h-2, wid, rgba(22, 22, 22))
}

func abbrev(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "Grand Prix", "GP"))
}

// ── Data fetch ───────────────────────────────────────────────────────────────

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
	return time.Parse("2006-01-02T15:04:05", date+"T"+timeStr)
}

func (w *Widget) fetch() {
	now := time.Now().UTC()
	var all []session
	all = append(all, w.fetchYear(now.Year())...)
	if now.Month() >= time.November {
		all = append(all, w.fetchYear(now.Year()+1)...)
	}

	cutoff := now.Add(-3 * time.Hour)
	var future []session
	for _, s := range all {
		if !s.StartUTC.Before(cutoff) {
			future = append(future, s)
		}
	}
	sort.Slice(future, func(i, j int) bool { return future[i].StartUTC.Before(future[j].StartUTC) })

	w.mu.Lock()
	w.sessions = future
	if len(future) > 0 {
		w.err = ""
	}
	w.mu.Unlock()
}

func (w *Widget) fetchYear(year int) []session {
	client := http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(fmt.Sprintf(jolpicaURLTmpl, year))
	if err != nil {
		w.recordFetchError(year, err)
		return nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		w.recordFetchError(year, err)
		return nil
	}
	if resp.StatusCode >= 400 {
		w.recordFetchError(year, fmt.Errorf("HTTP %d", resp.StatusCode))
		return nil
	}

	var data jolpicaResponse
	if err := json.Unmarshal(body, &data); err != nil {
		w.recordFetchError(year, err)
		return nil
	}

	var out []session
	for _, race := range data.MRData.RaceTable.Races {
		for _, key := range sessionKeys {
			entry := key.get(race)
			if entry == nil {
				continue
			}
			if dt, err := parseSessionTime(entry.Date, entry.Time); err == nil {
				out = append(out, session{RaceName: race.RaceName, SessionType: key.label, StartUTC: dt})
			}
		}
		if dt, err := parseSessionTime(race.Date, race.Time); err == nil {
			out = append(out, session{RaceName: race.RaceName, SessionType: "RACE", StartUTC: dt})
		}
	}
	return out
}

func (w *Widget) recordFetchError(year int, err error) {
	msg := err.Error()
	if len(msg) > 20 {
		msg = msg[:20]
	}
	fmt.Printf("[widget:f1_countdown] fetch error (%d): %v\n", year, err)

	w.mu.Lock()
	if len(w.sessions) == 0 {
		w.err = msg
	}
	w.mu.Unlock()
}
