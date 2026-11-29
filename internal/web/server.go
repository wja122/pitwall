package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os/exec"
	"time"

	"pitwall/internal/application"
	"pitwall/internal/automation"
	"pitwall/internal/display"
	"pitwall/internal/modules/weather"
	"pitwall/internal/version"
	"pitwall/internal/widgets"
	assets "pitwall/web"
)

func Handler(a *application.App, stub bool) (http.Handler, error) {
	return handler(a, stub, func() error { return exec.Command("systemctl", "--no-block", "restart", "pitwall.service").Run() })
}

func handler(a *application.App, stub bool, restart func() error) (http.Handler, error) {
	instance := time.Now().UnixNano()
	// Bare function names also parse as Jinja variables, keeping the shared
	// template source and Python application's presentation unchanged.
	values := map[string]int{"dw": display.Width, "dh": display.Height, "phys_w": 384, "phys_h": 576, "scale": 5}
	funcs := template.FuncMap{}
	for k, v := range values {
		value := v
		funcs[k] = func() int { return value }
	}
	t, err := template.New("pitwall").Funcs(funcs).ParseFS(assets.Files, "templates/*.html")
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(assets.Files, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	page := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var b bytes.Buffer
			if err := t.ExecuteTemplate(&b, name, nil); err != nil {
				apiError(w, 500, "could not render page")
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(b.Bytes())
		}
	}
	mux.HandleFunc("GET /{$}", page("index.html"))
	mux.HandleFunc("GET /setup", page("setup.html"))
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.Handle("GET /preview/stream", newStream(&a.Driver.Buffer))
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		name, m := a.Active()
		s := a.Driver.State()
		writeJSON(w, 200, map[string]any{"mode": name, "fps": math.Round(a.Driver.Buffer.FPS()*10) / 10, "stub": stub, "preview_available": true, "power": s.Power, "brightness": s.Brightness, "layout": m.Status()["layout"], "module_status": m.Status(), "automation": a.AutomationStatus(), "version": version.Version})
	})
	mux.HandleFunc("GET /api/automations", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"config": a.Store.Snapshot().Config().Automations, "status": a.AutomationStatus(), "preset": automation.Preset()})
	})
	mux.HandleFunc("POST /api/automations", func(w http.ResponseWriter, r *http.Request) {
		var next automation.Config
		if !readJSON(w, r, &next) {
			return
		}
		if err := a.SetAutomations(next); err != nil {
			mutationError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"config": a.Store.Snapshot().Config().Automations, "status": a.AutomationStatus()})
	})
	mux.HandleFunc("POST /api/automations/preview", func(w http.ResponseWriter, r *http.Request) {
		var next automation.Config
		if !readJSON(w, r, &next) {
			return
		}
		decision, loaded, err := a.PreviewAutomations(next)
		if err != nil {
			mutationError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"decision": decision, "calendar_loaded": loaded})
	})
	mux.HandleFunc("GET /api/system", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, systemStats()) })
	mux.HandleFunc("GET /api/modules", func(w http.ResponseWriter, r *http.Request) {
		active, _ := a.Active()
		result := []map[string]any{}
		for _, s := range a.Registry.All() {
			result = append(result, map[string]any{"name": s.Name, "description": s.Description, "default_fps": s.DefaultFPS, "is_active": s.Name == active})
		}
		writeJSON(w, 200, result)
	})
	known := func(w http.ResponseWriter, r *http.Request) bool {
		if _, ok := a.Registry.Get(r.PathValue("name")); !ok {
			apiError(w, 404, "unknown module: "+r.PathValue("name"))
			return false
		}
		return true
	}
	mux.HandleFunc("POST /api/module/{name}/activate", func(w http.ResponseWriter, r *http.Request) {
		if !known(w, r) {
			return
		}
		if err := a.Activate(r.PathValue("name")); err != nil {
			mutationError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"active": r.PathValue("name")})
	})
	mux.HandleFunc("GET /api/module/{name}/config", func(w http.ResponseWriter, r *http.Request) {
		if !known(w, r) {
			return
		}
		cfg, err := a.ModuleConfig(r.PathValue("name"))
		if err != nil {
			apiError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, cfg)
	})
	mux.HandleFunc("POST /api/module/{name}/config", func(w http.ResponseWriter, r *http.Request) {
		if !known(w, r) {
			return
		}
		var patch map[string]json.RawMessage
		if !readJSON(w, r, &patch) {
			return
		}
		if err := a.Configure(r.PathValue("name"), patch); err != nil {
			mutationError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"saved": r.PathValue("name")})
	})
	mux.HandleFunc("POST /api/brightness", func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			Brightness *int `json:"brightness"`
		}
		if !readJSON(w, r, &data) {
			return
		}
		if data.Brightness == nil {
			apiError(w, 400, "brightness is required")
			return
		}
		if err := a.Brightness(*data.Brightness); err != nil {
			mutationError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"brightness": *data.Brightness})
	})
	mux.HandleFunc("POST /api/power", func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			On *bool `json:"on"`
		}
		if !readJSON(w, r, &data) {
			return
		}
		if data.On == nil {
			apiError(w, 400, "on is required")
			return
		}
		a.Driver.SetPower(*data.On)
		writeJSON(w, 200, map[string]any{"power": *data.On})
	})
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		doc := a.Store.Snapshot()
		cfg := doc.Config()
		// Supply defaults for old minimal configs, while retaining extension keys.
		defaults, _ := json.Marshal(cfg)
		var result map[string]json.RawMessage
		_ = json.Unmarshal(defaults, &result)
		for k, v := range doc {
			result[k] = v
		}
		delete(result, "wifi_password")
		delete(result, "balldontlie_api_key")
		result["balldontlie_key_configured"], _ = json.Marshal(cfg.BallDontLieKey != "")
		writeJSON(w, 200, result)
	})
	mux.HandleFunc("POST /api/config", func(w http.ResponseWriter, r *http.Request) {
		var patch map[string]json.RawMessage
		if !readJSON(w, r, &patch) {
			return
		}
		if err := a.Globals(patch); err != nil {
			mutationError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"saved": true})
	})
	mux.HandleFunc("GET /api/restart", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"instance": instance})
	})
	mux.HandleFunc("POST /api/config/restart", func(w http.ResponseWriter, r *http.Request) {
		var patch map[string]json.RawMessage
		if !readJSON(w, r, &patch) {
			return
		}
		if err := a.Globals(patch); err != nil {
			mutationError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"instance": instance})
		// Give the response time to reach the browser before systemd stops us.
		time.AfterFunc(time.Second, func() {
			if err := restart(); err != nil {
				log.Printf("restart failed: %v", err)
			}
		})
	})
	mux.HandleFunc("GET /api/setup/fields", func(w http.ResponseWriter, r *http.Request) {
		name, _ := a.Active()
		result := []map[string]any{}
		for _, s := range a.Registry.All() {
			cfg, err := a.ModuleConfig(s.Name)
			if err != nil {
				apiError(w, 400, err.Error())
				return
			}
			delete(cfg, "__schema__")
			result = append(result, map[string]any{"name": s.Name, "description": s.Description, "fields": s.Fields, "current_config": cfg})
		}
		writeJSON(w, 200, map[string]any{"setup_complete": a.Store.Snapshot().Config().SetupComplete, "active_module": name, "modules": result})
	})
	mux.HandleFunc("POST /api/setup/complete", func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			Active  string                                `json:"active_module"`
			Configs map[string]map[string]json.RawMessage `json:"module_configs"`
		}
		if !readJSON(w, r, &data) {
			return
		}
		if err := a.Setup(data.Active, data.Configs); err != nil {
			mutationError(w, err)
			return
		}
		name, _ := a.Active()
		writeJSON(w, 200, map[string]any{"ok": true, "active_module": name})
	})
	mux.HandleFunc("GET /api/widgets", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, widgets.All()) })
	mux.HandleFunc("POST /api/debug/alert/{kind}", func(w http.ResponseWriter, r *http.Request) {
		_, active := a.Active()
		module, ok := active.(*weather.Weather)
		if !ok {
			apiError(w, 400, "weather module not active")
			return
		}
		if err := module.DebugAlert(r.PathValue("kind")); err != nil {
			apiError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	return mux, nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func apiError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
func mutationError(w http.ResponseWriter, err error) {
	var validation *application.ValidationError
	if errors.As(err, &validation) {
		apiError(w, 400, validation.Error())
	} else if errors.Is(err, application.ErrClosed) {
		apiError(w, 503, err.Error())
	} else {
		apiError(w, 500, "could not save configuration")
	}
}
func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		apiError(w, 400, "request too large or unreadable")
		return false
	}
	if len(bytes.TrimSpace(data)) == 0 || bytes.TrimSpace(data)[0] != '{' {
		apiError(w, 400, "expected a JSON object")
		return false
	}
	if err = json.Unmarshal(data, dst); err != nil {
		apiError(w, 400, "invalid JSON settings")
		return false
	}
	return true
}
