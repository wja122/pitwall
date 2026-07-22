// Package weather ports widgets/weather/widget.py: a compact current-
// conditions strip for a Home module slot, using the NWS API (no API key
// required). Deliberately a separate, independent NWS client from
// internal/modules/weather — Python keeps these as two unrelated
// implementations rather than sharing a fetcher, and this mirrors that.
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
	"pitwall/internal/widgets"
)

const (
	nwsPointsURLTmpl = "https://api.weather.gov/points/%v,%v"
	nwsUserAgent     = "pitwall/1.0 (github.com/pitwall)"
	nwsTimeout       = 30 * time.Second
	pollInterval     = 10 * time.Minute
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

func roundInt(f float64) int        { return int(math.Round(f)) }
func rgba(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

func init() {
	widgets.Register("weather", "Current conditions and high/low", []int{55, 111}, func(cfg map[string]any) widgets.Widget {
		return newWidget(cfg)
	})
}

type conditions struct {
	Temp      float64
	TempHi    float64
	TempLo    float64
	Feels     float64
	Condition string
	Humidity  int
	WindSpd   float64
	WindDir   int
	FetchT    time.Time
	Units     string
	Err       string
}

// Widget is the compact weather conditions widget.
type Widget struct {
	mu    sync.Mutex
	lat   *float64
	lon   *float64
	units string

	forecastURL string
	stationURL  string

	data   *conditions
	stopCh chan struct{}
}

func newWidget(cfg map[string]any) *Widget {
	w := &Widget{units: "imperial"}
	if v, ok := cfg["lat"]; ok {
		w.lat = toFloatPtr(v)
	}
	if v, ok := cfg["lon"]; ok {
		w.lon = toFloatPtr(v)
	}
	if v, ok := cfg["units"].(string); ok && v != "" {
		w.units = v
	}
	return w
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

func (w *Widget) Name() string            { return "weather" }
func (w *Widget) Description() string     { return "Current conditions and high/low" }
func (w *Widget) SupportedHeights() []int { return []int{55, 111} }

func (w *Widget) Start() {
	w.mu.Lock()
	if w.lat == nil || w.lon == nil {
		w.mu.Unlock()
		return
	}
	stop := make(chan struct{})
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
	w.mu.Lock()
	data := w.data
	lat := w.lat
	w.mu.Unlock()

	cx := x + wid/2

	if data == nil || data.Err != "" {
		msg := "LOADING..."
		switch {
		case data != nil && data.Err != "":
			msg = data.Err
		case lat == nil:
			msg = "NO LOCATION"
		}
		display.DrawF35Centered(img, cx, y+h/2-2, 1, msg, rgba(60, 60, 60))
		return
	}

	imperial := data.Units == "imperial"
	temp := roundInt(data.Temp)
	hi := roundInt(data.TempHi)
	lo := roundInt(data.TempLo)
	unit := "F"
	if !imperial {
		unit = "C"
	}
	windSpd := roundInt(data.WindSpd)
	windLbl := "MPH"
	if !imperial {
		windLbl = "KMH"
	}
	windDir := compass(data.WindDir)

	cond := strings.ToUpper(data.Condition)
	if len(cond) > 18 {
		cond = cond[:17] + "."
	}

	if h >= 90 {
		renderTall(img, x, y, wid, h, cx, temp, hi, lo, unit, windSpd, windLbl, windDir, data.Humidity, cond)
	} else {
		renderCompact(img, x, y, wid, h, cx, temp, hi, lo, unit, windSpd, windLbl, windDir, data.Humidity, cond)
	}
}

func renderCompact(img draw.Image, x, y, wid, h, cx, temp, hi, lo int, unit string, wspd int, wlbl, wdir string, hum int, cond string) {
	display.DrawF35Centered(img, cx, y+3, 1, cond, rgba(80, 80, 80))
	display.DrawHLine(img, x, y+10, wid, rgba(22, 22, 22))

	tempStr := strconv.Itoa(temp)
	display.DrawF57Centered(img, cx, y+13, 2, tempStr, rgba(255, 255, 255))
	tw := display.TextWidth57(tempStr, 2)
	ux := cx + tw/2 + 3
	display.DrawF35(img, ux, y+13, 1, unit, rgba(140, 140, 140), display.Width+1)

	display.DrawF35Centered(img, cx, y+29, 1, fmt.Sprintf("H:%d L:%d", hi, lo), rgba(70, 70, 70))
	display.DrawF35Centered(img, cx, y+36, 1, fmt.Sprintf("%s %d%s HUM:%d%%", wdir, wspd, wlbl, hum), rgba(60, 60, 60))
	display.DrawHLine(img, x, y+h-2, wid, rgba(22, 22, 22))
}

func renderTall(img draw.Image, x, y, wid, h, cx, temp, hi, lo int, unit string, wspd int, wlbl, wdir string, hum int, cond string) {
	display.DrawF35Centered(img, cx, y+5, 1, cond, rgba(80, 80, 80))
	display.DrawHLine(img, x, y+13, wid, rgba(22, 22, 22))

	tempStr := strconv.Itoa(temp)
	display.DrawF57Centered(img, cx, y+17, 3, tempStr, rgba(255, 255, 255))
	tw := display.TextWidth57(tempStr, 3)
	ux := cx + tw/2 + 3
	display.DrawF35(img, ux, y+17, 1, unit, rgba(140, 140, 140), display.Width+1)

	display.DrawHLine(img, x, y+41, wid, rgba(22, 22, 22))
	display.DrawF35Centered(img, cx, y+45, 1, fmt.Sprintf("HIGH %d%s   LOW %d%s", hi, unit, lo, unit), rgba(70, 70, 70))
	display.DrawF35Centered(img, cx, y+53, 1, fmt.Sprintf("WIND %s %d %s", wdir, wspd, wlbl), rgba(60, 60, 60))
	display.DrawF35Centered(img, cx, y+61, 1, fmt.Sprintf("HUMIDITY %d%%", hum), rgba(55, 55, 55))
	display.DrawHLine(img, x, y+h-2, wid, rgba(22, 22, 22))
}

// ── Data fetch ───────────────────────────────────────────────────────────────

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

func (w *Widget) resolveEndpoints() bool {
	w.mu.Lock()
	if w.forecastURL != "" && w.stationURL != "" {
		w.mu.Unlock()
		return true
	}
	lat, lon := w.lat, w.lon
	w.mu.Unlock()

	url := fmt.Sprintf(nwsPointsURLTmpl, *lat, *lon)
	body, status, err := nwsGet(url, nil)
	if err != nil || status >= 400 {
		log.Printf("[widget:weather] points API failed: %v (status %d)", err, status)
		return false
	}

	var payload struct {
		Properties struct {
			Forecast            string `json:"forecast"`
			ObservationStations string `json:"observationStations"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		log.Printf("[widget:weather] points API failed: %v", err)
		return false
	}

	w.mu.Lock()
	w.forecastURL = payload.Properties.Forecast
	w.stationURL = payload.Properties.ObservationStations
	w.mu.Unlock()
	return true
}

type valueField struct {
	Value *float64 `json:"value"`
}

func (w *Widget) fetch() {
	if !w.resolveEndpoints() {
		return
	}
	w.mu.Lock()
	stationURL, forecastURL := w.stationURL, w.forecastURL
	units := w.units
	w.mu.Unlock()

	body, status, err := nwsGet(stationURL, map[string]string{"limit": "1"})
	if err != nil {
		log.Printf("[widget:weather] fetch error: %v", err)
		w.storeError(truncate(err.Error(), 20))
		return
	}
	if status >= 400 {
		w.storeError(fmt.Sprintf("HTTP %d", status))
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
		w.storeError(truncate(err.Error(), 20))
		return
	}
	if len(stationsResp.Features) == 0 {
		w.storeError("NO STATIONS")
		return
	}
	stationID := stationsResp.Features[0].Properties.StationIdentifier

	obsURL := fmt.Sprintf("https://api.weather.gov/stations/%s/observations/latest", stationID)
	body, status, err = nwsGet(obsURL, nil)
	if err != nil {
		log.Printf("[widget:weather] fetch error: %v", err)
		w.storeError(truncate(err.Error(), 20))
		return
	}
	if status >= 400 {
		w.storeError(fmt.Sprintf("HTTP %d", status))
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
		w.storeError(truncate(err.Error(), 20))
		return
	}

	props := obsResp.Properties
	if props.Temperature.Value == nil {
		w.storeError("NO OBS DATA")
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

	// Forecast — today's high/low from the first two periods.
	body, status, err = nwsGet(forecastURL, nil)
	if err != nil {
		log.Printf("[widget:weather] fetch error: %v", err)
		w.storeError(truncate(err.Error(), 20))
		return
	}
	if status >= 400 {
		w.storeError(fmt.Sprintf("HTTP %d", status))
		return
	}
	var fcResp struct {
		Properties struct {
			Periods []struct {
				Temperature int `json:"temperature"`
			} `json:"periods"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &fcResp); err != nil {
		w.storeError(truncate(err.Error(), 20))
		return
	}
	periods := fcResp.Properties.Periods
	if len(periods) > 2 {
		periods = periods[:2]
	}
	if len(periods) == 0 {
		w.storeError("NO FORECAST")
		return
	}
	hi, lo := float64(periods[0].Temperature), float64(periods[0].Temperature)
	for _, p := range periods {
		t := float64(p.Temperature)
		if t > hi {
			hi = t
		}
		if t < lo {
			lo = t
		}
	}

	imperial := units == "imperial"
	var temp, feels, wind float64
	if imperial {
		temp = cToF(tempC)
		feels = cToF(feelsC)
		wind = kmhToMph(windKmh)
	} else {
		temp = tempC
		feels = feelsC
		wind = windKmh
		hi = (hi - 32) * 5 / 9
		lo = (lo - 32) * 5 / 9
	}

	w.mu.Lock()
	w.data = &conditions{
		Temp: temp, TempHi: hi, TempLo: lo, Feels: feels,
		Condition: condition, Humidity: humidity,
		WindSpd: wind, WindDir: windDeg, FetchT: time.Now(), Units: units,
	}
	w.mu.Unlock()
}

// storeError only sets an error if no data has ever been fetched — ported
// as-is from widget.py's _store_error, which (unlike the full weather
// module's version) never re-arms once it has any data, good or bad.
func (w *Widget) storeError(msg string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.data == nil {
		w.data = &conditions{FetchT: time.Now(), Units: w.units, Err: msg}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
