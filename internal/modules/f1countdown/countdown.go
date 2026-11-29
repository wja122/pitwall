package f1countdown

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"pitwall/internal/display"
	"pitwall/internal/modules"
	"pitwall/internal/modules/common"
	"sort"
	"strings"
	"sync"
	"time"
)

type settings struct {
	All       bool `json:"show_all_sessions"`
	FrameRate int  `json:"fps"`
}
type Session struct {
	Race, Kind string
	Main       bool
	Start      time.Time
}

var durations = map[string]time.Duration{"FP1": 90 * time.Minute, "FP2": 90 * time.Minute, "FP3": 90 * time.Minute, "SPRINT QUAL": 50 * time.Minute, "QUALIFYING": 65 * time.Minute, "SPRINT": 35 * time.Minute, "RACE": 125 * time.Minute}
var colors = map[string]color.RGBA{"FP1": common.RGB(0, 110, 200), "FP2": common.RGB(0, 110, 200), "FP3": common.RGB(0, 110, 200), "QUALIFYING": common.RGB(220, 180, 0), "SPRINT QUAL": common.RGB(200, 100, 0), "SPRINT": common.RGB(220, 130, 0), "RACE": common.RGB(210, 30, 30)}

type Countdown struct {
	cfg      settings
	worker   common.Worker
	mu       sync.RWMutex
	sessions []Session
	err      string
	loaded   bool
	client   *http.Client
	endpoint string
}

func Spec() modules.Spec {
	return modules.Spec{Name: "f1_countdown", Description: "Countdown to next F1 session", DefaultFPS: 1, Fields: []modules.Field{}, New: New}
}
func New(raw json.RawMessage) (modules.Module, error) {
	cfg := settings{true, 1}
	if err := common.Decode(raw, &cfg); err != nil {
		return nil, err
	}
	if err := common.ValidateFPS(cfg.FrameRate); err != nil {
		return nil, err
	}
	return &Countdown{cfg: cfg, client: &http.Client{Timeout: 15 * time.Second}, endpoint: "https://api.jolpi.ca/ergast/f1/%d/races.json?limit=100"}, nil
}
func (c *Countdown) Start(ctx context.Context) { c.worker.Start(ctx, 4*time.Hour, c.fetch) }
func (c *Countdown) Stop()                     { c.worker.Stop() }
func (c *Countdown) FPS() int                  { return c.cfg.FrameRate }
func (c *Countdown) Config() map[string]any {
	return map[string]any{"show_all_sessions": c.cfg.All, "fps": c.cfg.FrameRate}
}
func (c *Countdown) snapshot() ([]Session, string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sessions, c.err, c.loaded
}

// Prime lets the automation monitor hand the fallback display its already
// loaded calendar before the countdown worker makes its own refresh request.
func (c *Countdown) Prime(sessions []Session) {
	if len(sessions) == 0 {
		return
	}
	c.mu.Lock()
	c.sessions = append([]Session(nil), sessions...)
	c.loaded = true
	c.mu.Unlock()
}
func (c *Countdown) next(now time.Time) *Session {
	sessions, _, _ := c.snapshot()
	for _, s := range sessions {
		if (c.cfg.All || s.Main) && now.Before(s.Start.Add(durations[s.Kind])) {
			v := s
			return &v
		}
	}
	return nil
}
func (c *Countdown) Status() map[string]any {
	sessions, err, _ := c.snapshot()
	s := c.next(time.Now())
	result := map[string]any{"sessions_loaded": len(sessions), "fetch_error": common.Nullable(err), "next_race": nil, "next_session": nil}
	if s != nil {
		result["next_race"] = s.Race
		result["next_session"] = s.Kind
	}
	return result
}
func parseSchedule(raw []byte) ([]Session, error) {
	var response struct {
		MRData struct {
			RaceTable struct{ Races []map[string]json.RawMessage }
		}
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	if response.MRData.RaceTable.Races == nil {
		return nil, fmt.Errorf("INVALID SCHEDULE")
	}
	sessions := []Session{}
	keys := []struct {
		Key, Label string
		Main       bool
	}{{"FirstPractice", "FP1", false}, {"SecondPractice", "FP2", false}, {"ThirdPractice", "FP3", false}, {"SprintShootout", "SPRINT QUAL", true}, {"SprintQualifying", "SPRINT QUAL", true}, {"Sprint", "SPRINT", true}, {"Qualifying", "QUALIFYING", true}, {"", "RACE", true}}
	for _, race := range response.MRData.RaceTable.Races {
		var name string
		_ = json.Unmarshal(race["raceName"], &name)
		seen := map[string]bool{}
		for _, k := range keys {
			entry := race
			if k.Key != "" {
				entry = nil
				if err := json.Unmarshal(race[k.Key], &entry); err != nil || entry == nil {
					continue
				}
			}
			var date, clock string
			_ = json.Unmarshal(entry["date"], &date)
			_ = json.Unmarshal(entry["time"], &clock)
			if clock == "" {
				continue
			}
			t, err := time.Parse(time.RFC3339, date+"T"+clock)
			if err != nil {
				continue
			}
			id := k.Label + t.String()
			if seen[id] {
				continue
			}
			seen[id] = true
			sessions = append(sessions, Session{name, k.Label, k.Main, t})
		}
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].Start.Before(sessions[j].Start) })
	return sessions, nil
}

// ParseSchedule exposes the same calendar used by the countdown display to
// other Go services, including automations.
func ParseSchedule(raw []byte) ([]Session, error) { return parseSchedule(raw) }

// ExpectedEnd is a fallback when the live timing feed has no finish signal.
func (s Session) ExpectedEnd() time.Time { return s.Start.Add(durations[s.Kind]) }
func (c *Countdown) fetch(ctx context.Context) {
	now := time.Now().UTC()
	years := []int{now.Year()}
	if now.Month() >= 11 {
		years = append(years, now.Year()+1)
	}
	var all []Session
	message := ""
	for _, year := range years {
		var raw json.RawMessage
		err := common.JSON(ctx, c.client, "GET", fmt.Sprintf(c.endpoint, year), nil, &raw)
		if err == nil {
			var ss []Session
			ss, err = parseSchedule(raw)
			all = append(all, ss...)
		}
		if err != nil {
			message = err.Error()
		}
	}
	if ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = message
	if message != "" {
		if len(all) == 0 {
			return
		} // preserve cached years if one annual fetch fails
		seen := map[string]bool{}
		for _, s := range all {
			seen[s.Race+s.Kind+s.Start.String()] = true
		}
		for _, s := range c.sessions {
			if !seen[s.Race+s.Kind+s.Start.String()] {
				all = append(all, s)
			}
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
	c.sessions = all
	c.loaded = true
}
func abbrev(s string) string { return common.Trim(strings.ReplaceAll(s, "Grand Prix", "GP"), 32) }
func countdown(seconds int) string {
	if seconds >= 86400 {
		return fmt.Sprintf("%dD %02dH", seconds/86400, (seconds%86400)/3600)
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}
func (c *Countdown) Render(img draw.Image, now time.Time) {
	target := c.next(now)
	if target == nil {
		_, err, loaded := c.snapshot()
		message := "LOADING..."
		if loaded {
			message = "NO SESSIONS FOUND"
		}
		if err != "" {
			message = "SCHEDULE ERROR: " + err
		}
		common.Small(img, 64, 92, common.Trim(message, 32), common.Dim)
		return
	}
	s := *target
	secs := int(s.Start.Sub(now).Seconds())
	col := colors[s.Kind]
	race := abbrev(s.Race)
	local := s.Start.Local()
	if !now.Before(s.Start) {
		bg := common.RGB(0, 35, 10)
		if now.Unix()%2 == 0 {
			bg = common.RGB(0, 55, 15)
		}
		display.FillRect(img, img.Bounds(), bg)
		common.Small(img, 64, 68, "SESSION", common.RGB(0, 240, 70))
		common.Text(img, 64, 80, 1, "LIVE", common.RGB(0, 240, 70))
		common.Small(img, 64, 98, s.Kind, col)
		common.Small(img, 64, 112, race, common.Dim)
		return
	}
	common.Small(img, 64, 8, race, common.RGB(180, 180, 180))
	common.Line(img, 17, common.RGB(40, 40, 40))
	if secs >= 86400 {
		common.Small(img, 64, 22, "-- "+s.Kind+" --", col)
		common.Line(img, 31, common.RGB(40, 40, 40))
		common.Text(img, 64, 46, 4, fmt.Sprint(secs/86400), common.White)
		common.Small(img, 64, 82, "DAYS", common.Dim)
		common.Line(img, 100, common.RGB(40, 40, 40))
		common.Small(img, 64, 108, local.Format("Mon 02 Jan"), common.Dim)
		common.Small(img, 64, 118, local.Format("3:04 PM MST"), common.Dim)
		return
	}
	common.Small(img, 64, 22, local.Format("Mon 02 Jan"), common.Dim)
	common.Small(img, 64, 30, local.Format("3:04 PM MST"), common.Dim)
	common.Line(img, 38, common.RGB(40, 40, 40))
	common.Small(img, 64, 44, "-- "+s.Kind+" --", col)
	common.Line(img, 53, common.RGB(40, 40, 40))
	scale, total := 3, 3600
	if secs >= 3600 {
		scale, total = 2, 86400
	}
	common.Text(img, 64, 68, scale, countdown(secs), common.White)
	display.FillRect(img, image.Rect(0, 188, 128, 191), common.RGB(15, 15, 15))
	display.FillRect(img, image.Rect(0, 188, (total-secs)*128/total, 191), common.RGB(0, 180, 80))
}
func (c *Countdown) RenderWidget(img draw.Image, now time.Time) {
	h := img.Bounds().Dy()
	s := c.next(now)
	if s == nil {
		_, err, loaded := c.snapshot()
		msg := "LOADING..."
		if loaded {
			msg = "SEASON COMPLETE"
		}
		if err != "" {
			msg = err
		}
		common.Small(img, 64, h/2-2, common.Trim(msg, 32), common.Dim)
		return
	}
	secs := int(s.Start.Sub(now).Seconds())
	col := colors[s.Kind]
	display.DrawSmallText(img, 7, 5, "NEXT UP", common.RGB(245, 78, 75))
	display.DrawSmallText(img, 94, 5, "F1", common.Dim)
	display.DrawText(img, 7, 17, 1, common.Trim(abbrev(s.Race), 19), common.White)
	display.DrawSmallText(img, 7, 29, s.Kind, col)
	left := "LIVE NOW"
	if secs >= 0 {
		left = countdown(secs)
	}
	display.DrawText(img, 7, 40, 2, left, common.White)
	display.DrawSmallText(img, 7, 59, s.Start.Local().Format("Mon 3:04 PM MST"), common.Dim)
}
