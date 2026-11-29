package web

import (
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"pitwall/internal/application"
	"pitwall/internal/config"
	"pitwall/internal/modules/catalog"
	"testing"
)

func TestSportsKeyPortal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"active_module":"home"}`), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := application.New(context.Background(), &testOutput{image.NewRGBA(image.Rect(0, 0, 128, 192))}, store, catalog.New())
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler, err := Handler(app, true)
	if err != nil {
		t.Fatal(err)
	}
	if r := request(handler, "POST", "/api/config", `{"balldontlie_api_key":"test-secret"}`); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	r := request(handler, "GET", "/api/config", "")
	var cfg map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg["balldontlie_api_key"]; ok {
		t.Fatal("key leaked")
	}
	if cfg["balldontlie_key_configured"] != true {
		t.Fatal("configured flag missing")
	}
	if store.Snapshot().Config().BallDontLieKey != "test-secret" {
		t.Fatal("key not persisted")
	}
}
