package sports

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFetchFiltersAndMapsNBA(t *testing.T) {
	spec := ScoreboardSpec()
	v, e := spec.New(json.RawMessage(`{"league":"nba","team":"BOS","api_key":"test-secret"}`))
	if e != nil {
		t.Fatal(e)
	}
	m := v.(*Module)
	m.client = &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "test-secret" {
			t.Error("missing API authorization")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":[{"status_state":"in_progress","period":4,"time":"3:44","home_team":{"abbreviation":"BOS"},"visitor_team":{"abbreviation":"NYK"},"home_q1":24},{"home_team":{"abbreviation":"LAL"}}]}`))}, nil
	})}
	m.fetch(context.Background())
	if len(m.games) != 1 || m.games[0].HQ1 == nil || *m.games[0].HQ1 != 24 || status(m.games[0]) != "Q4 3:44" {
		t.Fatalf("games: %+v", m.games)
	}
	b, _ := json.Marshal(m.Config())
	if strings.Contains(string(b), "test-secret") {
		t.Fatal("API key leaked")
	}
}
