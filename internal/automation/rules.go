package automation

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"pitwall/internal/modules/f1countdown"
)

// Rule is deliberately typed: browser and future mobile clients edit the same
// safe set of conditions and actions, without executing user-supplied code.
type Rule struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Enabled       bool     `json:"enabled"`
	Trigger       string   `json:"trigger"` // f1_session or daily
	SessionKinds  []string `json:"session_kinds,omitempty"`
	BeforeMinutes int      `json:"before_minutes,omitempty"`
	AfterMinutes  int      `json:"after_minutes,omitempty"`
	StartTime     string   `json:"start_time,omitempty"` // device-local HH:MM
	EndTime       string   `json:"end_time,omitempty"`
	Feed          string   `json:"feed,omitempty"` // any, healthy, unavailable
	Mode          string   `json:"mode"`
	Priority      int      `json:"priority"`
}

type Config struct {
	Enabled bool   `json:"enabled"`
	Rules   []Rule `json:"rules"`
}

func Preset() []Rule {
	return []Rule{
		{ID: "f1-timing", Name: "F1 live timing", Enabled: true, Trigger: "f1_session", BeforeMinutes: 10, AfterMinutes: 10, Feed: "healthy", Mode: "f1_timing", Priority: 60},
		{ID: "f1-fallback", Name: "F1 timing fallback", Enabled: true, Trigger: "f1_session", BeforeMinutes: 10, AfterMinutes: 10, Feed: "unavailable", Mode: "f1_countdown", Priority: 50},
	}
}

func Validate(c Config, knownMode func(string) bool) error {
	if len(c.Rules) > 50 {
		return fmt.Errorf("at most 50 rules are supported")
	}
	ids := map[string]bool{}
	for _, r := range c.Rules {
		if r.ID == "" || len(r.ID) > 64 || ids[r.ID] {
			return fmt.Errorf("rule IDs must be unique and 1..64 characters")
		}
		ids[r.ID] = true
		if strings.TrimSpace(r.Name) == "" || len(r.Name) > 80 {
			return fmt.Errorf("rule %s needs a name of at most 80 characters", r.ID)
		}
		if r.Mode == "" || knownMode != nil && !knownMode(r.Mode) {
			return fmt.Errorf("rule %s has an unknown display mode", r.ID)
		}
		if r.Priority < 0 || r.Priority > 100 {
			return fmt.Errorf("rule %s priority must be 0..100", r.ID)
		}
		switch r.Trigger {
		case "f1_session":
			if r.BeforeMinutes < 0 || r.BeforeMinutes > 120 || r.AfterMinutes < 0 || r.AfterMinutes > 120 {
				return fmt.Errorf("rule %s session offsets must be 0..120 minutes", r.ID)
			}
			if r.Feed != "any" && r.Feed != "healthy" && r.Feed != "unavailable" {
				return fmt.Errorf("rule %s has an invalid feed condition", r.ID)
			}
			for _, k := range r.SessionKinds {
				if !validKind(k) {
					return fmt.Errorf("rule %s has an invalid session type", r.ID)
				}
			}
		case "daily":
			if _, ok := minuteOfDay(r.StartTime); !ok {
				return fmt.Errorf("rule %s needs a valid start time", r.ID)
			}
			if _, ok := minuteOfDay(r.EndTime); !ok || r.StartTime == r.EndTime {
				return fmt.Errorf("rule %s needs a different end time", r.ID)
			}
			if r.Feed != "" && r.Feed != "any" {
				return fmt.Errorf("rule %s cannot use a feed condition", r.ID)
			}
		default:
			return fmt.Errorf("rule %s has an invalid trigger", r.ID)
		}
	}
	return nil
}

func validKind(k string) bool {
	switch k {
	case "FP1", "FP2", "FP3", "SPRINT QUAL", "SPRINT", "QUALIFYING", "RACE":
		return true
	}
	return false
}

func minuteOfDay(v string) (int, bool) {
	if len(v) != 5 || v[2] != ':' {
		return 0, false
	}
	var h, m int
	if _, err := fmt.Sscanf(v, "%02d:%02d", &h, &m); err != nil || h > 23 || m > 59 || h < 0 || m < 0 {
		return 0, false
	}
	return h*60 + m, true
}

type Feed struct {
	Healthy    bool      `json:"healthy"`
	Session    string    `json:"session,omitempty"`
	Start      time.Time `json:"start,omitempty"`
	Status     string    `json:"status,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type Snapshot struct {
	Sessions      []f1countdown.Session
	Feed          Feed
	ScheduleError string
}

type Decision struct {
	Mode   string `json:"mode"`
	RuleID string `json:"rule_id,omitempty"`
	Reason string `json:"reason"`
}

func Evaluate(c Config, s Snapshot, preferred string, now time.Time) Decision {
	base := Decision{Mode: preferred, Reason: "Preferred display"}
	if !c.Enabled {
		return base
	}
	rules := append([]Rule(nil), c.Rules...)
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].Priority > rules[j].Priority })
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if r.Trigger == "daily" {
			start, _ := minuteOfDay(r.StartTime)
			end, _ := minuteOfDay(r.EndTime)
			at := now.Hour()*60 + now.Minute()
			active := (start < end && at >= start && at < end) || (start > end && (at >= start || at < end))
			if active {
				return Decision{Mode: r.Mode, RuleID: r.ID, Reason: r.Name}
			}
			continue
		}
		for _, session := range s.Sessions {
			if !kindAllowed(r.SessionKinds, session.Kind) || !sessionActive(r, session, s.Feed, now) {
				continue
			}
			healthy := feedMatches(s.Feed, session)
			if r.Feed == "healthy" && !healthy || r.Feed == "unavailable" && healthy {
				continue
			}
			return Decision{Mode: r.Mode, RuleID: r.ID, Reason: r.Name + " · " + session.Kind + " · " + session.Race}
		}
	}
	return base
}

func kindAllowed(kinds []string, kind string) bool {
	if len(kinds) == 0 {
		return true
	}
	for _, k := range kinds {
		if k == kind {
			return true
		}
	}
	return false
}

func feedMatches(feed Feed, session f1countdown.Session) bool {
	return feed.Healthy && sameSession(feed, session)
}

func sameSession(feed Feed, session f1countdown.Session) bool {
	if feed.Start.IsZero() || feed.Session == "" {
		return false
	}
	if d := feed.Start.Sub(session.Start); d < -4*time.Hour || d > 4*time.Hour {
		return false
	}
	name := strings.ToUpper(feed.Session)
	switch session.Kind {
	case "RACE":
		return strings.Contains(name, "RACE") && !strings.Contains(name, "SPRINT")
	case "SPRINT":
		return strings.Contains(name, "SPRINT") && !strings.Contains(name, "QUAL") && !strings.Contains(name, "SHOOTOUT")
	case "QUALIFYING":
		return strings.Contains(name, "QUAL") && !strings.Contains(name, "SPRINT")
	case "SPRINT QUAL":
		return strings.Contains(name, "SPRINT") && (strings.Contains(name, "QUAL") || strings.Contains(name, "SHOOTOUT"))
	default:
		return strings.Contains(name, session.Kind) || strings.Contains(name, strings.Replace(session.Kind, "FP", "PRACTICE ", 1))
	}
}

func sessionActive(r Rule, session f1countdown.Session, feed Feed, now time.Time) bool {
	if now.Before(session.Start.Add(-time.Duration(r.BeforeMinutes) * time.Minute)) {
		return false
	}
	end := session.ExpectedEnd().Add(time.Duration(r.AfterMinutes) * time.Minute)
	if sameSession(feed, session) {
		if !feed.FinishedAt.IsZero() {
			end = feed.FinishedAt.Add(time.Duration(r.AfterMinutes) * time.Minute)
		} else if !finished(feed.Status) {
			// Live sessions may run late. Cap the extension if the source never finishes.
			end = session.Start.Add(6 * time.Hour)
		}
	}
	return now.Before(end)
}

func finished(status string) bool {
	switch strings.ToUpper(status) {
	case "FINISHED", "FINALISED", "FINALIZED", "ENDED":
		return true
	}
	return false
}
