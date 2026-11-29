package web

import (
	"context"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pitwall/internal/application"
	"pitwall/internal/config"
	"pitwall/internal/modules"
	"pitwall/internal/modules/clock"
	"pitwall/internal/version"
	assets "pitwall/web"
)

type testOutput struct{ *image.RGBA }

func (*testOutput) Render() error     { return nil }
func (*testOutput) Close()            {}
func (*testOutput) SetBrightness(int) {}

func testApp(t *testing.T) (*application.App, http.Handler, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"brightness":75,"wifi_password":"preserve-secret","active_module":"home","extension":{"value":42},"modules":{"clock":{"fps":1},"home":{"layout":"three_tall"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	a, err := application.New(context.Background(), &testOutput{image.NewRGBA(image.Rect(0, 0, 128, 192))}, store, modules.NewRegistry(clock.Spec()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	h, err := Handler(a, true)
	if err != nil {
		t.Fatal(err)
	}
	return a, h, path
}
func request(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestExistingUIAndAPI(t *testing.T) {
	a, h, path := testApp(t)
	for _, url := range []string{"/", "/setup", "/static/style.css", "/static/app.js", "/api/status", "/api/system", "/api/modules", "/api/config", "/api/setup/fields", "/api/widgets", "/api/module/clock/config"} {
		w := request(h, "GET", url, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		if url == "/" && (!strings.Contains(w.Body.String(), `class="topbar"`) || !strings.Contains(w.Body.String(), "128×192px") || strings.Contains(w.Body.String(), "{{")) {
			t.Fatal("original template did not render")
		}
		if url == "/api/config" && strings.Contains(w.Body.String(), "preserve-secret") {
			t.Fatal("wifi password exposed")
		}
	}
	var status map[string]any
	_ = json.Unmarshal(request(h, "GET", "/api/status", "").Body.Bytes(), &status)
	if status["version"] != version.Version {
		t.Fatalf("status version = %v, want %s", status["version"], version.Version)
	}
	css, _ := assets.Files.ReadFile("static/style.css")
	if request(h, "GET", "/static/style.css", "").Body.String() != string(css) {
		t.Fatal("stylesheet changed while serving")
	}
	if a.Store.Snapshot().Config().ActiveModule != "home" {
		t.Fatal("startup fallback overwrote saved module")
	}
	for _, tt := range []struct {
		path, body string
		status     int
	}{
		{"/api/module/clock/config", `{"location":"London","units":"metric","timezone":"Europe/London","fps":2}`, 200},
		{"/api/module/clock/activate", `{}`, 200},
		{"/api/brightness", `{"brightness":0}`, 200},
		{"/api/power", `{"on":false}`, 200},
		{"/api/config", `{"brightness":42,"multiviewer_host":"localhost"}`, 200},
		{"/api/module/clock/config", `{"fps":0}`, 400},
		{"/api/module/clock/config", `{"units":"bad"}`, 400},
		{"/api/module/missing/activate", `{}`, 404},
		{"/api/brightness", `{"brightness":200}`, 400},
		{"/api/power", `{"on":"false"}`, 400},
		{"/api/config", `{"brightness":null}`, 400},
		{"/api/config", `null`, 400},
		{"/api/config", `{} {}`, 400},
		{"/api/setup/complete", `{"active_module":"clock","module_configs":{"clock":{"location":"Paris"}}}`, 200},
	} {
		w := request(h, "POST", tt.path, tt.body)
		if w.Code != tt.status {
			t.Fatalf("%s %s: %d %s", tt.path, tt.body, w.Code, w.Body.String())
		}
	}
	if state := a.Driver.State(); state.Brightness != 42 || state.Power || state.TargetFPS != 2 {
		t.Fatalf("runtime did not apply settings: %+v", state)
	}
	reopened, err := config.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := reopened.Snapshot().Config()
	if cfg.ActiveModule != "clock" || !cfg.SetupComplete || cfg.Brightness != 42 || cfg.WifiPassword != "preserve-secret" || len(cfg.Modules["home"]) == 0 {
		t.Fatal("persisted settings lost")
	}
	var clockCfg map[string]any
	_ = json.Unmarshal(cfg.Modules["clock"], &clockCfg)
	if clockCfg["location"] != "Paris" || clockCfg["units"] != "metric" {
		t.Fatal("module update replaced unrelated keys")
	}
}

func TestAutomationAPIValidatesAndPersists(t *testing.T) {
	_, h, path := testApp(t)
	if r := request(h, "GET", "/api/automations", ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"preset"`) {
		t.Fatalf("automation catalog: %d %s", r.Code, r.Body.String())
	}
	valid := `{"enabled":false,"rules":[{"id":"evening","name":"Evening clock","enabled":true,"trigger":"daily","start_time":"18:00","end_time":"23:00","mode":"clock","priority":10}]}`
	if r := request(h, "POST", "/api/automations", valid); r.Code != 200 {
		t.Fatalf("save automations: %d %s", r.Code, r.Body.String())
	}
	if r := request(h, "POST", "/api/automations/preview", valid); r.Code != 200 || !strings.Contains(r.Body.String(), `"decision"`) {
		t.Fatalf("preview automations: %d %s", r.Code, r.Body.String())
	}
	if r := request(h, "POST", "/api/automations", strings.Replace(valid, `"mode":"clock"`, `"mode":"unknown"`, 1)); r.Code != 400 {
		t.Fatalf("accepted unknown mode: %d %s", r.Code, r.Body.String())
	}
	store, err := config.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Snapshot().Config().Automations.Rules; len(got) != 1 || got[0].ID != "evening" {
		t.Fatalf("rules not persisted: %+v", got)
	}
}

func TestSaveFailureDoesNotChangeRuntime(t *testing.T) {
	a, h, path := testApp(t)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ path, body string }{{"/api/brightness", `{"brightness":25}`}, {"/api/module/clock/config", `{"location":"Elsewhere"}`}, {"/api/setup/complete", `{"active_module":"clock"}`}} {
		w := request(h, "POST", tt.path, tt.body)
		if w.Code != 500 {
			t.Fatalf("save failure returned %d", w.Code)
		}
	}
	if a.Driver.State().Brightness != 75 {
		t.Fatal("failed save changed brightness")
	}
	cfg, _ := a.ModuleConfig("clock")
	if cfg["location"] != "Pittsburgh, PA" {
		t.Fatal("failed save changed clock")
	}
}

func TestSaveAndRestart(t *testing.T) {
	a, _, path := testApp(t)
	restarted := make(chan struct{}, 1)
	h, err := handler(a, true, func() error { restarted <- struct{}{}; return nil })
	if err != nil {
		t.Fatal(err)
	}
	invalid := request(h, "POST", "/api/config/restart", `{"gpio_slowdown":-1}`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid: %d %s", invalid.Code, invalid.Body.String())
	}
	select {
	case <-restarted:
		t.Fatal("restarted after invalid settings")
	default:
	}
	saved := request(h, "POST", "/api/config/restart", `{"gpio_slowdown":7}`)
	if saved.Code != http.StatusAccepted {
		t.Fatalf("save: %d %s", saved.Code, saved.Body.String())
	}
	reopened, err := config.Open(path, "")
	if err != nil || reopened.Snapshot().Config().GPIOSlowdown != 7 {
		t.Fatalf("saved config: %v", err)
	}
	select {
	case <-restarted:
	case <-time.After(3 * time.Second):
		t.Fatal("restart was not requested")
	}
}
