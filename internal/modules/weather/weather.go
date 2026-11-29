package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"pitwall/internal/modules"
	"pitwall/internal/modules/common"
	"sort"
	"strings"
	"sync"
	"time"
)

type settings struct {
	Lat       *float64 `json:"lat"`
	Lon       *float64 `json:"lon"`
	Units     string   `json:"units"`
	FrameRate int      `json:"fps"`
}
type Day struct {
	Start     time.Time
	High, Low float64
	Condition string
}
type Data struct {
	Temp, Feels, High, Low, Wind float64
	Degrees, Humidity            int
	Condition                    string
	Fetched                      time.Time
	Days                         []Day
}
type Alert struct {
	Event        string `json:"event"`
	Severity     string `json:"severity"`
	Urgency      string `json:"urgency"`
	Headline     string `json:"headline"`
	Expires      string `json:"expires"`
	DamageThreat string `json:"damage_threat"`
	PDS          bool   `json:"pds"`
	Certainty    string `json:"certainty"`
}
type Weather struct {
	cfg                            settings
	conditionsWorker, alertsWorker common.Worker
	mu                             sync.RWMutex
	data                           *Data
	alerts                         []Alert
	err, alertErr                  string
	alertsChecked                  bool
	client                         *http.Client
	base                           string
	forecastURL, stationsURL       string // URLs owned by conditions worker
	renderMu                       sync.Mutex
	takeoverKey                    string
	takeoverSince                  time.Time
}

func Spec() modules.Spec {
	return modules.Spec{Name: "weather", Description: "Current conditions, 3-day forecast, and weather alerts", DefaultFPS: 10, New: New, Fields: []modules.Field{
		{"key": "lat", "label": "Latitude", "type": "number", "required": true, "placeholder": "40.4406", "step": "any"},
		{"key": "lon", "label": "Longitude", "type": "number", "required": true, "placeholder": "-79.9959", "step": "any"},
		{"key": "units", "label": "Units", "type": "select", "required": false, "default": "imperial", "options": []map[string]string{{"value": "imperial", "label": "Imperial (°F, mph)"}, {"value": "metric", "label": "Metric (°C, km/h)"}}},
	}}
}
func New(raw json.RawMessage) (modules.Module, error) {
	cfg := settings{Units: "imperial", FrameRate: 10}
	if err := common.Decode(raw, &cfg); err != nil {
		return nil, err
	}
	if cfg.Units != "imperial" && cfg.Units != "metric" {
		return nil, fmt.Errorf("units must be imperial or metric")
	}
	if cfg.Lat != nil && (*cfg.Lat < -90 || *cfg.Lat > 90) {
		return nil, fmt.Errorf("latitude must be -90..90")
	}
	if cfg.Lon != nil && (*cfg.Lon < -180 || *cfg.Lon > 180) {
		return nil, fmt.Errorf("longitude must be -180..180")
	}
	if err := common.ValidateFPS(cfg.FrameRate); err != nil {
		return nil, err
	}
	return &Weather{cfg: cfg, client: &http.Client{Timeout: 30 * time.Second}, base: "https://api.weather.gov", alerts: []Alert{}}, nil
}
func (w *Weather) Start(ctx context.Context) {
	if w.cfg.Lat == nil || w.cfg.Lon == nil {
		return
	}
	w.conditionsWorker.Start(ctx, 10*time.Minute, w.fetchWeather)
	w.alertsWorker.Start(ctx, 2*time.Minute, w.fetchAlerts)
}
func (w *Weather) Stop()    { w.conditionsWorker.Stop(); w.alertsWorker.Stop() }
func (w *Weather) FPS() int { return w.cfg.FrameRate }
func (w *Weather) Config() map[string]any {
	return map[string]any{"lat": w.cfg.Lat, "lon": w.cfg.Lon, "units": w.cfg.Units, "fps": w.cfg.FrameRate, "__schema__": map[string]any{"lat": map[string]any{"type": "number", "step": "any"}, "lon": map[string]any{"type": "number", "step": "any"}, "units": map[string]any{"type": "select", "options": Spec().Fields[2]["options"]}}}
}
func (w *Weather) snapshot() (*Data, []Alert, string, string, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	alerts := append([]Alert(nil), w.alerts...)
	return w.data, alerts, w.err, w.alertErr, w.alertsChecked
}
func (w *Weather) Status() map[string]any {
	d, alerts, err, alertErr, checked := w.snapshot()
	var age any
	if d != nil {
		age = int(time.Since(d.Fetched).Seconds())
	}
	return map[string]any{"has_data": d != nil, "error": common.Nullable(err), "age_s": age, "alert_count": len(activeAlerts(alerts, time.Now())), "alerts_error": common.Nullable(alertErr), "alerts_checked": checked}
}
func (w *Weather) get(ctx context.Context, u string, dst any) error {
	return common.JSON(ctx, w.client, "GET", u, nil, dst)
}
func (w *Weather) storeError(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	w.err = err.Error()
	w.mu.Unlock()
}

type quantity struct {
	Value *float64 `json:"value"`
	Unit  string   `json:"unitCode"`
}

func (q quantity) number() float64 {
	if q.Value == nil {
		return 0
	}
	return *q.Value
}
func (w *Weather) temperature(c float64) float64 {
	if w.cfg.Units == "imperial" {
		return c*9/5 + 32
	}
	return c
}
func (w *Weather) forecastTemp(v float64, unit string) float64 {
	if unit == "F" {
		v = (v - 32) * 5 / 9
	}
	return w.temperature(v)
}
func (w *Weather) fetchWeather(ctx context.Context) {
	if w.forecastURL == "" || w.stationsURL == "" {
		var points struct {
			Properties struct {
				Forecast string `json:"forecast"`
				Stations string `json:"observationStations"`
			}
		}
		err := w.get(ctx, fmt.Sprintf("%s/points/%g,%g", w.base, *w.cfg.Lat, *w.cfg.Lon), &points)
		if err != nil {
			w.storeError(ctx, err)
			return
		}
		if points.Properties.Forecast == "" || points.Properties.Stations == "" {
			w.storeError(ctx, fmt.Errorf("NO NWS ENDPOINTS"))
			return
		}
		w.forecastURL = points.Properties.Forecast
		w.stationsURL = points.Properties.Stations
	}
	var stations struct {
		Features []struct {
			Properties struct {
				ID string `json:"stationIdentifier"`
			}
		}
	}
	u, err := url.Parse(w.stationsURL)
	if err != nil {
		w.storeError(ctx, fmt.Errorf("INVALID STATIONS URL"))
		return
	}
	q := u.Query()
	q.Set("limit", "1")
	u.RawQuery = q.Encode()
	if err = w.get(ctx, u.String(), &stations); err != nil {
		w.storeError(ctx, err)
		return
	}
	if len(stations.Features) == 0 || stations.Features[0].Properties.ID == "" {
		w.storeError(ctx, fmt.Errorf("NO STATIONS"))
		return
	}
	var observation struct {
		Properties struct {
			Temperature quantity `json:"temperature"`
			Wind        quantity `json:"windSpeed"`
			Direction   quantity `json:"windDirection"`
			Humidity    quantity `json:"relativeHumidity"`
			Heat        quantity `json:"heatIndex"`
			Chill       quantity `json:"windChill"`
			Description string   `json:"textDescription"`
		}
	}
	if err = w.get(ctx, w.base+"/stations/"+url.PathEscape(stations.Features[0].Properties.ID)+"/observations/latest", &observation); err != nil {
		w.storeError(ctx, err)
		return
	}
	p := observation.Properties
	if p.Temperature.Value == nil {
		w.storeError(ctx, fmt.Errorf("NO OBS DATA"))
		return
	}
	temp := p.Temperature.number()
	feels := temp
	if p.Heat.Value != nil {
		feels = p.Heat.number()
	} else if p.Chill.Value != nil {
		feels = p.Chill.number()
	}
	wind := p.Wind.number()
	if p.Wind.Unit == "wmoUnit:m_s-1" {
		wind *= 3.6
	}
	if w.cfg.Units == "imperial" {
		wind *= .621371
	}
	var forecast struct {
		Properties struct {
			Periods []struct {
				Day         bool    `json:"isDaytime"`
				Temperature float64 `json:"temperature"`
				Unit        string  `json:"temperatureUnit"`
				Start       string  `json:"startTime"`
				Condition   string  `json:"shortForecast"`
			}
		}
	}
	if err = w.get(ctx, w.forecastURL, &forecast); err != nil {
		w.storeError(ctx, err)
		return
	}
	d := &Data{Temp: w.temperature(temp), Feels: w.temperature(feels), High: w.temperature(temp), Low: w.temperature(temp), Wind: wind, Degrees: int(p.Direction.number()), Humidity: int(p.Humidity.number()), Condition: p.Description, Fetched: time.Now()}
	// Pair each daytime forecast with the following night, even when the first
	// returned period is tonight rather than today's daytime period.
	periods := forecast.Properties.Periods
	gotHi, gotLow := false, false
	dayCount := 0
	for i, period := range periods {
		v := w.forecastTemp(period.Temperature, period.Unit)
		if period.Day && !gotHi {
			d.High = v
			gotHi = true
		}
		if !period.Day && !gotLow {
			d.Low = v
			gotLow = true
		}
		if !period.Day {
			continue
		}
		dayCount++
		if dayCount == 1 {
			continue
		}
		if len(d.Days) == 3 {
			break
		}
		start, err := time.Parse(time.RFC3339, period.Start)
		if err != nil {
			continue
		}
		low := v
		if i+1 < len(periods) && !periods[i+1].Day {
			low = w.forecastTemp(periods[i+1].Temperature, periods[i+1].Unit)
		}
		d.Days = append(d.Days, Day{start, v, low, period.Condition})
	}
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	w.data = d
	w.err = ""
	w.mu.Unlock()
}
func parseAlerts(raw json.RawMessage) ([]Alert, error) {
	var response struct {
		Features []struct {
			Properties struct {
				Alert
				Parameters  map[string]json.RawMessage `json:"parameters"`
				Description string                     `json:"description"`
			}
		}
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("INVALID ALERT DATA")
	}
	if response.Features == nil {
		return nil, fmt.Errorf("INVALID ALERT DATA")
	}
	alerts := []Alert{}
	for _, f := range response.Features {
		a := f.Properties.Alert
		if a.Event == "" {
			continue
		}
		keys := make([]string, 0, len(f.Properties.Parameters))
		for k := range f.Properties.Parameters {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := strings.ToUpper(string(f.Properties.Parameters[k]))
			key := strings.ToLower(k)
			if strings.Contains(key, "damagethreat") {
				for _, level := range []string{"CONSIDERABLE", "DESTRUCTIVE", "CATASTROPHIC"} {
					if strings.Contains(v, level) {
						a.DamageThreat = level
					}
				}
			}
			if key == "pds" || strings.Contains(key, "particularlydangerous") {
				if strings.Contains(v, "TRUE") || strings.Contains(v, "YES") || strings.Contains(v, "PDS") {
					a.PDS = true
				}
			}
		}
		if strings.Contains(strings.ToUpper(a.Headline+" "+f.Properties.Description), "PARTICULARLY DANGEROUS SITUATION") {
			a.PDS = true
		}
		alerts = append(alerts, a)
	}
	return alerts, nil
}
func (w *Weather) fetchAlerts(ctx context.Context) {
	var raw json.RawMessage
	err := w.get(ctx, fmt.Sprintf("%s/alerts/active?point=%g,%g", w.base, *w.cfg.Lat, *w.cfg.Lon), &raw)
	var alerts []Alert
	if err == nil {
		alerts, err = parseAlerts(raw)
	}
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.alertErr = err.Error()
		return
	}
	w.alerts = alerts
	w.alertErr = ""
	w.alertsChecked = true
}
func activeAlerts(alerts []Alert, now time.Time) []Alert {
	out := []Alert{}
	for _, a := range alerts {
		if exp, err := time.Parse(time.RFC3339, a.Expires); err == nil && !now.Before(exp) {
			continue
		}
		out = append(out, a)
	}
	return out
}
func takeover(a Alert) bool {
	if a.PDS {
		return true
	}
	if strings.Contains(a.Event, "Tornado Warning") || strings.Contains(a.Event, "Flash Flood Emergency") {
		return true
	}
	return (strings.Contains(a.Event, "Severe Thunderstorm Warning") && (a.DamageThreat == "CONSIDERABLE" || a.DamageThreat == "DESTRUCTIVE")) || (strings.Contains(a.Event, "Flash Flood Warning") && (a.DamageThreat == "CONSIDERABLE" || a.DamageThreat == "CATASTROPHIC"))
}
func (w *Weather) DebugAlert(kind string) error {
	a := Alert{Severity: "Severe", Urgency: "Immediate", Certainty: "Observed", Expires: time.Now().Add(time.Hour).Format(time.RFC3339)}
	switch kind {
	case "clear":
	case "watch":
		a.Event = "Severe Thunderstorm Watch"
		a.Severity = "Moderate"
		a.Certainty = "Possible"
	case "stsw":
		a.Event = "Severe Thunderstorm Warning"
		a.DamageThreat = "CONSIDERABLE"
	case "destructive":
		a.Event = "Severe Thunderstorm Warning"
		a.DamageThreat = "DESTRUCTIVE"
	case "tornado":
		a.Event = "Tornado Warning"
	case "pds":
		a.Event = "Tornado Warning"
		a.PDS = true
	case "flood":
		a.Event = "Flash Flood Warning"
		a.DamageThreat = "CONSIDERABLE"
	default:
		return fmt.Errorf("unknown alert kind")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.alerts = []Alert{}
	if kind != "clear" {
		w.alerts = append(w.alerts, a)
	}
	w.alertsChecked = true
	w.alertErr = ""
	return nil
}
