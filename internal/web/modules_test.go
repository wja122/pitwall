package web

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"pitwall/internal/application"
	"pitwall/internal/config"
	"pitwall/internal/modules/catalog"
	"testing"
	"time"
)

type offlineTransport struct{}

func (offlineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("fixture offline")
}
func TestAllModulesAndDependentSettings(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = offlineTransport{}
	defer func() { http.DefaultTransport = original }()
	path := filepath.Join(t.TempDir(), "config.json")
	_ = os.WriteFile(path, []byte(`{"active_module":"clock","modules":{"weather":{"lat":40,"lon":-80}}}`), 0600)
	store, _ := config.Open(path, "")
	app, err := application.New(context.Background(), &testOutput{image.NewRGBA(image.Rect(0, 0, 128, 192))}, store, catalog.New())
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler, err := Handler(app, true)
	if err != nil {
		t.Fatal(err)
	}
	var listed []map[string]any
	_ = json.Unmarshal(request(handler, "GET", "/api/modules", "").Body.Bytes(), &listed)
	if len(listed) != 6 {
		t.Fatalf("expected six modules, got %d", len(listed))
	}
	for _, name := range []string{"home", "f1_countdown", "f1_timing", "weather", "sports_scoreboard", "sports_slate"} {
		for i := 0; i < 3; i++ {
			r := request(handler, "POST", "/api/module/"+name+"/activate", `{}`)
			if r.Code != 200 {
				t.Fatal(r.Body.String())
			}
			app.Render(image.NewRGBA(image.Rect(0, 0, 128, 192)), time.Now())
			if got, _ := app.Active(); got != name {
				t.Fatal("wrong module active")
			}
			if request(handler, "GET", "/api/module/"+name+"/config", "").Code != 200 {
				t.Fatal("module settings unavailable")
			}
		}
	}
	if request(handler, "POST", "/api/module/home/activate", `{}`).Code != 200 {
		t.Fatal("home activation failed")
	}
	_, before := app.Active()
	if err := app.Configure("weather", map[string]json.RawMessage{"units": json.RawMessage(`"metric"`)}); err != nil {
		t.Fatal(err)
	}
	_, after := app.Active()
	if before == after {
		t.Fatal("weather config did not refresh Home")
	}
	if err := app.Configure("home", map[string]json.RawMessage{"layout": json.RawMessage(`"two_tall"`)}); err != nil {
		t.Fatal(err)
	}
	var status map[string]any
	_ = json.Unmarshal(request(handler, "GET", "/api/status", "").Body.Bytes(), &status)
	if status["layout"] != "two_tall" {
		t.Fatal("Home layout not exposed")
	}
	_ = app.Activate("f1_timing")
	if err := app.Globals(map[string]json.RawMessage{"multiviewer_host": json.RawMessage(`"192.0.2.25"`)}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := app.ModuleConfig("f1_timing")
	if cfg["host"] != "192.0.2.25" {
		t.Fatal("global host not applied")
	}
	_ = app.Activate("weather")
	for _, kind := range []string{"watch", "stsw", "destructive", "tornado", "pds", "flood", "clear"} {
		if r := request(handler, "POST", "/api/debug/alert/"+kind, `{}`); r.Code != 200 {
			t.Fatal(r.Body.String())
		}
		app.Render(image.NewRGBA(image.Rect(0, 0, 128, 192)), time.Now())
	}
	var widgetList []any
	_ = json.Unmarshal(request(handler, "GET", "/api/widgets", "").Body.Bytes(), &widgetList)
	if len(widgetList) != 2 {
		t.Fatal("widgets missing")
	}
	if r := request(handler, "POST", "/api/module/weather/config", `{"lat":200}`); r.Code != 400 {
		t.Fatal("invalid latitude accepted")
	}
}
