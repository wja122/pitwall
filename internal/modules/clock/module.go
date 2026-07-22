// Package clock ports modules/clock/module.py: local + UTC time with
// current conditions from OpenWeatherMap, polled every 10 minutes.
package clock

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"pitwall/internal/display"
	"pitwall/internal/modules"
)

const (
	weatherPollInterval = 10 * time.Minute
	owmURL              = "https://api.openweathermap.org/data/2.5/weather"
)

// Layout (y coordinates — adjust here to tweak spacing), ported verbatim
// from modules/clock/module.py's _Y_* constants.
const (
	yDateH      = 11
	yDateText   = 3
	yDateSep    = 11
	yLocalTime  = 15
	localScale  = 3
	yLocalTZ    = 41
	yLocalSep   = 52
	yUTCTime    = 60
	yUTCSep     = 76
	yCity       = 84
	yTemp       = 95
	tempScale   = 3
	yCondition  = 122
	yWeatherSep = 132
	yHL         = 138
	yHumWind    = 148
	yFeels      = 158
	yUpdated    = 168
)

var setupFields = []modules.FieldDescriptor{
	{
		Key:         "api_key",
		Label:       "OpenWeatherMap API Key",
		Type:        "password",
		Required:    false,
		Placeholder: "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
		Hint:        "Optional — shows live weather under the clock. Free tier at openweathermap.org",
	},
	{
		Key:         "location",
		Label:       "Location",
		Type:        "text",
		Required:    false,
		Placeholder: "Pittsburgh, PA",
		Hint:        "City name for clock weather display",
	},
	{
		Key:      "units",
		Label:    "Units",
		Type:     "select",
		Required: false,
		Default:  "imperial",
		Options: []modules.SelectOption{
			{Value: "imperial", Label: "Imperial (°F)"},
			{Value: "metric", Label: "Metric (°C)"},
		},
	},
}

func init() {
	modules.Register("clock", "Local + UTC time with current weather", 1, setupFields, func(cfg map[string]any) modules.Module {
		return newModule(cfg)
	})
}

// weatherData is an immutable snapshot — always replaced wholesale by a
// fresh fetch, never mutated in place, so reads need no lock beyond
// grabbing the current pointer.
type weatherData struct {
	Temp        float64
	TempHigh    float64
	TempLow     float64
	TempFeels   float64
	Description string
	Humidity    int
	WindSpeed   float64
	WindDeg     int
	City        string
	FetchedAt   time.Time
	Err         string
}

// Module is the clock + weather module.
type Module struct {
	mu       sync.Mutex
	apiKey   string
	location string
	units    string
	weather  *weatherData
	stopCh   chan struct{}
	running  bool
}

func newModule(cfg map[string]any) *Module {
	m := &Module{units: "imperial", location: "Pittsburgh, PA"}
	if v, ok := cfg["api_key"]; ok {
		if s, ok := v.(string); ok {
			m.apiKey = s
		}
	}
	if v, ok := cfg["location"]; ok {
		if s, ok := v.(string); ok {
			m.location = s
		}
	}
	if v, ok := cfg["units"]; ok {
		if s, ok := v.(string); ok {
			m.units = s
		}
	}
	return m
}

func (m *Module) Name() string        { return "clock" }
func (m *Module) Description() string { return "Local + UTC time with current weather" }
func (m *Module) DefaultFPS() int     { return 1 }

func (m *Module) Start() { m.ensureWeatherLoop() }

func (m *Module) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
	m.running = false
}

// ensureWeatherLoop starts the polling goroutine if an API key is set and
// nothing is already running — called from Start and from SetConfig
// (mirrors module.py restarting the thread when an api_key is newly set).
func (m *Module) ensureWeatherLoop() {
	m.mu.Lock()
	if m.apiKey == "" || m.running {
		m.mu.Unlock()
		return
	}
	m.running = true
	stop := make(chan struct{})
	m.stopCh = stop
	m.mu.Unlock()

	go m.weatherLoop(stop)
}

func (m *Module) weatherLoop(stop chan struct{}) {
	m.fetchWeather()
	ticker := time.NewTicker(weatherPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			m.fetchWeather()
		}
	}
}

// ── Rendering ────────────────────────────────────────────────────────────────

func (m *Module) Render(img draw.Image) {
	display.ClearCanvas(img)

	nowLocal := time.Now()
	nowUTC := nowLocal.UTC()

	m.mu.Lock()
	weather := m.weather
	apiKey := m.apiKey
	units := m.units
	m.mu.Unlock()

	drawDateBar(img, nowLocal)
	drawLocalTime(img, nowLocal)
	drawUTC(img, nowUTC)
	drawWeather(img, weather, apiKey, units)
}

func drawDateBar(img draw.Image, now time.Time) {
	display.FillRect(img, rect(0, 0, display.Width, yDateH), color.RGBA{0, 0, 18, 255})
	dateStr := fmt.Sprintf("%s %s %d", strings.ToUpper(now.Format("Mon")), strings.ToUpper(now.Format("Jan")), now.Day())
	display.DrawF35Centered(img, display.Width/2, yDateText, 1, dateStr, color.RGBA{110, 110, 120, 255})
	display.DrawHLine(img, 0, yDateSep, display.Width, color.RGBA{45, 45, 55, 255})
}

func drawLocalTime(img draw.Image, now time.Time) {
	// "3:04" — Go's reference layout omits the leading zero on the hour,
	// same as Python's %-I.
	timeStr := now.Format("3:04")
	tw := display.TextWidth57(timeStr, localScale)
	th := display.F57Height * localScale
	tx := (display.Width - tw) / 2
	white := color.RGBA{255, 255, 255, 255}
	display.DrawF57(img, tx, yLocalTime, localScale, timeStr, white, display.Width+1)

	ampm := now.Format("PM")
	pmY := yLocalTime + (th-display.F57Height)/2
	pmX := tx + tw + 3
	display.DrawF57(img, pmX, pmY, 1, ampm, color.RGBA{200, 200, 200, 255}, display.Width+1)

	tzStr := now.Format("MST")
	display.DrawF35Centered(img, display.Width/2, yLocalTZ, 1, tzStr, color.RGBA{255, 140, 0, 255})

	display.DrawHLine(img, 0, yLocalSep, display.Width, color.RGBA{45, 45, 45, 255})
}

func drawUTC(img draw.Image, nowUTC time.Time) {
	timeStr := nowUTC.Format("15:04")
	const label = "UTC"
	gap := display.F57Advance
	totalW := display.TextWidth57(label, 1) + gap + display.TextWidth57(timeStr, 1)
	x := (display.Width - totalW) / 2
	display.DrawF57(img, x, yUTCTime, 1, label, color.RGBA{90, 90, 90, 255}, display.Width+1)
	display.DrawF57(img, x+display.TextWidth57(label, 1)+gap, yUTCTime, 1, timeStr, color.RGBA{170, 170, 170, 255}, display.Width+1)
	display.DrawHLine(img, 0, yUTCSep, display.Width, color.RGBA{45, 45, 45, 255})
}

func drawWeather(img draw.Image, weather *weatherData, apiKey, units string) {
	if weather == nil {
		msg := "NO API KEY"
		if apiKey != "" {
			msg = "LOADING..."
		}
		display.DrawF35Centered(img, display.Width/2, 140, 1, msg, color.RGBA{80, 80, 80, 255})
		return
	}

	if weather.Err != "" {
		label := weatherErrorLabel(weather.Err)
		display.DrawF35Centered(img, display.Width/2, yCity, 1, "WEATHER ERROR", color.RGBA{200, 60, 60, 255})
		display.DrawF35Centered(img, display.Width/2, yCity+12, 1, label, color.RGBA{160, 50, 50, 255})
		display.DrawF35Centered(img, display.Width/2, yCity+24, 1, "CHECK CONSOLE", color.RGBA{80, 80, 80, 255})
		return
	}

	unit := "°F"
	if units != "imperial" {
		unit = "°C"
	}

	city := strings.ToUpper(weather.City)
	display.DrawF35Centered(img, display.Width/2, yCity, 1, city, color.RGBA{180, 180, 180, 255})

	tempStr := fmt.Sprintf("%d%s", roundInt(weather.Temp), unit)
	display.DrawF57Centered(img, display.Width/2, yTemp, tempScale, tempStr, color.RGBA{255, 255, 255, 255})

	cond := strings.ToUpper(weather.Description)
	if display.TextWidth35(cond, 1) > display.Width {
		cond = truncateToWidth(cond)
	}
	display.DrawF35Centered(img, display.Width/2, yCondition, 1, cond, color.RGBA{140, 165, 210, 255})

	display.DrawHLine(img, 0, yWeatherSep, display.Width, color.RGBA{35, 35, 35, 255})

	hl := fmt.Sprintf("H:%d%s  L:%d%s", roundInt(weather.TempHigh), unit, roundInt(weather.TempLow), unit)
	display.DrawF35Centered(img, display.Width/2, yHL, 1, hl, color.RGBA{160, 160, 160, 255})

	windUnit := "MPH"
	if units != "imperial" {
		windUnit = "M/S"
	}
	hw := fmt.Sprintf("HUM:%d%%  %d%s %s", weather.Humidity, roundInt(weather.WindSpeed), windUnit, compass(weather.WindDeg))
	display.DrawF35Centered(img, display.Width/2, yHumWind, 1, hw, color.RGBA{130, 130, 130, 255})

	fl := fmt.Sprintf("FEELS LIKE %d%s", roundInt(weather.TempFeels), unit)
	display.DrawF35Centered(img, display.Width/2, yFeels, 1, fl, color.RGBA{110, 110, 110, 255})

	updTime := weather.FetchedAt.Format("3:04 PM")
	display.DrawF35Centered(img, display.Width/2, yUpdated, 1, "UPD "+updTime, color.RGBA{60, 60, 60, 255})
}

// truncateToWidth greedily adds words while they still fit within Width,
// stopping at the first word that doesn't.
func truncateToWidth(s string) string {
	cur := ""
	for _, w := range strings.Fields(s) {
		candidate := strings.TrimSpace(cur + " " + w)
		if display.TextWidth35(candidate, 1) <= display.Width {
			cur = candidate
		} else {
			break
		}
	}
	return cur
}

func roundInt(f float64) int { return int(math.Round(f)) }

func compass(deg int) string {
	dirs := [8]string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
	idx := int(math.Round(float64(deg)/45)) % 8
	if idx < 0 {
		idx += 8
	}
	return dirs[idx]
}

func rect(x, y, w, h int) image.Rectangle { return image.Rect(x, y, x+w, y+h) }

// ── Weather fetching ─────────────────────────────────────────────────────────

type owmResponse struct {
	Main struct {
		Temp      float64 `json:"temp"`
		TempMax   float64 `json:"temp_max"`
		TempMin   float64 `json:"temp_min"`
		FeelsLike float64 `json:"feels_like"`
		Humidity  int     `json:"humidity"`
	} `json:"main"`
	Weather []struct {
		Description string `json:"description"`
	} `json:"weather"`
	Wind struct {
		Speed float64 `json:"speed"`
		Deg   int     `json:"deg"`
	} `json:"wind"`
	Name string `json:"name"`
}

type owmErrorBody struct {
	Message string `json:"message"`
}

func weatherErrorLabel(err string) string {
	switch {
	case strings.Contains(err, "401"):
		return "KEY INACTIVE"
	case strings.Contains(err, "404"):
		return "CITY NOT FOUND"
	case strings.Contains(err, "429"):
		return "RATE LIMITED"
	case strings.Contains(strings.ToUpper(err), "TIMEOUT"):
		return "TIMED OUT"
	default:
		return "FETCH FAILED"
	}
}

// storeError records a fetch error, keeping last-good data if we have it
// (a network blip shouldn't blank out a working display).
func (m *Module) storeError(msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.weather == nil || m.weather.Err != "" {
		m.weather = &weatherData{City: m.location, Err: msg, FetchedAt: time.Now()}
	}
}

type timeouter interface{ Timeout() bool }

func (m *Module) fetchWeather() {
	m.mu.Lock()
	apiKey, location, units := m.apiKey, m.location, m.units
	m.mu.Unlock()

	req, err := http.NewRequest(http.MethodGet, owmURL, nil)
	if err != nil {
		m.storeError(truncate(err.Error(), 60))
		return
	}
	q := req.URL.Query()
	q.Set("q", location)
	q.Set("appid", apiKey)
	q.Set("units", units)
	req.URL.RawQuery = q.Encode()

	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		if te, ok := err.(timeouter); ok && te.Timeout() {
			log.Println("[clock] weather fetch timed out")
			m.storeError("TIMEOUT")
			return
		}
		log.Printf("[clock] weather fetch error: %v", err)
		m.storeError(truncate(err.Error(), 60))
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		var eb owmErrorBody
		_ = json.Unmarshal(body, &eb)
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if eb.Message != "" {
			msg = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, eb.Message)
		}
		log.Printf("[clock] weather HTTP %d: %s", resp.StatusCode, eb.Message)
		m.storeError(msg)
		return
	}

	var d owmResponse
	if err := json.Unmarshal(body, &d); err != nil || len(d.Weather) == 0 {
		log.Printf("[clock] weather fetch error: unexpected response shape")
		m.storeError("FETCH FAILED")
		return
	}

	w := &weatherData{
		Temp:        d.Main.Temp,
		TempHigh:    d.Main.TempMax,
		TempLow:     d.Main.TempMin,
		TempFeels:   d.Main.FeelsLike,
		Description: d.Weather[0].Description,
		Humidity:    d.Main.Humidity,
		WindSpeed:   d.Wind.Speed,
		WindDeg:     d.Wind.Deg,
		City:        d.Name,
		FetchedAt:   time.Now(),
	}

	m.mu.Lock()
	m.weather = w
	m.mu.Unlock()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ── Config / status ──────────────────────────────────────────────────────────

func (m *Module) GetConfig() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string]any{
		"api_key":  m.apiKey,
		"location": m.location,
		"units":    m.units,
	}
}

func (m *Module) SetConfig(cfg map[string]any) {
	m.mu.Lock()
	if v, ok := cfg["api_key"].(string); ok {
		m.apiKey = v
	}
	if v, ok := cfg["location"].(string); ok {
		m.location = v
	}
	if v, ok := cfg["units"].(string); ok {
		m.units = v
	}
	m.mu.Unlock()

	m.ensureWeatherLoop()
}

func (m *Module) GetStatus() map[string]any {
	m.mu.Lock()
	w := m.weather
	location := m.location
	m.mu.Unlock()

	status := map[string]any{
		"has_weather":   w != nil && w.Err == "",
		"location":      location,
		"weather_error": nil,
		"weather_age_s": nil,
	}
	if w != nil {
		if w.Err != "" {
			status["weather_error"] = w.Err
		}
		status["weather_age_s"] = int(time.Since(w.FetchedAt).Seconds())
	}
	return status
}

func (m *Module) SetupFields() []modules.FieldDescriptor { return setupFields }
