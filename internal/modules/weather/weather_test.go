package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestNWSChainAndUnits(t *testing.T) {
	for _, unit := range []string{"imperial", "metric"} {
		t.Run(unit, func(t *testing.T) {
			m, err := New([]byte(fmt.Sprintf(`{"lat":40.44,"lon":-79.99,"units":%q}`, unit)))
			if err != nil {
				t.Fatal(err)
			}
			w := m.(*Weather)
			w.base = "https://fixture.test"
			var paths []string
			w.client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("User-Agent") == "" {
					t.Error("NWS User-Agent missing")
				}
				paths = append(paths, r.URL.Path)
				body := ""
				switch r.URL.Path {
				case "/points/40.44,-79.99":
					body = `{"properties":{"forecast":"https://fixture.test/forecast","observationStations":"https://fixture.test/stations"}}`
				case "/stations":
					body = `{"features":[{"properties":{"stationIdentifier":"TEST"}}]}`
				case "/stations/TEST/observations/latest":
					body = `{"properties":{"temperature":{"value":20},"heatIndex":{"value":null},"windChill":{"value":18},"windSpeed":{"value":10,"unitCode":"wmoUnit:km_h-1"},"windDirection":{"value":90},"relativeHumidity":{"value":60},"textDescription":"Clear"}}`
				case "/forecast":
					body = `{"properties":{"periods":[{"isDaytime":false,"temperature":50,"temperatureUnit":"F","startTime":"2026-09-25T20:00:00-04:00"},{"isDaytime":true,"temperature":68,"temperatureUnit":"F","startTime":"2026-09-26T08:00:00-04:00","shortForecast":"Sunny"},{"isDaytime":false,"temperature":55,"temperatureUnit":"F","startTime":"2026-09-26T20:00:00-04:00"},{"isDaytime":true,"temperature":77,"temperatureUnit":"F","startTime":"2026-09-27T08:00:00-04:00","shortForecast":"Sunny"},{"isDaytime":false,"temperature":59,"temperatureUnit":"F","startTime":"2026-09-27T20:00:00-04:00"}]}}`
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			w.fetchWeather(context.Background())
			d, _, errText, _, _ := w.snapshot()
			if d == nil || errText != "" {
				t.Fatalf("NWS failed: %s", errText)
			}
			if len(paths) != 4 || len(d.Days) != 1 {
				t.Fatalf("chain or forecasts wrong: %+v", paths)
			}
			if unit == "imperial" {
				if d.Temp != 68 || d.High != 68 || d.Low != 50 || d.Days[0].Low != 59 || math.Abs(d.Wind-6.21371) > .001 {
					t.Fatalf("imperial: %+v", d)
				}
			} else {
				if d.Temp != 20 || d.High != 20 || d.Low != 10 || d.Days[0].High != 25 || d.Days[0].Low != 15 || d.Wind != 10 {
					t.Fatalf("metric: %+v", d)
				}
			}
			w.client.Transport = transport(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline") })
			w.fetchWeather(context.Background())
			cached, _, fetchErr, _, _ := w.snapshot()
			if cached != d || fetchErr == "" {
				t.Fatal("cached weather not retained")
			}
		})
	}
}
func TestAlertParametersExpiryAndDebug(t *testing.T) {
	alerts, err := parseAlerts(json.RawMessage(`{"features":[{"properties":{"event":"Severe Thunderstorm Warning","parameters":{"thunderstormDamageThreat":["DESTRUCTIVE"]}}},{"properties":{"event":"Tornado Warning","parameters":{"PDS":["true"]}}},{"properties":{"event":"Tornado Watch","parameters":null}}]}`))
	if err != nil || len(alerts) != 3 {
		t.Fatal(err)
	}
	if !takeover(alerts[0]) || !alerts[1].PDS || takeover(alerts[2]) {
		t.Fatalf("wrong alert classification: %+v", alerts)
	}
	m, _ := New(nil)
	w := m.(*Weather)
	for _, kind := range []string{"watch", "stsw", "destructive", "tornado", "pds", "flood", "clear"} {
		if err := w.DebugAlert(kind); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		for _, elapsed := range []time.Duration{0, time.Second, 61 * time.Second} {
			w.Render(image.NewRGBA(image.Rect(0, 0, 128, 192)), now.Add(elapsed))
		}
	}
	expired := Alert{Event: "Tornado Warning", Expires: time.Now().Add(-time.Minute).Format(time.RFC3339)}
	if len(activeAlerts([]Alert{expired}, time.Now())) != 0 {
		t.Fatal("expired alert retained")
	}
	if err := w.DebugAlert("bad"); err == nil {
		t.Fatal("unknown debug kind accepted")
	}
}
func TestWeatherWorkersCancelAndRenderConcurrently(t *testing.T) {
	m, _ := New([]byte(`{"lat":0,"lon":0}`))
	w := m.(*Weather)
	started := make(chan struct{}, 2)
	w.client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	w.Start(context.Background())
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("worker did not start")
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 10; n++ {
				_ = w.DebugAlert("pds")
				_ = w.Status()
				w.Render(image.NewRGBA(image.Rect(0, 0, 128, 192)), time.Now())
			}
		}()
	}
	wg.Wait()
	done := make(chan struct{})
	go func() { w.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("workers leaked")
	}
}
