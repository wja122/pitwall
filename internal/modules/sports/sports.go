// Package sports provides a favourite-team scoreboard and a multi-sport slate.
package sports

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"net/url"
	"pitwall/internal/modules/common"
	"sort"
	"strings"
	"sync"
	"time"

	"pitwall/internal/display"
	"pitwall/internal/modules"
)

var white = color.RGBA{238, 243, 249, 255}
var dim = color.RGBA{155, 168, 183, 255}
var muted = color.RGBA{102, 116, 132, 255}
var blue = color.RGBA{82, 181, 244, 255}
var green = color.RGBA{82, 214, 145, 255}
var yellow = color.RGBA{245, 195, 80, 255}

func t(img draw.Image, x, y int, s string, c color.RGBA) { display.DrawSmallText(img, x, y, s, c) }
func large(img draw.Image, x, y, scale int, s string, c color.RGBA) {
	display.DrawText(img, x, y, scale, s, c)
}
func line(img draw.Image, y int) {
	display.FillRect(img, image.Rect(7, y, 121, y+1), color.RGBA{39, 47, 58, 255})
}

type Team struct {
	Abbr string `json:"abbreviation"`
	Name string `json:"name"`
}
type Game struct {
	ID        int    `json:"id"`
	Date      string `json:"date"`
	DateTime  string `json:"datetime"`
	Status    string `json:"status"`
	State     string `json:"status_state"`
	Period    int    `json:"period"`
	Time      string `json:"time"`
	Home      Team   `json:"home_team"`
	Away      Team   `json:"visitor_team"`
	HomeScore int    `json:"home_team_score"`
	AwayScore int    `json:"visitor_team_score"`
	HQ1       *int   `json:"home_team_q1"`
	HQ2       *int   `json:"home_team_q2"`
	HQ3       *int   `json:"home_team_q3"`
	HQ4       *int   `json:"home_team_q4"`
	AQ1       *int   `json:"visitor_team_q1"`
	AQ2       *int   `json:"visitor_team_q2"`
	AQ3       *int   `json:"visitor_team_q3"`
	AQ4       *int   `json:"visitor_team_q4"`
	NBAHQ1    *int   `json:"home_q1"`
	NBAHQ2    *int   `json:"home_q2"`
	NBAHQ3    *int   `json:"home_q3"`
	NBAHQ4    *int   `json:"home_q4"`
	NBAAQ1    *int   `json:"visitor_q1"`
	NBAAQ2    *int   `json:"visitor_q2"`
	NBAAQ3    *int   `json:"visitor_q3"`
	NBAAQ4    *int   `json:"visitor_q4"`
	Event     string `json:"-"`
	League    string `json:"-"`
}
type Module struct {
	mu                      sync.RWMutex
	name, key, league, team string
	games                   []Game
	f1games                 []Game
	f1updated               time.Time
	err                     string
	updated                 time.Time
	worker                  common.Worker
	client                  *http.Client
}

func ScoreboardSpec() modules.Spec { return spec("sports_scoreboard", "Favorite team scoreboard") }
func SlateSpec() modules.Spec      { return spec("sports_slate", "Live and upcoming sports") }
func spec(name, description string) modules.Spec {
	return modules.Spec{Name: name, Description: description, DefaultFPS: 1, New: func(raw json.RawMessage) (modules.Module, error) {
		var c map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &c); err != nil {
				return nil, err
			}
		}
		m := &Module{name: name, league: "nfl", client: &http.Client{Timeout: 15 * time.Second}}
		m.SetConfig(c)
		return m, nil
	}}
}
func (m *Module) FPS() int                  { return 1 }
func (m *Module) Start(ctx context.Context) { m.worker.Start(ctx, time.Minute, m.fetch) }
func (m *Module) Stop()                     { m.worker.Stop() }
func (m *Module) SetConfig(c map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := c["api_key"].(string); ok {
		m.key = v
	}
	if v, ok := c["league"].(string); ok && (v == "nba" || v == "nfl") {
		m.league = v
	}
	if v, ok := c["team"].(string); ok {
		m.team = strings.ToUpper(strings.TrimSpace(v))
	}
}
func (m *Module) Config() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return map[string]any{"league": m.league, "team": m.team, "__schema__": map[string]any{"league": map[string]any{"type": "select", "label": "Favorite team league", "options": []map[string]string{{"value": "nfl", "label": "NFL"}, {"value": "nba", "label": "NBA"}}}, "team": map[string]string{"label": "Favorite team abbreviation (e.g. PIT or BOS)"}}}
}
func (m *Module) Status() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return map[string]any{"games": len(m.games), "error": m.err, "updated": m.updated}
}
func (m *Module) fetch(ctx context.Context) {
	m.mu.RLock()
	key, league, team, name := m.key, m.league, m.team, m.name
	m.mu.RUnlock()
	if key == "" {
		m.mu.Lock()
		m.err = "ADD API KEY IN CONFIG"
		m.mu.Unlock()
		return
	}
	leagues := []string{league}
	if name == "sports_slate" {
		leagues = []string{"nfl", "nba"}
	}
	var games []Game
	var failures []string
	for _, l := range leagues {
		path := "https://api.balldontlie.io/v1/games"
		if l == "nfl" {
			path = "https://api.balldontlie.io/nfl/v1/games"
		}
		q := url.Values{}
		q.Set("per_page", "100")
		today := time.Now().UTC()
		for i := -1; i <= 7; i++ {
			q.Add("dates[]", today.AddDate(0, 0, i).Format("2006-01-02"))
		}

		// Bound paging so two leagues remain within the free tier's budget.
		for page := 0; page < 2; page++ {
			req, _ := http.NewRequestWithContext(ctx, "GET", path+"?"+q.Encode(), nil)
			req.Header.Set("Authorization", key)
			resp, err := m.client.Do(req)
			if err != nil {
				failures = append(failures, strings.ToUpper(l)+" FETCH FAILED")
				break
			}
			if resp.StatusCode != 200 {
				resp.Body.Close()
				failures = append(failures, fmt.Sprintf("%s HTTP %d", strings.ToUpper(l), resp.StatusCode))
				break
			}
			var payload struct {
				Data []Game `json:"data"`
				Meta struct {
					NextCursor *int `json:"next_cursor"`
				} `json:"meta"`
			}
			err = json.NewDecoder(resp.Body).Decode(&payload)
			resp.Body.Close()
			if err != nil {
				failures = append(failures, strings.ToUpper(l)+" INVALID DATA")
				break
			}
			for _, g := range payload.Data {
				g.League = l
				if l == "nba" {
					g.HQ1, g.HQ2, g.HQ3, g.HQ4 = g.NBAHQ1, g.NBAHQ2, g.NBAHQ3, g.NBAHQ4
					g.AQ1, g.AQ2, g.AQ3, g.AQ4 = g.NBAAQ1, g.NBAAQ2, g.NBAAQ3, g.NBAAQ4
				}
				if name == "sports_slate" || team == "" || strings.EqualFold(team, g.Home.Abbr) || strings.EqualFold(team, g.Away.Abbr) {
					games = append(games, g)
				}
			}
			if payload.Meta.NextCursor == nil {
				break
			}
			q.Set("cursor", fmt.Sprint(*payload.Meta.NextCursor))
			if page == 1 {
				failures = append(failures, strings.ToUpper(l)+" MORE GAMES")
			}
		}
	}
	if name == "sports_slate" {
		games = append(games, m.fetchF1(ctx)...)
	}
	sort.SliceStable(games, func(i, j int) bool {
		a, b := games[i], games[j]
		if (a.State == "in_progress") != (b.State == "in_progress") {
			return a.State == "in_progress"
		}
		if (a.State == "scheduled") != (b.State == "scheduled") {
			return a.State == "scheduled"
		}
		return gameTime(a).Before(gameTime(b))
	})
	m.mu.Lock()
	if len(failures) == 0 || len(games) > 0 {
		m.games = games
		m.updated = time.Now()
	}
	m.err = strings.Join(failures, " / ")
	m.mu.Unlock()
}

// F1 schedule is cached for four hours independently of the score polling.
func (m *Module) fetchF1(ctx context.Context) []Game {
	m.mu.RLock()
	cached := append([]Game(nil), m.f1games...)
	age := time.Since(m.f1updated)
	m.mu.RUnlock()
	if age < 4*time.Hour {
		return cached
	}
	year := time.Now().Year()
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("https://api.jolpi.ca/ergast/f1/%d/races.json", year), nil)
	resp, err := m.client.Do(req)
	if err != nil {
		return cached
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return cached
	}
	var p struct {
		MRData struct {
			RaceTable struct {
				Races []struct {
					RaceName string `json:"raceName"`
					Date     string `json:"date"`
					Time     string `json:"time"`
				} `json:"Races"`
			} `json:"RaceTable"`
		} `json:"MRData"`
	}
	if json.NewDecoder(resp.Body).Decode(&p) != nil {
		return cached
	}
	var found []Game
	now := time.Now()
	for _, r := range p.MRData.RaceTable.Races {
		start, e := time.Parse(time.RFC3339, r.Date+"T"+r.Time)
		if e == nil && start.After(now) && start.Before(now.Add(8*24*time.Hour)) {
			found = append(found, Game{DateTime: start.Format(time.RFC3339), League: "f1", State: "scheduled", Event: strings.ReplaceAll(r.RaceName, "Grand Prix", "GP")})
		}
	}
	m.mu.Lock()
	m.f1games = found
	m.f1updated = time.Now()
	m.mu.Unlock()
	return found
}
func gameTime(g Game) time.Time {
	for _, s := range []string{g.DateTime, g.Date} {
		if v, e := time.Parse(time.RFC3339, s); e == nil {
			return v
		}
		if v, e := time.Parse("2006-01-02", s); e == nil {
			return v
		}
	}
	return time.Time{}
}
func status(g Game) string {
	if g.State == "scheduled" {
		if d := gameTime(g); !d.IsZero() {
			return strings.ToUpper(d.Local().Format("MON 3:04 PM"))
		}
	}
	if g.State == "final" {
		return "FINAL"
	}
	if g.Period > 0 {
		if g.Time != "" && g.Time != " " {
			return fmt.Sprintf("Q%d %s", g.Period, g.Time)
		}
		return fmt.Sprintf("Q%d", g.Period)
	}
	s := strings.ToUpper(g.Status)
	if s == "" {
		return strings.ToUpper(g.State)
	}
	return s
}
func clip(s string, n int) string {
	r := []rune(strings.ToUpper(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
func (m *Module) Render(img draw.Image, now time.Time) {
	display.FillRect(img, img.Bounds(), color.RGBA{0, 0, 0, 255})
	m.mu.RLock()
	games := append([]Game(nil), m.games...)
	err, updated, name := m.err, m.updated, m.name
	m.mu.RUnlock()
	display.FillRect(img, image.Rect(0, 0, 128, 17), color.RGBA{8, 13, 20, 255})
	if name == "sports_slate" {
		t(img, 7, 6, "SPORTS SLATE", blue)
	} else {
		t(img, 7, 6, "SCOREBOARD", blue)
	}
	if len(games) == 0 {
		msg := "NO GAMES FOUND"
		if err != "" {
			msg = err
		} else if updated.IsZero() {
			msg = "LOADING..."
		}
		common.Small(img, 64, 92, clip(msg, 28), dim)
		return
	}
	if name == "sports_slate" {
		renderSlate(img, games)
	} else {
		renderGame(img, games[0])
	}
	if err != "" || (!updated.IsZero() && time.Since(updated) > 3*time.Minute) {
		t(img, 7, 185, "DATA MAY BE STALE", yellow)
	}
}
func renderGame(img draw.Image, g Game) {
	t(img, 89, 6, strings.ToUpper(g.League), blue)
	t(img, 7, 24, clip(status(g), 28), green)
	for i, team := range []Team{g.Away, g.Home} {
		y := 38 + i*54
		display.FillRect(img, image.Rect(7, y, 10, y+32), []color.RGBA{blue, yellow}[i])
		large(img, 16, y+2, 1, clip(team.Abbr, 4), white)
		t(img, 16, y+14, clip(team.Name, 15), dim)
		score := g.AwayScore
		if i == 1 {
			score = g.HomeScore
		}
		if g.State != "scheduled" {
			s := fmt.Sprint(score)
			x := 122 - display.TextWidth(s, 3)
			large(img, x, y, 3, s, white)
		}
	}
	line(img, 130)
	t(img, 7, 138, "QUARTER SCORES", blue)
	t(img, 57, 149, "1   2   3   4", muted)
	for i, vals := range [][]*int{{g.AQ1, g.AQ2, g.AQ3, g.AQ4}, {g.HQ1, g.HQ2, g.HQ3, g.HQ4}} {
		y := 160 + i*12
		t(img, 7, y, clip([]string{g.Away.Abbr, g.Home.Abbr}[i], 4), dim)
		for j, v := range vals {
			value := "-"
			if v != nil {
				value = fmt.Sprint(*v)
			}
			t(img, 57+j*16, y, value, white)
		}
	}
}
func renderSlate(img draw.Image, games []Game) {
	t(img, 7, 24, "GAMES", green)
	if len(games) > 4 {
		pages := (len(games) + 3) / 4
		page := int(time.Now().Unix()/12) % pages
		start := page * 4
		end := start + 4
		if end > len(games) {
			end = len(games)
		}
		games = games[start:end]
		t(img, 95, 24, fmt.Sprintf("%d/%d", page+1, pages), muted)
	}
	for i, g := range games {
		if i == 4 {
			break
		}
		y := 35 + i*37
		col := blue
		if g.State == "in_progress" {
			col = green
		}
		t(img, 7, y, strings.ToUpper(g.League), col)
		t(img, 43, y, clip(status(g), 20), dim)
		if g.League == "f1" {
			large(img, 7, y+11, 1, clip(g.Event, 19), white)
		} else {
			large(img, 7, y+11, 1, clip(g.Away.Abbr, 4)+" "+clip(g.Home.Abbr, 4), white)
		}
		if g.State != "scheduled" {
			score := fmt.Sprintf("%d-%d", g.AwayScore, g.HomeScore)
			large(img, 122-display.TextWidth(score, 1), y+11, 1, score, white)
		}
		line(img, y+30)
	}
}
