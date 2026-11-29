package clock

import (
	"context"
	"image"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func testClock(t *testing.T) *Clock {
	t.Helper()
	m, err := New([]byte(`{"api_key":"test-secret","location":"Pittsburgh, PA","timezone":"America/New_York"}`))
	if err != nil {
		t.Fatal(err)
	}
	return m.(*Clock)
}

func TestWeatherFetchAndRetainLastGood(t *testing.T) {
	c := testClock(t)
	c.client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if q.Get("appid") != "test-secret" || q.Get("q") != "Pittsburgh, PA" || q.Get("units") != "imperial" {
			t.Error("wrong weather query")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"main":{"temp":72,"temp_max":78,"temp_min":65,"feels_like":71,"humidity":50},"weather":[{"description":"clear sky"}],"wind":{"speed":5,"deg":270},"name":"Pittsburgh"}`))}, nil
	})}
	c.fetch(context.Background())
	w, err := c.snapshot()
	if w == nil || err != "" || w.Temp != 72 || w.City != "Pittsburgh" {
		t.Fatalf("weather: %+v %s", w, err)
	}
	c.client.Transport = transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	c.fetch(context.Background())
	next, label := c.snapshot()
	if next != w || label != "RATE LIMITED" {
		t.Fatal("failed fetch discarded last good weather")
	}
	if c.Status()["has_weather"] != true {
		t.Fatal("missing cached-weather status")
	}
}

func TestStopCancelsInFlightRequestAndStartIsIdempotent(t *testing.T) {
	c := testClock(t)
	entered := make(chan struct{}, 10)
	var active atomic.Int32
	c.client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		active.Add(1)
		defer active.Add(-1)
		entered <- struct{}{}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	for i := 0; i < 5; i++ {
		c.Start(context.Background())
		c.Start(context.Background())
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("worker did not start")
		}
		// Rendering remains independent of the stalled request.
		done := make(chan struct{})
		go func() { c.Render(image.NewRGBA(image.Rect(0, 0, 128, 192)), time.Now()); close(done) }()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("weather blocked render")
		}
		stopped := make(chan struct{})
		go func() { c.Stop(); close(stopped) }()
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal("Stop did not cancel request")
		}
		if active.Load() != 0 {
			t.Fatal("weather worker leaked")
		}
	}
}

func TestConfigValidationAndTimezone(t *testing.T) {
	for _, raw := range []string{`{"units":"kelvin"}`, `{"fps":0}`, `{"timezone":"Not/AZone"}`, `null`, `{"api_key":123}`} {
		if _, err := New([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	c := testClock(t)
	winter := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC).In(c.zone)
	summer := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC).In(c.zone)
	_, w := winter.Zone()
	_, s := summer.Zone()
	if w != -5*3600 || s != -4*3600 {
		t.Fatal("timezone DST not respected")
	}
}

func TestWeatherTimeoutIsReportedWithoutLeakingKey(t *testing.T) {
	c := testClock(t)
	c.client = &http.Client{Timeout: 20 * time.Millisecond, Transport: transport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })}
	c.fetch(context.Background())
	w, err := c.snapshot()
	if w != nil || err != "TIMED OUT" || strings.Contains(err, c.cfg.APIKey) {
		t.Fatalf("unexpected timeout status: %s", err)
	}
}
