package f1countdown

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestScheduleParsingAndSessionSelection(t *testing.T) {
	raw := []byte(`{"MRData":{"RaceTable":{"Races":[{"raceName":"Test Grand Prix","date":"2026-09-27","time":"14:00:00Z","FirstPractice":{"date":"2026-09-25","time":"10:00:00Z"},"Qualifying":{"date":"2026-09-26","time":"13:00:00Z"},"SprintShootout":{"date":"2026-09-25","time":"14:00:00Z"},"SprintQualifying":{"date":"2026-09-25","time":"14:00:00Z"},"ThirdPractice":{"date":"bad"}}]}}}`)
	ss, err := parseSchedule(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 4 || ss[3].Kind != "RACE" || ss[3].Start.Day() != 27 {
		t.Fatalf("wrong sessions: %+v", ss)
	}
	m, _ := New(nil)
	c := m.(*Countdown)
	c.sessions = ss
	at := time.Date(2026, 9, 25, 10, 30, 0, 0, time.UTC)
	if c.next(at).Kind != "FP1" {
		t.Fatal("live practice was skipped")
	}
	c.cfg.All = false
	if c.next(at).Kind != "SPRINT QUAL" {
		t.Fatal("practice filter ignored")
	}
	if c.next(time.Date(2026, 9, 27, 16, 5, 0, 0, time.UTC)) != nil {
		t.Fatal("ended session still live")
	}
	for _, when := range []time.Time{at.Add(-48 * time.Hour), at.Add(-3 * time.Hour), at.Add(-45 * time.Minute), at, ss[3].Start.Add(5 * time.Minute)} {
		img := image.NewRGBA(image.Rect(0, 0, 128, 192))
		c.Render(img, when)
		for _, h := range []int{55, 111} {
			c.RenderWidget(image.NewRGBA(image.Rect(0, 0, 128, h)), when)
		}
	}
}
func TestFetchFailureRetainsSchedule(t *testing.T) {
	m, _ := New(nil)
	c := m.(*Countdown)
	c.client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"MRData":{"RaceTable":{"Races":[{"raceName":"Test GP","date":"2030-01-01","time":"12:00:00Z"}]}}}`))}, nil
	})}
	c.fetch(context.Background())
	if len(c.sessions) == 0 {
		t.Fatal("schedule missing")
	}
	c.client.Transport = transport(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline") })
	c.fetch(context.Background())
	if len(c.sessions) == 0 || c.err == "" {
		t.Fatal("failure dropped cached schedule")
	}
}
func TestCountdownStopsRequest(t *testing.T) {
	m, _ := New(json.RawMessage(`{}`))
	c := m.(*Countdown)
	started := make(chan struct{})
	c.client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		select {
		case <-started:
		default:
			close(started)
		}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	c.Start(context.Background())
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	done := make(chan struct{})
	go func() { c.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("request not cancelled")
	}
}
