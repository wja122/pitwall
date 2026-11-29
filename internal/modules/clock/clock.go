package clock

import (
	"context"
	"encoding/json"
	"fmt"
	"image/draw"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
	_ "time/tzdata"

	"pitwall/internal/modules"
)

type settings struct {
	APIKey    string `json:"api_key"`
	Location  string `json:"location"`
	Units     string `json:"units"`
	Timezone  string `json:"timezone"`
	FrameRate int    `json:"fps"`
}
type weather struct {
	Temp, High, Low, Feels, Wind float64
	Humidity, Degrees            int
	Description, City            string
	Fetched                      time.Time
}

type Clock struct {
	cfg          settings
	zone         *time.Location
	client       *http.Client
	endpoint     string
	mu           sync.RWMutex
	weather      *weather
	weatherError string
	life         sync.Mutex
	cancel       context.CancelFunc
	done         chan struct{}
}

func Spec() modules.Spec {
	return modules.Spec{Name: "clock", Description: "Local + UTC time with current weather", DefaultFPS: 1, New: New, Fields: []modules.Field{
		{"key": "api_key", "label": "OpenWeatherMap API Key", "type": "password", "required": false, "placeholder": "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", "hint": "Optional — shows live weather under the clock. Free tier at openweathermap.org"},
		{"key": "location", "label": "Location", "type": "text", "required": false, "placeholder": "Pittsburgh, PA", "hint": "City name for clock weather display"},
		{"key": "units", "label": "Units", "type": "select", "required": false, "default": "imperial", "options": []map[string]string{{"value": "imperial", "label": "Imperial (°F)"}, {"value": "metric", "label": "Metric (°C)"}}},
		{"key": "timezone", "label": "Timezone", "type": "text", "required": false, "placeholder": "America/New_York", "hint": "Leave blank to use the device timezone"},
	}}
}

func New(raw json.RawMessage) (modules.Module, error) {
	cfg := settings{Location: "Pittsburgh, PA", Units: "imperial", FrameRate: 1}
	if len(raw) > 0 {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			return nil, fmt.Errorf("clock config must be an object")
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, fmt.Errorf("invalid clock settings")
		}
	}
	if cfg.Units != "imperial" && cfg.Units != "metric" {
		return nil, fmt.Errorf("units must be imperial or metric")
	}
	if cfg.FrameRate < 1 || cfg.FrameRate > 120 {
		return nil, fmt.Errorf("fps must be 1..120")
	}
	zone := time.Local
	if cfg.Timezone != "" {
		var err error
		zone, err = time.LoadLocation(cfg.Timezone)
		if err != nil {
			return nil, fmt.Errorf("invalid timezone")
		}
	}
	return &Clock{cfg: cfg, zone: zone, client: &http.Client{Timeout: 10 * time.Second}, endpoint: "https://api.openweathermap.org/data/2.5/weather"}, nil
}

func (c *Clock) Start(parent context.Context) {
	c.life.Lock()
	defer c.life.Unlock()
	if c.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	c.cancel = cancel
	c.done = make(chan struct{})
	go func() {
		defer close(c.done)
		if c.cfg.APIKey == "" {
			return
		}
		for {
			if ctx.Err() != nil {
				return
			}
			c.fetch(ctx)
			timer := time.NewTimer(10 * time.Minute)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}
func (c *Clock) Stop() {
	c.life.Lock()
	defer c.life.Unlock()
	if c.cancel != nil {
		c.cancel()
		<-c.done
		c.cancel = nil
	}
}
func (c *Clock) FPS() int { return c.cfg.FrameRate }
func (c *Clock) Config() map[string]any {
	return map[string]any{"api_key": c.cfg.APIKey, "location": c.cfg.Location, "units": c.cfg.Units, "timezone": c.cfg.Timezone, "fps": c.cfg.FrameRate, "__schema__": map[string]any{"api_key": map[string]any{"type": "password"}, "units": map[string]any{"type": "select", "options": Spec().Fields[2]["options"]}}}
}
func (c *Clock) snapshot() (*weather, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.weather, c.weatherError
}
func (c *Clock) Status() map[string]any {
	w, err := c.snapshot()
	var age any
	var weatherErr any
	if w != nil {
		age = int(time.Since(w.Fetched).Seconds())
	}
	if err != "" {
		weatherErr = err
	}
	return map[string]any{"has_weather": w != nil, "location": c.cfg.Location, "weather_error": weatherErr, "weather_age_s": age}
}
func (c *Clock) fail(message string) { c.mu.Lock(); c.weatherError = message; c.mu.Unlock() }

func (c *Clock) fetch(ctx context.Context) {
	u, err := url.Parse(c.endpoint)
	if err != nil {
		c.fail("FETCH FAILED")
		return
	}
	q := u.Query()
	q.Set("q", c.cfg.Location)
	q.Set("appid", c.cfg.APIKey)
	q.Set("units", c.cfg.Units)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		c.fail("FETCH FAILED")
		return
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if e, ok := err.(interface{ Timeout() bool }); ok && e.Timeout() {
			c.fail("TIMED OUT")
		} else {
			c.fail("FETCH FAILED")
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		labels := map[int]string{401: "KEY INACTIVE", 404: "CITY NOT FOUND", 429: "RATE LIMITED"}
		label := labels[resp.StatusCode]
		if label == "" {
			label = "FETCH FAILED"
		}
		c.fail(label)
		return
	}
	var data struct {
		Main *struct {
			Temp     float64 `json:"temp"`
			High     float64 `json:"temp_max"`
			Low      float64 `json:"temp_min"`
			Feels    float64 `json:"feels_like"`
			Humidity int     `json:"humidity"`
		} `json:"main"`
		Weather []struct {
			Description string `json:"description"`
		} `json:"weather"`
		Wind struct {
			Speed   float64 `json:"speed"`
			Degrees int     `json:"deg"`
		} `json:"wind"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data); err != nil || data.Main == nil || len(data.Weather) == 0 {
		c.fail("INVALID WEATHER DATA")
		return
	}
	w := &weather{Temp: data.Main.Temp, High: data.Main.High, Low: data.Main.Low, Feels: data.Main.Feels, Humidity: data.Main.Humidity, Wind: data.Wind.Speed, Degrees: data.Wind.Degrees, Description: data.Weather[0].Description, City: data.Name, Fetched: time.Now()}
	c.mu.Lock()
	c.weather = w
	c.weatherError = ""
	c.mu.Unlock()
}

// Render only reads a snapshot. HTTP requests and lifecycle waits never run here.
func (c *Clock) Render(img draw.Image, now time.Time) { c.render(img, now.In(c.zone)) }
