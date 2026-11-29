package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pitwall/internal/modules/common"
	"pitwall/internal/modules/f1countdown"
)

const feedQuery = `{"query":"{ f1LiveTimingState { SessionInfo SessionStatus } }"}`

// Monitor keeps the calendar and feed state available regardless of the
// currently rendered display module.
type Monitor struct {
	mu           sync.RWMutex
	snapshot     Snapshot
	feedFetched  time.Time
	feedEndpoint string
	calendar     common.Worker
	feed         common.Worker
	client       *http.Client
}

func NewMonitor(host string, port int) *Monitor {
	m := &Monitor{client: &http.Client{Timeout: 10 * time.Second}}
	m.SetFeedEndpoint(host, port)
	return m
}

func (m *Monitor) SetFeedEndpoint(host string, port int) {
	if host == "" {
		host = "localhost"
	}
	if port == 0 {
		port = 10101
	}
	m.mu.Lock()
	m.feedEndpoint = "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)) + "/api/graphql"
	m.mu.Unlock()
}

func (m *Monitor) Start(ctx context.Context) {
	m.calendar.Start(ctx, 4*time.Hour, m.fetchCalendar)
	m.feed.Start(ctx, 5*time.Second, m.fetchFeed)
}

func (m *Monitor) Stop() { m.calendar.Stop(); m.feed.Stop() }

func (m *Monitor) Snapshot(now time.Time) Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.snapshot
	s.Sessions = append([]f1countdown.Session(nil), s.Sessions...)
	s.Feed.Healthy = s.Feed.Healthy && now.Sub(m.feedFetched) < 15*time.Second
	return s
}

func (m *Monitor) fetchCalendar(ctx context.Context) {
	now := time.Now().UTC()
	years := []int{now.Year()}
	if now.Month() >= 11 {
		years = append(years, now.Year()+1)
	}
	var all []f1countdown.Session
	var fetchErr error
	for _, year := range years {
		var raw json.RawMessage
		err := common.JSON(ctx, m.client, "GET", fmt.Sprintf("https://api.jolpi.ca/ergast/f1/%d/races.json?limit=100", year), nil, &raw)
		if err == nil {
			var part []f1countdown.Session
			part, err = f1countdown.ParseSchedule(raw)
			all = append(all, part...)
		}
		if err != nil {
			fetchErr = err
		}
	}
	if ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if fetchErr != nil && len(all) > 0 {
		seen := map[string]bool{}
		for _, session := range all {
			seen[session.Race+session.Kind+session.Start.String()] = true
		}
		for _, session := range m.snapshot.Sessions {
			key := session.Race + session.Kind + session.Start.String()
			if !seen[key] {
				all = append(all, session)
			}
		}
		sort.Slice(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
	}
	if len(all) > 0 {
		m.snapshot.Sessions = all
	}
	if fetchErr != nil {
		m.snapshot.ScheduleError = fetchErr.Error()
	} else {
		m.snapshot.ScheduleError = ""
	}
}

func (m *Monitor) fetchFeed(ctx context.Context) {
	m.mu.RLock()
	endpoint := m.feedEndpoint
	m.mu.RUnlock()
	var response struct {
		Data struct {
			State json.RawMessage `json:"f1LiveTimingState"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	err := common.JSON(ctx, m.client, "POST", endpoint, strings.NewReader(feedQuery), &response)
	var fields struct {
		SessionInfo   json.RawMessage `json:"SessionInfo"`
		SessionStatus json.RawMessage `json:"SessionStatus"`
	}
	var info struct {
		Name, StartDate, GmtOffset string
		Meeting                    struct{ GmtOffset string }
	}
	var status struct{ Status string }
	if err == nil {
		if len(response.Errors) > 0 || len(response.Data.State) == 0 || string(response.Data.State) == "null" {
			err = fmt.Errorf("no live timing data")
		} else {
			err = json.Unmarshal(response.Data.State, &fields)
			if err == nil {
				err = decodeFeedField(fields.SessionInfo, &info)
			}
			if err == nil {
				err = decodeFeedField(fields.SessionStatus, &status)
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.snapshot.Feed.Healthy = false
		m.snapshot.Feed.Error = err.Error()
		return
	}
	offset := info.GmtOffset
	if offset == "" {
		offset = info.Meeting.GmtOffset
	}
	start := parseFeedStart(info.StartDate, offset)
	if start.IsZero() || info.Name == "" {
		m.snapshot.Feed.Healthy = false
		m.snapshot.Feed.Error = "timing feed has no session identity"
		return
	}
	previous := m.snapshot.Feed
	feed := Feed{Healthy: true, Session: info.Name, Start: start, Status: status.Status}
	if previous.Start.Equal(start) && previous.Session == feed.Session {
		feed.FinishedAt = previous.FinishedAt
	}
	if finished(feed.Status) && feed.FinishedAt.IsZero() {
		feed.FinishedAt = time.Now()
	}
	m.snapshot.Feed = feed
	m.feedFetched = time.Now()
}

func decodeFeedField(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return fmt.Errorf("missing feed field")
	}
	if raw[0] == '"' {
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return err
		}
		raw = []byte(encoded)
	}
	return json.Unmarshal(raw, dst)
}

func parseFeedStart(value, offset string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	var sign, h, min int
	if strings.HasPrefix(offset, "-") {
		sign = -1
	} else {
		sign = 1
	}
	_, _ = fmt.Sscanf(strings.TrimLeft(offset, "+-"), "%d:%d", &h, &min)
	zone := time.FixedZone("F1", sign*(h*3600+min*60))
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, zone); err == nil {
			return t
		}
	}
	return time.Time{}
}
