package automation

import (
	"testing"
	"time"

	"pitwall/internal/modules/f1countdown"
)

func TestF1PresetTransitionsAndFallback(t *testing.T) {
	start := time.Date(2026, 11, 8, 18, 0, 0, 0, time.UTC)
	session := f1countdown.Session{Race: "Test Grand Prix", Kind: "RACE", Start: start}
	config := Config{Enabled: true, Rules: Preset()}
	s := Snapshot{Sessions: []f1countdown.Session{session}}
	check := func(at time.Time, want string) {
		t.Helper()
		if got := Evaluate(config, s, "home", at).Mode; got != want {
			t.Fatalf("at %v got %s, want %s", at, got, want)
		}
	}
	check(start.Add(-11*time.Minute), "home")
	check(start.Add(-10*time.Minute), "f1_countdown")
	s.Feed = Feed{Healthy: true, Session: "Race", Start: start, Status: "Started"}
	check(start.Add(-9*time.Minute), "f1_timing")
	check(start.Add(3*time.Hour), "f1_timing") // delayed race
	s.Feed.Healthy = false
	check(start.Add(3*time.Hour), "f1_countdown")
	s.Feed.Healthy = true
	s.Feed.Status = "Finished"
	s.Feed.FinishedAt = start.Add(3 * time.Hour)
	check(start.Add(3*time.Hour+9*time.Minute), "f1_timing")
	check(start.Add(3*time.Hour+10*time.Minute), "home")
}

func TestDailyOvernightAndPriority(t *testing.T) {
	loc := time.FixedZone("test", -5*3600)
	config := Config{Enabled: true, Rules: []Rule{
		{ID: "night", Name: "Night", Enabled: true, Trigger: "daily", StartTime: "22:00", EndTime: "07:00", Mode: "clock", Priority: 10},
		{ID: "evening", Name: "Evening", Enabled: true, Trigger: "daily", StartTime: "23:00", EndTime: "23:59", Mode: "weather", Priority: 20},
	}}
	for hour, want := range map[int]string{6: "clock", 12: "home", 22: "clock", 23: "weather"} {
		at := time.Date(2026, 11, 7, hour, 30, 0, 0, loc)
		if got := Evaluate(config, Snapshot{}, "home", at).Mode; got != want {
			t.Fatalf("hour %d got %s, want %s", hour, got, want)
		}
	}
}

func TestRejectInvalidRules(t *testing.T) {
	r := Preset()[0]
	r.AfterMinutes = 121
	if err := Validate(Config{Rules: []Rule{r}}, func(string) bool { return true }); err == nil {
		t.Fatal("accepted invalid session offset")
	}
	r.AfterMinutes = 10
	r.Mode = "missing"
	if err := Validate(Config{Rules: []Rule{r}}, func(s string) bool { return s == "home" }); err == nil {
		t.Fatal("accepted unknown mode")
	}
}

func TestFeedFieldFormats(t *testing.T) {
	var info struct{ Name string }
	for _, raw := range []string{`{"Name":"Race"}`, `"{\"Name\":\"Race\"}"`} {
		if err := decodeFeedField([]byte(raw), &info); err != nil || info.Name != "Race" {
			t.Fatalf("%s: %v, %+v", raw, err, info)
		}
	}
}
