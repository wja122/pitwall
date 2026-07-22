// Package weather ports modules/weather/module.py: current conditions +
// 3-day forecast from the National Weather Service, plus active alerts
// with a full-screen takeover for dangerous ones.
//
// Fixes a real bug found in the Python original: _fetch_nws_alerts()
// constructed WeatherAlert(...) without damage_threat/pds, both required
// positional fields with no defaults — meaning every alert fetch raised
// TypeError at runtime whenever NWS had active alerts. Populated here from
// the alert's `parameters` object, defaulting to ""/false when absent.
package weather

import (
	"encoding/json"
	"fmt"
	"image/color"
	"image/draw"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"pitwall/internal/display"
	"pitwall/internal/modules"
)

const (
	nwsPointsURLTmpl = "https://api.weather.gov/points/%v,%v"
	nwsAlertsURL     = "https://api.weather.gov/alerts/active"
	weatherInterval  = 10 * time.Minute
	alertsInterval   = 2 * time.Minute
	nwsTimeout       = 30 * time.Second
	nwsUserAgent     = "pitwall/1.0 (github.com/pitwall)"
)

func cToF(c float64) float64       { return c*9/5 + 32 }
func kmhToMph(kmh float64) float64 { return kmh * 0.621371 }

func compass(deg int) string {
	dirs := [8]string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
	idx := int(math.Round(float64(deg)/45)) % 8
	if idx < 0 {
		idx += 8
	}
	return dirs[idx]
}

func roundInt(f float64) int { return int(math.Round(f)) }

// ── Data model ───────────────────────────────────────────────────────────────

// DailyForecast is one day's high/low/condition.
type DailyForecast struct {
	DT        int64 // unix seconds
	TempMin   float64
	TempMax   float64
	Condition string
}

// WeatherAlert is one active NWS alert.
type WeatherAlert struct {
	Event        string
	Severity     string
	Urgency      string
	Headline     string
	Expires      string
	DamageThreat string
	PDS          bool
	Certainty    string
}

// WeatherData is one snapshot of current conditions + forecast.
type WeatherData struct {
	Temp           float64
	Condition      string
	FeelsLike      float64
	TempHigh       float64
	TempLow        float64
	WindSpeed      float64
	WindDeg        int
	Humidity       int
	FetchTime      time.Time
	DailyForecasts []DailyForecast
	Alerts         []WeatherAlert
	Err            string
}

var setupFields = []modules.FieldDescriptor{
	{
		Key: "lat", Label: "Latitude", Type: "number", Required: true,
		Placeholder: "40.4406", Hint: "Decimal degrees — find yours at maps.google.com", Step: "any",
	},
	{
		Key: "lon", Label: "Longitude", Type: "number", Required: true,
		Placeholder: "-79.9959", Step: "any",
	},
	{
		Key: "units", Label: "Units", Type: "select", Required: false, Default: "imperial",
		Options: []modules.SelectOption{
			{Value: "imperial", Label: "Imperial (°F, mph)"},
			{Value: "metric", Label: "Metric (°C, km/h)"},
		},
	},
}

func init() {
	modules.Register("weather", "Current conditions, 3-day forecast, and weather alerts", 10, setupFields, func(cfg map[string]any) modules.Module {
		return newModule(cfg)
	})
}

// Module is the weather module.
type Module struct {
	mu    sync.Mutex
	lat   *float64
	lon   *float64
	units string

	forecastURL string
	stationsURL string

	data   *WeatherData
	alerts []WeatherAlert

	stopCh chan struct{}

	tickerX       float64
	takeoverSince time.Time // zero value = not in takeover
}

func newModule(cfg map[string]any) *Module {
	m := &Module{units: "imperial", tickerX: float64(display.Width)}
	if v, ok := cfg["lat"]; ok {
		m.lat = toFloatPtr(v)
	}
	if v, ok := cfg["lon"]; ok {
		m.lon = toFloatPtr(v)
	}
	if v, ok := cfg["units"].(string); ok && v != "" {
		m.units = v
	}
	return m
}

func toFloatPtr(v any) *float64 {
	switch t := v.(type) {
	case float64:
		return &t
	case string:
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return &f
		}
	}
	return nil
}

func (m *Module) Name() string { return "weather" }
func (m *Module) Description() string {
	return "Current conditions, 3-day forecast, and weather alerts"
}
func (m *Module) DefaultFPS() int { return 10 }

// ── Lifecycle ────────────────────────────────────────────────────────────────

func (m *Module) Start() {
	m.mu.Lock()
	if m.lat == nil || m.lon == nil {
		m.mu.Unlock()
		log.Println("[weather] lat/lon not configured — fetch disabled")
		return
	}
	stop := make(chan struct{})
	m.stopCh = stop
	m.mu.Unlock()

	go m.weatherLoop(stop)
	go m.alertsLoop(stop)
}

func (m *Module) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
}

func (m *Module) weatherLoop(stop chan struct{}) {
	m.fetchNWSWeather()
	ticker := time.NewTicker(weatherInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			m.fetchNWSWeather()
		}
	}
}

func (m *Module) alertsLoop(stop chan struct{}) {
	m.fetchNWSAlerts()
	ticker := time.NewTicker(alertsInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			m.fetchNWSAlerts()
		}
	}
}

// ── Rendering ────────────────────────────────────────────────────────────────

const (
	headerH = 12  // y 0-11
	midY    = 96  // divider between current and forecast
	footerY = 180 // y 180-191
)

var colCX = [3]int{21, 64, 107} // forecast column centres

func rgba(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

func (m *Module) Render(img draw.Image) {
	m.mu.Lock()
	data := m.data
	alerts := append([]WeatherAlert(nil), m.alerts...)
	m.mu.Unlock()

	var warning *WeatherAlert
	for i := range alerts {
		if isTakeoverAlert(&alerts[i]) {
			warning = &alerts[i]
			break
		}
	}

	if warning != nil {
		m.mu.Lock()
		if m.takeoverSince.IsZero() {
			m.takeoverSince = time.Now()
		}
		since := m.takeoverSince
		m.mu.Unlock()

		if time.Since(since) < 60*time.Second {
			m.drawWarningTakeover(img, warning, since)
			return
		}
	} else {
		m.mu.Lock()
		m.takeoverSince = time.Time{}
		m.mu.Unlock()
	}

	now := time.Now()
	drawHeader(img, now)
	drawCurrent(img, data, m.units)
	if warning != nil {
		drawAlertInForecastZone(img, warning)
	} else {
		drawForecast(img, data, m.units)
	}
	m.drawAlertFooter(img, alerts)
}

func drawHeader(img draw.Image, now time.Time) {
	display.FillRectColor(img, 0, 0, display.Width, headerH, rgba(0, 0, 18))
	headerStr := strings.ToUpper(now.Format("Mon Jan 2  3:04 PM"))
	display.DrawF35Centered(img, display.Width/2, 3, 1, headerStr, rgba(140, 140, 150))
	display.DrawHLine(img, 0, headerH-1, display.Width, rgba(40, 40, 50))
}

func drawCurrent(img draw.Image, data *WeatherData, units string) {
	y0 := headerH

	if data == nil {
		display.DrawF35Centered(img, display.Width/2, y0+36, 1, "LOADING...", rgba(80, 80, 80))
		display.DrawHLine(img, 0, midY, display.Width, rgba(40, 40, 50))
		return
	}
	if data.Err != "" {
		display.DrawF35Centered(img, display.Width/2, y0+30, 1, "FETCH ERROR", rgba(200, 60, 60))
		errMsg := data.Err
		if len(errMsg) > 20 {
			errMsg = errMsg[:20]
		}
		display.DrawF35Centered(img, display.Width/2, y0+42, 1, errMsg, rgba(140, 40, 40))
		display.DrawHLine(img, 0, midY, display.Width, rgba(40, 40, 50))
		return
	}

	unit := "°F"
	if units != "imperial" {
		unit = "°C"
	}

	tempStr := fmt.Sprintf("%d%s", roundInt(data.Temp), unit)
	display.DrawF57Centered(img, display.Width/2, y0+6, 3, tempStr, rgba(255, 255, 255))

	cond := strings.ToUpper(data.Condition)
	display.DrawF35Centered(img, display.Width/2, y0+36, 1, cond, rgba(140, 165, 210))

	fl := fmt.Sprintf("FEELS %d%s", roundInt(data.FeelsLike), unit)
	display.DrawF35Centered(img, display.Width/2, y0+46, 1, fl, rgba(120, 120, 130))

	hl := fmt.Sprintf("H:%d%s  L:%d%s", roundInt(data.TempHigh), unit, roundInt(data.TempLow), unit)
	display.DrawF35Centered(img, display.Width/2, y0+56, 1, hl, rgba(160, 160, 160))

	windUnit := "MPH"
	if units != "imperial" {
		windUnit = "M/S"
	}
	windStr := fmt.Sprintf("%d%s %s", roundInt(data.WindSpeed), windUnit, compass(data.WindDeg))
	humStr := fmt.Sprintf("HUM %d%%", data.Humidity)
	display.DrawF35Centered(img, display.Width/2, y0+66, 1, windStr+"  "+humStr, rgba(110, 110, 120))

	display.DrawHLine(img, 0, midY, display.Width, rgba(40, 40, 50))
}

func drawForecast(img draw.Image, data *WeatherData, units string) {
	y0 := midY + 1

	if data == nil || data.Err != "" || len(data.DailyForecasts) == 0 {
		display.DrawF35Centered(img, display.Width/2, y0+36, 1, "NO FORECAST", rgba(60, 60, 60))
		display.DrawHLine(img, 0, footerY-1, display.Width, rgba(40, 40, 50))
		return
	}

	unit := "°F"
	if units != "imperial" {
		unit = "°C"
	}

	n := len(colCX)
	if len(data.DailyForecasts) < n {
		n = len(data.DailyForecasts)
	}
	for i := 0; i < n; i++ {
		cx := colCX[i]
		day := data.DailyForecasts[i]
		if i > 0 {
			// NOTE: ported as-is from Python's fill_rect/draw_hline call
			// here, which draws a single 1px dot rather than a full
			// vertical column divider — looks like an upstream oversight
			// (draw_vline was probably intended), not something to fix
			// silently mid-port.
			display.DrawHLine(img, cx-21, y0, 1, rgba(40, 40, 50))
		}
		dayName := strings.ToUpper(time.Unix(day.DT, 0).Format("Mon"))
		display.DrawF35Centered(img, cx, y0+4, 1, dayName, rgba(160, 160, 160))
		display.DrawF57Centered(img, cx, y0+14, 1, fmt.Sprintf("%d%s", roundInt(day.TempMax), unit), rgba(220, 220, 220))
		display.DrawF57Centered(img, cx, y0+26, 1, fmt.Sprintf("%d%s", roundInt(day.TempMin), unit), rgba(90, 90, 90))
		cond := strings.ToUpper(day.Condition)
		if len(cond) > 6 {
			cond = cond[:6]
		}
		display.DrawF35Centered(img, cx, y0+38, 1, cond, rgba(120, 140, 180))
	}

	display.DrawHLine(img, 0, footerY-1, display.Width, rgba(40, 40, 50))
}

func drawAlertInForecastZone(img draw.Image, alert *WeatherAlert) {
	y0 := midY + 1
	_, dim := takeoverColors(alert)
	display.FillRectColor(img, 0, y0, display.Width, footerY-y0, dim)

	iconX := (display.Width - display.AlertIconWidth) / 2
	display.DrawIcon(img, iconX, y0+4, rgba(255, 255, 255), display.AlertIcon, display.AlertIconWidth)

	line1, line2 := splitEventLines(alert.Event)
	display.DrawF57Centered(img, display.Width/2, y0+22, 1, line1, rgba(255, 255, 255))
	display.DrawF57Centered(img, display.Width/2, y0+34, 1, line2, rgba(255, 255, 255))
	display.DrawF35Centered(img, display.Width/2, y0+50, 1, "UNTIL", rgba(255, 220, 0))
	display.DrawF57Centered(img, display.Width/2, y0+60, 1, formatExpires(alert.Expires), rgba(255, 200, 0))
}

func (m *Module) drawAlertFooter(img draw.Image, alerts []WeatherAlert) {
	y0 := footerY

	var watches []WeatherAlert
	for _, a := range alerts {
		if a.Severity != "Extreme" && a.Severity != "Severe" {
			watches = append(watches, a)
		}
	}

	if len(watches) == 0 {
		display.FillRectColor(img, 0, y0, display.Width, display.Height-y0, rgba(0, 22, 0))
		display.DrawF35Centered(img, display.Width/2, y0+3, 1, "ALL CLEAR", rgba(0, 140, 0))
		return
	}

	display.FillRectColor(img, 0, y0, display.Width, display.Height-y0, rgba(30, 25, 0))

	events := make([]string, len(watches))
	for i, a := range watches {
		events[i] = strings.ToUpper(a.Event)
	}
	text := strings.Join(events, "  *  ")
	tw := display.TextWidth35(text, 1)

	m.mu.Lock()
	m.tickerX -= 1.0
	if m.tickerX < float64(-tw) {
		m.tickerX = float64(display.Width)
	}
	tx := m.tickerX
	m.mu.Unlock()

	display.DrawF35(img, int(tx), y0+3, 1, text, rgba(255, 220, 0), display.Width+1)
}

func takeoverColors(alert *WeatherAlert) (bright, dim color.RGBA) {
	switch {
	case strings.Contains(alert.Event, "Tornado"):
		return rgba(180, 0, 0), rgba(80, 0, 0)
	case strings.Contains(alert.Event, "Flood"):
		return rgba(0, 60, 180), rgba(0, 20, 80)
	default:
		return rgba(180, 90, 0), rgba(80, 35, 0)
	}
}

func (m *Module) drawWarningTakeover(img draw.Image, alert *WeatherAlert, since time.Time) {
	elapsed := time.Since(since)

	// Flash-in: 0.6s intro — alternating white/black at 10Hz, then color.
	if elapsed < 600*time.Millisecond {
		phase := int(elapsed/(100*time.Millisecond)) % 2
		if phase == 0 {
			display.FillRectColor(img, 0, 0, display.Width, display.Height, rgba(255, 255, 255))
		} else {
			display.FillRectColor(img, 0, 0, display.Width, display.Height, rgba(0, 0, 0))
		}
		return
	}

	bright, dim := takeoverColors(alert)
	bg := dim
	if (time.Now().UnixMilli()/500)%2 == 0 {
		bg = bright
	}
	display.FillRectColor(img, 0, 0, display.Width, display.Height, bg)

	iconX := (display.Width - display.AlertIconWidth) / 2
	display.DrawIcon(img, iconX, 30, rgba(255, 255, 255), display.AlertIcon, display.AlertIconWidth)

	if alert.PDS {
		display.DrawF35Centered(img, display.Width/2, 20, 1, "PDS", rgba(255, 255, 0))
	}

	line1, line2 := splitEventLines(alert.Event)
	display.DrawF57Centered(img, display.Width/2, 72, 1, line1, rgba(255, 255, 255))
	display.DrawF57Centered(img, display.Width/2, 84, 1, line2, rgba(255, 255, 255))
	display.DrawF35Centered(img, display.Width/2, 108, 1, "UNTIL", rgba(255, 220, 0))
	display.DrawF57Centered(img, display.Width/2, 118, 1, formatExpires(alert.Expires), rgba(255, 200, 0))
}

func splitEventLines(event string) (string, string) {
	words := strings.Fields(strings.ToUpper(event))
	mid := len(words) / 2
	return strings.Join(words[:mid], " "), strings.Join(words[mid:], " ")
}

func formatExpires(expires string) string {
	if t, err := time.Parse(time.RFC3339, expires); err == nil {
		return strings.ToUpper(t.Local().Format("3:04 PM"))
	}
	if len(expires) > 16 {
		return expires[:16]
	}
	return expires
}

func isTakeoverAlert(a *WeatherAlert) bool {
	if a.PDS {
		return true
	}
	switch {
	case strings.Contains(a.Event, "Tornado"):
		return true
	case strings.Contains(a.Event, "Flash Flood Emergency"):
		return true
	case strings.Contains(a.Event, "Severe Thunderstorm Warning"):
		return a.DamageThreat == "CONSIDERABLE" || a.DamageThreat == "DESTRUCTIVE"
	case strings.Contains(a.Event, "Flash Flood Warning"):
		return a.DamageThreat == "CONSIDERABLE" || a.DamageThreat == "CATASTROPHIC"
	default:
		return false
	}
}

// ── Config / status ──────────────────────────────────────────────────────────

func (m *Module) GetConfig() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string]any{"lat": derefOrNil(m.lat), "lon": derefOrNil(m.lon), "units": m.units}
}

func derefOrNil(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func (m *Module) SetConfig(cfg map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := cfg["lat"]; ok {
		m.lat = toFloatPtr(v)
	}
	if v, ok := cfg["lon"]; ok {
		m.lon = toFloatPtr(v)
	}
	if v, ok := cfg["units"].(string); ok {
		m.units = v
	}
}

func (m *Module) GetStatus() map[string]any {
	m.mu.Lock()
	d := m.data
	alertCount := len(m.alerts)
	m.mu.Unlock()

	status := map[string]any{
		"has_data":    d != nil && d.Err == "",
		"error":       nil,
		"age_s":       nil,
		"alert_count": alertCount,
	}
	if d != nil {
		if d.Err != "" {
			status["error"] = d.Err
		}
		status["age_s"] = int(time.Since(d.FetchTime).Seconds())
	}
	return status
}

func (m *Module) SetupFields() []modules.FieldDescriptor { return setupFields }

// SetAlerts overwrites the current alert list — used by the web layer's
// debug endpoint to inject a simulated alert for testing the takeover UI.
func (m *Module) SetAlerts(alerts []WeatherAlert) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.alerts = alerts
}

// DebugAlert builds one of the fixed set of simulated alerts the debug
// endpoint (/api/debug/alert/:kind) can inject — ports api_debug_alert's
// hardcoded dict from web/app.py. ok is false for an unrecognized kind.
// "clear" isn't handled here — the caller clears via SetAlerts(nil).
func DebugAlert(kind string) (WeatherAlert, bool) {
	expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	alerts := map[string]WeatherAlert{
		"watch": {
			Event: "Severe Thunderstorm Watch", Severity: "Moderate", Urgency: "Expected",
			Headline: "Severe Thunderstorm Watch in effect until this evening",
			Expires:  expires, DamageThreat: "", PDS: false, Certainty: "Possible",
		},
		"stsw": {
			Event: "Severe Thunderstorm Warning", Severity: "Severe", Urgency: "Immediate",
			Headline: "Severe Thunderstorm Warning — considerable damage threat",
			Expires:  expires, DamageThreat: "CONSIDERABLE", PDS: false, Certainty: "Observed",
		},
		"destructive": {
			Event: "Severe Thunderstorm Warning", Severity: "Extreme", Urgency: "Immediate",
			Headline: "Severe Thunderstorm Warning — destructive",
			Expires:  expires, DamageThreat: "DESTRUCTIVE", PDS: false, Certainty: "Observed",
		},
		"tornado": {
			Event: "Tornado Warning", Severity: "Extreme", Urgency: "Immediate",
			Headline: "Tornado Warning in effect",
			Expires:  expires, DamageThreat: "", PDS: false, Certainty: "Observed",
		},
		"pds": {
			Event: "Tornado Warning", Severity: "Extreme", Urgency: "Immediate",
			Headline: "PARTICULARLY DANGEROUS SITUATION — Tornado Warning",
			Expires:  expires, DamageThreat: "", PDS: true, Certainty: "Observed",
		},
		"flood": {
			Event: "Flash Flood Warning", Severity: "Severe", Urgency: "Immediate",
			Headline: "Flash Flood Warning — considerable flooding",
			Expires:  expires, DamageThreat: "CONSIDERABLE", PDS: false, Certainty: "Observed",
		},
	}
	a, ok := alerts[kind]
	return a, ok
}

// ── Fetchers ─────────────────────────────────────────────────────────────────

type timeouter interface{ Timeout() bool }

func nwsGet(url string, params map[string]string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", nwsUserAgent)
	if len(params) > 0 {
		q := req.URL.Query()
		for k, v := range params {
			q.Set(k, v)
		}
		req.URL.RawQuery = q.Encode()
	}

	client := http.Client{Timeout: nwsTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func (m *Module) resolveNWSEndpoints() bool {
	m.mu.Lock()
	if m.forecastURL != "" && m.stationsURL != "" {
		m.mu.Unlock()
		return true
	}
	lat, lon := m.lat, m.lon
	m.mu.Unlock()

	url := fmt.Sprintf(nwsPointsURLTmpl, *lat, *lon)
	body, status, err := nwsGet(url, nil)
	if err != nil || status >= 400 {
		log.Printf("[weather] NWS points failed: %v (status %d)", err, status)
		return false
	}

	var payload struct {
		Properties struct {
			Forecast            string `json:"forecast"`
			ObservationStations string `json:"observationStations"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		log.Printf("[weather] NWS points failed: %v", err)
		return false
	}

	m.mu.Lock()
	m.forecastURL = payload.Properties.Forecast
	m.stationsURL = payload.Properties.ObservationStations
	m.mu.Unlock()
	return true
}

type valueField struct {
	Value *float64 `json:"value"`
}

type forecastPeriod struct {
	IsDaytime     bool   `json:"isDaytime"`
	Temperature   int    `json:"temperature"`
	ShortForecast string `json:"shortForecast"`
	StartTime     string `json:"startTime"`
}

func (m *Module) handleFetchErr(kind string, err error) {
	if te, ok := err.(timeouter); ok && te.Timeout() {
		log.Printf("[weather] NWS %s timed out", kind)
		m.storeError("TIMEOUT")
		return
	}
	log.Printf("[weather] NWS %s error: %v", kind, err)
	m.storeError(truncate(err.Error(), 60))
}

func (m *Module) fetchNWSWeather() {
	if !m.resolveNWSEndpoints() {
		return
	}
	m.mu.Lock()
	stationsURL, forecastURL := m.stationsURL, m.forecastURL
	m.mu.Unlock()

	// Nearest observation station.
	body, status, err := nwsGet(stationsURL, map[string]string{"limit": "1"})
	if err != nil {
		m.handleFetchErr("weather", err)
		return
	}
	if status >= 400 {
		log.Printf("[weather] NWS weather HTTP %d", status)
		m.storeError(fmt.Sprintf("HTTP %d", status))
		return
	}
	var stationsResp struct {
		Features []struct {
			Properties struct {
				StationIdentifier string `json:"stationIdentifier"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(body, &stationsResp); err != nil {
		log.Printf("[weather] NWS weather error: %v", err)
		m.storeError(truncate(err.Error(), 60))
		return
	}
	if len(stationsResp.Features) == 0 {
		m.storeError("NO STATIONS")
		return
	}
	stationID := stationsResp.Features[0].Properties.StationIdentifier

	// Latest observation.
	obsURL := fmt.Sprintf("https://api.weather.gov/stations/%s/observations/latest", stationID)
	body, status, err = nwsGet(obsURL, nil)
	if err != nil {
		m.handleFetchErr("weather", err)
		return
	}
	if status >= 400 {
		log.Printf("[weather] NWS weather HTTP %d", status)
		m.storeError(fmt.Sprintf("HTTP %d", status))
		return
	}
	var obsResp struct {
		Properties struct {
			Temperature      valueField `json:"temperature"`
			WindSpeed        valueField `json:"windSpeed"`
			WindDirection    valueField `json:"windDirection"`
			RelativeHumidity valueField `json:"relativeHumidity"`
			TextDescription  string     `json:"textDescription"`
			HeatIndex        valueField `json:"heatIndex"`
			WindChill        valueField `json:"windChill"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &obsResp); err != nil {
		log.Printf("[weather] NWS weather error: %v", err)
		m.storeError(truncate(err.Error(), 60))
		return
	}

	props := obsResp.Properties
	if props.Temperature.Value == nil {
		m.storeError("NO OBS DATA")
		return
	}
	tempC := *props.Temperature.Value

	windKmh := 0.0
	if props.WindSpeed.Value != nil {
		windKmh = *props.WindSpeed.Value
	}
	windDeg := 0
	if props.WindDirection.Value != nil {
		windDeg = int(*props.WindDirection.Value)
	}
	humidity := 0
	if props.RelativeHumidity.Value != nil {
		humidity = int(*props.RelativeHumidity.Value)
	}
	condition := props.TextDescription
	if condition == "" {
		condition = "Unknown"
	}

	feelsC := tempC
	if props.HeatIndex.Value != nil {
		feelsC = *props.HeatIndex.Value
	} else if props.WindChill.Value != nil {
		feelsC = *props.WindChill.Value
	}

	// Forecast — periods alternate day/night; NWS returns °F for US.
	body, status, err = nwsGet(forecastURL, nil)
	if err != nil {
		m.handleFetchErr("weather", err)
		return
	}
	if status >= 400 {
		log.Printf("[weather] NWS weather HTTP %d", status)
		m.storeError(fmt.Sprintf("HTTP %d", status))
		return
	}
	var fcResp struct {
		Properties struct {
			Periods []forecastPeriod `json:"periods"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &fcResp); err != nil {
		log.Printf("[weather] NWS weather error: %v", err)
		m.storeError(truncate(err.Error(), 60))
		return
	}

	var daytime, nighttime []forecastPeriod
	for _, p := range fcResp.Properties.Periods {
		if p.IsDaytime {
			daytime = append(daytime, p)
		} else {
			nighttime = append(nighttime, p)
		}
	}

	tempHigh := cToF(tempC)
	if len(daytime) > 0 {
		tempHigh = float64(daytime[0].Temperature)
	}
	tempLow := cToF(tempC)
	if len(nighttime) > 0 {
		tempLow = float64(nighttime[0].Temperature)
	}

	var daily []DailyForecast
	for i := 1; i < len(daytime) && i <= 3; i++ {
		p := daytime[i]
		low := float64(p.Temperature)
		if i < len(nighttime) {
			low = float64(nighttime[i].Temperature)
		}
		startTime, _ := time.Parse(time.RFC3339, p.StartTime)
		daily = append(daily, DailyForecast{
			DT:        startTime.Unix(),
			TempMax:   float64(p.Temperature),
			TempMin:   low,
			Condition: p.ShortForecast,
		})
	}

	m.mu.Lock()
	currentAlerts := append([]WeatherAlert(nil), m.alerts...)
	m.mu.Unlock()

	w := &WeatherData{
		Temp:           cToF(tempC),
		FeelsLike:      cToF(feelsC),
		TempHigh:       tempHigh,
		TempLow:        tempLow,
		Condition:      condition,
		Humidity:       humidity,
		WindSpeed:      kmhToMph(windKmh),
		WindDeg:        windDeg,
		FetchTime:      time.Now(),
		DailyForecasts: daily,
		Alerts:         currentAlerts,
	}

	m.mu.Lock()
	m.data = w
	m.mu.Unlock()
}

func (m *Module) storeError(msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil || m.data.Err != "" {
		m.data = &WeatherData{FetchTime: time.Now(), Err: msg}
	}
}

func (m *Module) fetchNWSAlerts() {
	m.mu.Lock()
	lat, lon := m.lat, m.lon
	m.mu.Unlock()
	if lat == nil || lon == nil {
		return
	}

	body, status, err := nwsGet(nwsAlertsURL, map[string]string{"point": fmt.Sprintf("%v,%v", *lat, *lon)})
	if err != nil {
		if te, ok := err.(timeouter); ok && te.Timeout() {
			log.Println("[weather] NWS alerts timed out")
		} else {
			log.Printf("[weather] NWS alerts error: %v", err)
		}
		return
	}
	if status >= 400 {
		log.Printf("[weather] NWS alerts HTTP %d", status)
		return
	}

	var resp struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		log.Printf("[weather] NWS alerts error: %v", err)
		return
	}

	alerts := make([]WeatherAlert, 0, len(resp.Features))
	for _, f := range resp.Features {
		props := f.Properties
		alerts = append(alerts, WeatherAlert{
			Event:        strOrDefault(props, "event", "Unknown Alert"),
			Severity:     strOrDefault(props, "severity", "Unknown"),
			Urgency:      strOrDefault(props, "urgency", "Unknown"),
			Headline:     strOrDefault(props, "headline", ""),
			Expires:      strOrDefault(props, "expires", ""),
			Certainty:    strOrDefault(props, "certainty", "Unknown"),
			DamageThreat: parseDamageThreat(props),
			PDS:          parsePDS(props),
		})
	}

	m.mu.Lock()
	m.alerts = alerts
	m.mu.Unlock()
}

// parseDamageThreat/parsePDS populate the two fields the Python original
// forgot to populate at all (see package doc). NWS's `parameters` object
// carries these as string arrays; both default to the empty/false zero
// value when absent, same as the fix GO_PORT.md calls for.
func parseDamageThreat(props map[string]any) string {
	params := mapOr(props, "parameters")
	if arr, ok := params["damageThreat"].([]any); ok && len(arr) > 0 {
		if s, ok := arr[0].(string); ok {
			return s
		}
	}
	return ""
}

func parsePDS(props map[string]any) bool {
	params := mapOr(props, "parameters")
	if arr, ok := params["tornadoDetection"].([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok && strings.Contains(strings.ToUpper(s), "PDS") {
				return true
			}
		}
	}
	return false
}

func mapOr(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return map[string]any{}
}

func strOrDefault(m map[string]any, key, fallback string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return fallback
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
