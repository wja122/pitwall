// Package f1timing ports modules/f1_timing: a live F1 timing tower sourced
// from F1 MultiViewer's local GraphQL API.
//
// F1MV's response fields are loosely/inconsistently typed (numbers that are
// sometimes strings, optional nested objects), the same way Python's dict
// chains just shrug and .get() through it. This file navigates the raw
// payload as map[string]any with small accessor helpers rather than a
// rigid struct, deliberately mirroring that flexibility instead of
// guessing a schema that might not hold for every session type.
package f1timing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const gqlQuery = `{
  f1LiveTimingState {
    DriverList
    TimingData
    SessionInfo
    LapCount
    TrackStatus
    RaceControlMessages
    SessionStatus
    ExtrapolatedClock
  }
}`

var trackStatusMap = map[string]string{
	"1": "GREEN",
	"2": "YELLOW",
	"4": "SC",
	"5": "RED",
	"6": "VSC",
	"7": "VSC_ENDING",
}

var raceTypes = map[string]bool{"Race": true, "Sprint": true}

var carRe = regexp.MustCompile(`(?i)CAR\s+(\d+)`)

// SectorState is one sector's timing color state.
type SectorState struct {
	Value  string
	Purple bool // overall session fastest
	Green  bool // personal fastest (not overall)
}

// DriverRow is one driver's current standing.
type DriverRow struct {
	Number        string
	TLA           string
	Position      int
	TeamColor     color.RGBA
	DisplayTime   string // gap, lap time, PIT, OUT, or DNF
	FastestLap    bool   // purple box
	Investigating bool   // yellow box
	Penalty       bool   // red box
	InPit         bool
	PitOut        bool
	Retired       bool
	Sectors       []SectorState
}

// TimingState is one normalized snapshot of the live session.
type TimingState struct {
	SessionName         string
	Circuit             string
	SessionType         string // Race | Qualifying | Sprint | Practice
	CurrentLap          int
	TotalLaps           int
	TrackStatus         string // GREEN|YELLOW|SC|SC_ENDING|VSC|VSC_ENDING|RED
	Drivers             []DriverRow
	SessionEndTS        *float64 // unix seconds; nil when the clock isn't extrapolating
	TimeRemainingFrozen string
}

// TimerDisplay returns a live HH:MM:SS/MM:SS string, or "" if there's no
// session clock at all.
func (s *TimingState) TimerDisplay() string {
	if s.SessionEndTS != nil {
		return formatHMS(*s.SessionEndTS - nowUnix())
	}
	return s.TimeRemainingFrozen
}

func nowUnix() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// Client polls F1MV's GraphQL endpoint every 500ms and exposes a
// normalized TimingState.
type Client struct {
	url string

	mu    sync.Mutex
	state *TimingState
	err   string

	stopCh chan struct{}

	// Persists across polls — OverallFastest is only true for one update.
	fastestLapNum string
	// RCM state, updated incrementally as new messages arrive.
	rcmSeen       int
	investigating map[string]struct{}
	penalty       map[string]struct{}
}

// NewClient builds a client targeting the given F1MV host:port.
func NewClient(host string, port int) *Client {
	return &Client{
		url:           fmt.Sprintf("http://%s:%d/api/graphql", host, port),
		investigating: map[string]struct{}{},
		penalty:       map[string]struct{}{},
	}
}

// Start begins polling in the background.
func (c *Client) Start() {
	stop := make(chan struct{})
	c.mu.Lock()
	c.stopCh = stop
	c.mu.Unlock()
	go c.pollLoop(stop)
}

// Stop halts polling.
func (c *Client) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopCh != nil {
		close(c.stopCh)
		c.stopCh = nil
	}
}

// GetState returns the latest normalized state (nil if never successfully
// fetched) and the last error message (empty if the last fetch succeeded).
func (c *Client) GetState() (*TimingState, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, c.err
}

func (c *Client) pollLoop(stop chan struct{}) {
	c.fetch()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			c.fetch()
		}
	}
}

type timeouter interface{ Timeout() bool }

func (c *Client) fetch() {
	body, _ := json.Marshal(map[string]string{"query": gqlQuery})
	httpClient := http.Client{Timeout: 3 * time.Second}

	resp, err := httpClient.Post(c.url, "application/json", bytes.NewReader(body))
	if err != nil {
		if te, ok := err.(timeouter); ok && te.Timeout() {
			c.mu.Lock()
			c.err = "F1MV TIMEOUT"
			c.mu.Unlock()
			return
		}
		c.setErrorIfNoState(truncate(err.Error(), 28))
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		c.setErrorIfNoState(truncate(err.Error(), 28))
		return
	}
	if resp.StatusCode >= 400 {
		c.setErrorIfNoState(fmt.Sprintf("HTTP %d", resp.StatusCode))
		return
	}

	var payload struct {
		Data struct {
			F1LiveTimingState map[string]any `json:"f1LiveTimingState"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &payload); err != nil {
		c.setErrorIfNoState(truncate(err.Error(), 28))
		return
	}

	state := c.normalise(payload.Data.F1LiveTimingState)
	c.mu.Lock()
	c.state = state
	c.err = ""
	c.mu.Unlock()
}

func (c *Client) setErrorIfNoState(msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == nil {
		c.err = msg
	}
}

func (c *Client) processRCMs(msgs []map[string]any) {
	if c.rcmSeen > len(msgs) {
		c.rcmSeen = 0 // session changed underneath us — messages reset
	}
	for _, m := range msgs[c.rcmSeen:] {
		subcat := strOr(m, "SubCategory", "")
		text := strOr(m, "Message", "")
		nums := extractCarNumbers(text)

		switch {
		case subcat == "IncidentUnderInvestigation":
			for _, n := range nums {
				c.investigating[n] = struct{}{}
			}
		case subcat == "IncidentNoFurtherAction" || subcat == "IncidentNoted":
			for _, n := range nums {
				delete(c.investigating, n)
			}
		case strings.Contains(strings.ToUpper(text), "PENALTY") && len(nums) > 0:
			for _, n := range nums {
				delete(c.investigating, n)
				c.penalty[n] = struct{}{}
			}
		}
	}
	c.rcmSeen = len(msgs)
}

func extractCarNumbers(text string) []string {
	matches := carRe.FindAllStringSubmatch(text, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

func (c *Client) normalise(raw map[string]any) *TimingState {
	// ── Session metadata ──────────────────────────────────────────────
	info := mp(raw, "SessionInfo")
	circuit := strings.ToUpper(strOr(mp(mp(info, "Meeting"), "Circuit"), "ShortName", "?"))
	sessionType := strOr(info, "Type", "Race")
	sessionName := strings.ToUpper(strOr(info, "Name", sessionType))

	lap := mp(raw, "LapCount")
	currentLap := intOr(lap, "CurrentLap", 0)
	totalLaps := intOr(lap, "TotalLaps", 0)

	tsCode := strOr(mp(raw, "TrackStatus"), "Status", "1")
	trackStatus, ok := trackStatusMap[tsCode]
	if !ok {
		trackStatus = "GREEN"
	}

	// ── Session clock ────────────────────────────────────────────────
	// ExtrapolatedClock.Remaining is HH:MM:SS as of ExtrapolatedClock.Utc.
	// When Extrapolating is true the clock is running, so anchor an
	// absolute end timestamp and let the renderer tick down off wall time
	// — the 500ms poll cadence would otherwise stutter the seconds digit.
	ec := mp(raw, "ExtrapolatedClock")
	remainingSecs := parseHMS(strOr(ec, "Remaining", ""))
	extrapolating := boolOr(ec, "Extrapolating", false)
	anchorTS := parseUTC(strOr(ec, "Utc", ""))

	var sessionEndTS *float64
	timeRemainingFrozen := ""
	if remainingSecs != nil {
		if extrapolating {
			base := nowUnix()
			if anchorTS != nil {
				base = *anchorTS
			}
			end := base + *remainingSecs
			sessionEndTS = &end
		} else {
			timeRemainingFrozen = formatHMS(*remainingSecs)
		}
	}

	// Race control messages (SC ending, investigations, penalties).
	msgsAny, _ := mp(raw, "RaceControlMessages")["Messages"].([]any)
	msgs := make([]map[string]any, 0, len(msgsAny))
	for _, mAny := range msgsAny {
		if m, ok := mAny.(map[string]any); ok {
			msgs = append(msgs, m)
		}
	}
	c.processRCMs(msgs)

	if trackStatus == "SC" {
		start := len(msgs) - 10
		if start < 0 {
			start = 0
		}
		last10 := msgs[start:]
		for i := len(last10) - 1; i >= 0; i-- {
			if strings.Contains(strOr(last10[i], "Message", ""), "SAFETY CAR IN THIS LAP") {
				trackStatus = "SC_ENDING"
				break
			}
		}
	}

	// ── Drivers ──────────────────────────────────────────────────────
	driverList := mp(raw, "DriverList")
	timingLines := mp(mp(raw, "TimingData"), "Lines")
	isRace := raceTypes[sessionType]

	rows := make([]DriverRow, 0, len(driverList))
	for num, dinfoAny := range driverList {
		dinfo, _ := dinfoAny.(map[string]any)
		tl := mp(timingLines, num)
		mv := mp(tl, "MVStatus")

		position := firstTruthyInt(tl, []string{"Line", "Position"}, 99)
		tla := strOr(dinfo, "Tla", num)
		teamColor := parseColor(strOr(dinfo, "TeamColour", "AAAAAA"))
		inPit := boolOr(mv, "InPit", false) || boolOr(tl, "InPit", false)
		pitOut := boolOr(mv, "PitOut", false) || boolOr(tl, "PitOut", false) || boolOr(mv, "Outlap", false)
		retired := boolOr(mv, "Retired", false) || boolOr(tl, "Retired", false) || boolOr(mv, "KnockedOut", false)

		lastLap := mp(tl, "LastLapTime")
		bestLap := mp(tl, "BestLapTime")

		var displayTime string
		switch {
		case retired:
			displayTime = "DNF"
		case inPit:
			displayTime = "PIT"
		case pitOut:
			displayTime = "OUT"
		case isRace:
			if position == 1 {
				displayTime = strOr(lastLap, "Value", "")
				if displayTime == "" {
					displayTime = strOr(bestLap, "Value", "")
				}
			} else {
				displayTime = strOr(tl, "GapToLeader", "")
			}
		default:
			displayTime = strOr(bestLap, "Value", "")
			if displayTime == "" {
				displayTime = strOr(lastLap, "Value", "")
			}
		}

		sectorsAny, _ := tl["Sectors"].([]any)
		sectors := make([]SectorState, 0, 3)
		for i, sAny := range sectorsAny {
			if i >= 3 {
				break
			}
			sMap, _ := sAny.(map[string]any)
			sectors = append(sectors, parseSector(sMap))
		}
		for len(sectors) < 3 {
			sectors = append(sectors, SectorState{})
		}

		// Latch OverallFastest: it's only true for the one poll it fires
		// on, so remember who holds it until someone else does.
		if boolOr(lastLap, "OverallFastest", false) {
			c.fastestLapNum = num
		}

		_, isInvestigating := c.investigating[num]
		_, hasPenalty := c.penalty[num]

		rows = append(rows, DriverRow{
			Number:        num,
			TLA:           tla,
			Position:      position,
			TeamColor:     teamColor,
			DisplayTime:   displayTime,
			Investigating: isInvestigating,
			Penalty:       hasPenalty,
			InPit:         inPit,
			PitOut:        pitOut,
			Retired:       retired,
			Sectors:       sectors,
		})
	}

	if c.fastestLapNum != "" {
		for i := range rows {
			if rows[i].Number == c.fastestLapNum {
				rows[i].FastestLap = true
				break
			}
		}
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].Position < rows[j].Position })

	return &TimingState{
		SessionName:         sessionName,
		Circuit:             circuit,
		SessionType:         sessionType,
		CurrentLap:          currentLap,
		TotalLaps:           totalLaps,
		TrackStatus:         trackStatus,
		Drivers:             rows,
		SessionEndTS:        sessionEndTS,
		TimeRemainingFrozen: timeRemainingFrozen,
	}
}

// ── Field parsing helpers ───────────────────────────────────────────────────

func parseColor(hex string) color.RGBA {
	h := strings.ToUpper(strings.TrimPrefix(hex, "#"))
	if len(h) != 6 {
		return color.RGBA{180, 180, 180, 255}
	}
	r, err1 := strconv.ParseUint(h[0:2], 16, 8)
	g, err2 := strconv.ParseUint(h[2:4], 16, 8)
	b, err3 := strconv.ParseUint(h[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return color.RGBA{180, 180, 180, 255}
	}
	return color.RGBA{uint8(r), uint8(g), uint8(b), 255}
}

// parseHMS parses "HH:MM:SS" or "MM:SS" into seconds, or nil on failure.
func parseHMS(s string) *float64 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ":")
	switch len(parts) {
	case 3:
		h, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		sec, err3 := strconv.ParseFloat(parts[2], 64)
		if err1 != nil || err2 != nil || err3 != nil {
			return nil
		}
		v := float64(h)*3600 + float64(m)*60 + sec
		return &v
	case 2:
		m, err1 := strconv.Atoi(parts[0])
		sec, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 != nil || err2 != nil {
			return nil
		}
		v := float64(m)*60 + sec
		return &v
	default:
		return nil
	}
}

// parseUTC parses an ISO-8601 UTC timestamp into epoch seconds, or nil on failure.
func parseUTC(s string) *float64 {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "Z")
	t, err := time.Parse("2006-01-02T15:04:05.999999999", s)
	if err != nil {
		return nil
	}
	v := float64(t.UTC().UnixNano()) / 1e9
	return &v
}

func formatHMS(seconds float64) string {
	secs := int(seconds)
	if secs < 0 {
		secs = 0
	}
	h := secs / 3600
	rem := secs % 3600
	m := rem / 60
	s := rem % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func parseSector(s map[string]any) SectorState {
	overall := boolOr(s, "OverallFastest", false)
	return SectorState{
		Value:  strOr(s, "Value", ""),
		Purple: overall,
		Green:  boolOr(s, "PersonalFastest", false) && !overall,
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ── Dynamic JSON navigation helpers ─────────────────────────────────────────
//
// F1MV's payload is loosely typed enough (fields present-or-not, numbers
// that are sometimes strings) that a rigid struct would be more fragile
// than useful — these mirror Python's dict.get(key, default) chains.

func mp(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return map[string]any{}
}

func strOr(m map[string]any, key, fallback string) string {
	if v, ok := m[key].(string); ok && v != "" {
		return v
	}
	return fallback
}

func boolOr(m map[string]any, key string, fallback bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return fallback
}

func intOr(m map[string]any, key string, fallback int) int {
	v, ok := m[key]
	if !ok {
		return fallback
	}
	return numAsInt(v, fallback)
}

func numAsInt(v any, fallback int) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case string:
		if n, err := strconv.Atoi(t); err == nil {
			return n
		}
	}
	return fallback
}

// firstTruthyInt mirrors Python's `int(d.get(k1) or d.get(k2) or fallback)`:
// the first key present with a non-zero value wins.
func firstTruthyInt(m map[string]any, keys []string, fallback int) int {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if n := numAsInt(v, 0); n != 0 {
				return n
			}
		}
	}
	return fallback
}
