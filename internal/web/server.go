// Package web is the Pitwall admin panel: a Gin server exposing the same
// 15 routes as web/app.py's Flask app, serving the same (mostly) unchanged
// templates and static assets.
package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"image"
	"image/jpeg"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"pitwall/internal/config"
	"pitwall/internal/display"
	"pitwall/internal/modules"
	"pitwall/internal/modules/weather"
)

// previewScale and streamFPS mirror web/app.py's _SCALE / _STREAM_FPS. The
// physically-simulated LED glow/bloom (Gaussian blur) is deferred to
// GO_PORT.md Step 13 — this is a plain nearest-neighbour scale-up for now.
const (
	previewScale = 5
	streamFPS    = 15
)

// New builds the Gin engine for the admin panel. drv owns the display
// goroutine and active module; cfg is the shared, persisted config.
// Templates and static assets are embedded (see assets.go) so the deployed
// binary is fully self-contained.
func New(drv *display.Driver, cfg *config.Config) *gin.Engine {
	r := gin.Default()

	tmpl := template.Must(template.ParseFS(templatesFS, "templates/*.html"))
	r.SetHTMLTemplate(tmpl)

	staticSub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // embedded at compile time — can only fail if assets.go itself is wrong
	}
	r.StaticFS("/static", http.FS(staticSub))

	registerPages(r, drv)
	registerSetupRoutes(r, drv, cfg)
	registerStatusRoutes(r, drv)
	registerModuleRoutes(r, drv, cfg)
	registerDisplayRoutes(r, drv, cfg)
	registerConfigRoutes(r, cfg)
	registerNotifyRoutes(r)
	registerDebugRoutes(r, drv)

	return r
}

func registerPages(r *gin.Engine, drv *display.Driver) {
	r.GET("/", func(c *gin.Context) {
		c.HTML(http.StatusOK, "index.html", gin.H{
			"Dw":    display.Width,
			"Dh":    display.Height,
			"Pw":    display.Width * previewScale,
			"Ph":    display.Height * previewScale,
			"PhysW": display.Width * 3,
			"PhysH": display.Height * 3,
			"Scale": previewScale,
		})
	})

	r.GET("/setup", func(c *gin.Context) {
		c.HTML(http.StatusOK, "setup.html", nil)
	})

	// Unlike Flask (which only registered this route in stub mode), this is
	// always available: real hardware just serves blank frames until Step
	// 13 gives FrameBuffer a real software mirror.
	r.GET("/preview/stream", func(c *gin.Context) {
		c.Writer.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		flusher, ok := c.Writer.(http.Flusher)
		if !ok {
			c.Status(http.StatusInternalServerError)
			return
		}

		ticker := time.NewTicker(time.Second / streamFPS)
		defer ticker.Stop()
		for {
			select {
			case <-c.Request.Context().Done():
				return
			case <-ticker.C:
			}
			frame, err := makePreviewFrame(drv.FrameBuffer().Frame(), previewScale)
			if err != nil {
				continue
			}
			fmt.Fprint(c.Writer, "--frame\r\nContent-Type: image/jpeg\r\n\r\n")
			c.Writer.Write(frame)
			fmt.Fprint(c.Writer, "\r\n")
			flusher.Flush()
		}
	})
}

// makePreviewFrame packs raw RGB bytes into a scaled JPEG.
func makePreviewFrame(raw []byte, scale int) ([]byte, error) {
	src := image.NewRGBA(image.Rect(0, 0, display.Width, display.Height))
	for i, j := 0, 0; i+2 < len(raw) && j+3 < len(src.Pix); i, j = i+3, j+4 {
		src.Pix[j] = raw[i]
		src.Pix[j+1] = raw[i+1]
		src.Pix[j+2] = raw[i+2]
		src.Pix[j+3] = 255
	}

	dst := image.NewRGBA(image.Rect(0, 0, display.Width*scale, display.Height*scale))
	for y := 0; y < display.Height; y++ {
		for x := 0; x < display.Width; x++ {
			c := src.RGBAAt(x, y)
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					dst.SetRGBA(x*scale+dx, y*scale+dy, c)
				}
			}
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func registerSetupRoutes(r *gin.Engine, drv *display.Driver, cfg *config.Config) {
	r.GET("/api/setup/fields", func(c *gin.Context) {
		data := cfg.Get()
		infos := modules.All()
		out := make([]gin.H, 0, len(infos))
		for _, info := range infos {
			out = append(out, gin.H{
				"name":           info.Name,
				"description":    info.Description,
				"fields":         info.SetupFields,
				"current_config": rawModuleConfig(data, info.Name),
			})
		}
		c.JSON(http.StatusOK, gin.H{
			"setup_complete": data.SetupComplete,
			"active_module":  data.ActiveModule,
			"modules":        out,
		})
	})

	r.POST("/api/setup/complete", func(c *gin.Context) {
		var body struct {
			ModuleConfigs map[string]map[string]any `json:"module_configs"`
			ActiveModule  string                    `json:"active_module"`
		}
		_ = c.ShouldBindJSON(&body)

		err := cfg.Update(func(d *config.Data) {
			for name, mc := range body.ModuleConfigs {
				if !modules.Exists(name) {
					continue
				}
				filtered := map[string]any{}
				for k, v := range mc {
					if v == nil {
						continue
					}
					if s, ok := v.(string); ok && s == "" {
						continue
					}
					filtered[k] = v
				}
				mergeModuleConfig(d, name, filtered)
			}

			active := body.ActiveModule
			if active == "" {
				active = d.ActiveModule
			}
			if active == "" {
				active = "clock"
			}
			if modules.Exists(active) {
				d.ActiveModule = active
			}
			d.SetupComplete = true
			d.ShowSetupQR = false
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		data := cfg.Get()
		if modules.Exists(data.ActiveModule) {
			if m, ok := modules.New(data.ActiveModule, injectedModuleConfig(data, data.ActiveModule)); ok {
				drv.SetModule(m)
			}
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "active_module": data.ActiveModule})
	})
}

func registerStatusRoutes(r *gin.Engine, drv *display.Driver) {
	r.GET("/api/status", func(c *gin.Context) {
		mod := drv.ActiveModule()
		name := "none"
		var layout any
		if mod != nil {
			name = mod.Name()
			if name == "home" {
				layout = mod.GetStatus()["layout"]
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"mode":       name,
			"fps":        math.Round(drv.FrameBuffer().FPS()*10) / 10,
			"stub":       display.IsStub,
			"power":      drv.Power(),
			"brightness": drv.Brightness(),
			"layout":     layout,
		})
	})

	r.GET("/api/system", func(c *gin.Context) {
		c.JSON(http.StatusOK, getSystemStats())
	})
}

// systemStats mirrors _get_system_stats()'s dict shape — every field is a
// pointer so it serializes as JSON null when unavailable (dev machines,
// missing /proc paths, etc.), same as Python's None.
type systemStats struct {
	CPUTempC   *float64 `json:"cpu_temp_c"`
	MemTotalMB *int     `json:"mem_total_mb"`
	MemUsedMB  *int     `json:"mem_used_mb"`
	MemPct     *int     `json:"mem_pct"`
	Uptime     *string  `json:"uptime"`
	UptimeS    *int     `json:"uptime_s"`
	IP         *string  `json:"ip"`
}

func getSystemStats() systemStats {
	var s systemStats

	if raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
			t := math.Round(float64(v)/1000*10) / 10
			s.CPUTempC = &t
		}
	}

	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		var total, avail int
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			switch fields[0] {
			case "MemTotal:":
				total, _ = strconv.Atoi(fields[1])
			case "MemAvailable:":
				avail, _ = strconv.Atoi(fields[1])
			}
		}
		if total > 0 {
			used := total - avail
			tmb := int(math.Round(float64(total) / 1024))
			umb := int(math.Round(float64(used) / 1024))
			pct := int(math.Round(float64(used) / float64(total) * 100))
			s.MemTotalMB, s.MemUsedMB, s.MemPct = &tmb, &umb, &pct
		}
	}

	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			if uptimeF, err := strconv.ParseFloat(fields[0], 64); err == nil {
				total := int(uptimeF)
				us := fmt.Sprintf("%dh%02dm", total/3600, (total%3600)/60)
				s.Uptime, s.UptimeS = &us, &total
			}
		}
	}

	// UDP "connect" trick: picks the default-route interface's address
	// without sending any traffic.
	if conn, err := net.Dial("udp", "8.8.8.8:80"); err == nil {
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			ip := addr.IP.String()
			s.IP = &ip
		}
		conn.Close()
	}

	return s
}

func registerModuleRoutes(r *gin.Engine, drv *display.Driver, cfg *config.Config) {
	r.GET("/api/widgets", func(c *gin.Context) {
		// Real widget registry lands in GO_PORT.md Step 11; none exist yet.
		c.JSON(http.StatusOK, []any{})
	})

	r.GET("/api/modules", func(c *gin.Context) {
		mod := drv.ActiveModule()
		activeName := ""
		if mod != nil {
			activeName = mod.Name()
		}
		infos := modules.All()
		out := make([]gin.H, 0, len(infos))
		for _, info := range infos {
			out = append(out, gin.H{
				"name":        info.Name,
				"description": info.Description,
				"default_fps": info.DefaultFPS,
				"is_active":   info.Name == activeName,
			})
		}
		c.JSON(http.StatusOK, out)
	})

	r.POST("/api/module/:name/activate", func(c *gin.Context) {
		name := c.Param("name")
		if !modules.Exists(name) {
			c.JSON(http.StatusNotFound, gin.H{"error": "unknown module: " + name})
			return
		}
		m, _ := modules.New(name, injectedModuleConfig(cfg.Get(), name))
		drv.SetModule(m)
		if err := cfg.Update(func(d *config.Data) { d.ActiveModule = name }); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"active": name})
	})

	r.GET("/api/module/:name/config", func(c *gin.Context) {
		name := c.Param("name")
		if mod := drv.ActiveModule(); mod != nil && mod.Name() == name {
			c.JSON(http.StatusOK, mod.GetConfig())
			return
		}
		c.JSON(http.StatusOK, rawModuleConfig(cfg.Get(), name))
	})

	r.POST("/api/module/:name/config", func(c *gin.Context) {
		name := c.Param("name")
		var body map[string]any
		_ = c.ShouldBindJSON(&body)

		if err := cfg.Update(func(d *config.Data) { mergeModuleConfig(d, name, body) }); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if mod := drv.ActiveModule(); mod != nil && mod.Name() == name {
			mod.SetConfig(body)
		}
		c.JSON(http.StatusOK, gin.H{"saved": name})
	})
}

func registerDisplayRoutes(r *gin.Engine, drv *display.Driver, cfg *config.Config) {
	r.POST("/api/brightness", func(c *gin.Context) {
		var body struct {
			Brightness int `json:"brightness"`
		}
		body.Brightness = 75
		_ = c.ShouldBindJSON(&body)

		b := body.Brightness
		if b < 0 {
			b = 0
		} else if b > 100 {
			b = 100
		}
		drv.SetBrightness(b)
		if err := cfg.Update(func(d *config.Data) { d.Brightness = b }); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"brightness": b})
	})

	r.POST("/api/power", func(c *gin.Context) {
		var body struct {
			On *bool `json:"on"`
		}
		_ = c.ShouldBindJSON(&body)
		on := true
		if body.On != nil {
			on = *body.On
		}
		drv.SetPower(on)
		c.JSON(http.StatusOK, gin.H{"power": on})
	})
}

func registerConfigRoutes(r *gin.Engine, cfg *config.Config) {
	r.GET("/api/config", func(c *gin.Context) {
		b, _ := json.Marshal(cfg.Get())
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		delete(m, "wifi_password")
		c.JSON(http.StatusOK, m)
	})

	r.POST("/api/config", func(c *gin.Context) {
		var body map[string]any
		_ = c.ShouldBindJSON(&body)

		err := cfg.Update(func(d *config.Data) {
			if v, ok := body["multiviewer_host"].(string); ok {
				d.MultiviewerHost = v
			}
			if v, ok := body["multiviewer_auto_switch"].(bool); ok {
				d.MultiviewerAutoSwitch = v
			}
			if v, ok := body["multiviewer_hold_seconds"].(float64); ok {
				d.MultiviewerHoldSeconds = int(v)
			}
			if v, ok := body["gpio_slowdown"].(float64); ok {
				d.GpioSlowdown = int(v)
			}
			if v, ok := body["brightness"].(float64); ok {
				d.Brightness = int(v)
			}
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"saved": true})
	})
}

func registerNotifyRoutes(r *gin.Engine) {
	r.POST("/api/notify", func(c *gin.Context) {
		var body struct {
			Style      string   `json:"style"`
			Title      string   `json:"title"`
			Body       string   `json:"body"`
			BGColor    string   `json:"bg_color"`
			FGColor    string   `json:"fg_color"`
			Slot       *int     `json:"slot"`
			TTLSeconds *float64 `json:"ttl_seconds"`
		}
		_ = c.ShouldBindJSON(&body)
		if body.Style == "" {
			body.Style = "full"
		}
		if body.Style != "full" && body.Style != "home_slot" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid style: " + body.Style})
			return
		}

		title := strings.TrimSpace(body.Title)
		bodyText := strings.TrimSpace(body.Body)
		if title == "" && bodyText == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "must provide title or body"})
			return
		}

		var slot *int
		if body.Style == "home_slot" {
			s := 0
			if body.Slot != nil {
				s = *body.Slot
			}
			if s != 0 && s != 1 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "slot must be 0 or 1"})
				return
			}
			slot = &s
		}

		ttl := 0.0
		if body.TTLSeconds != nil {
			ttl = *body.TTLSeconds
		}

		item := display.GetOverlayManager().Add(display.AddOptions{
			Style:      body.Style,
			Title:      title,
			Body:       bodyText,
			BGColor:    body.BGColor,
			FGColor:    body.FGColor,
			TTLSeconds: ttl,
			Slot:       slot,
		})
		c.JSON(http.StatusCreated, item.ToJSON())
	})

	r.GET("/api/notify", func(c *gin.Context) {
		items := display.GetOverlayManager().List()
		out := make([]display.NotificationJSON, 0, len(items))
		for _, n := range items {
			out = append(out, n.ToJSON())
		}
		c.JSON(http.StatusOK, out)
	})

	r.DELETE("/api/notify", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"cleared": display.GetOverlayManager().Clear()})
	})

	r.DELETE("/api/notify/:id", func(c *gin.Context) {
		id := c.Param("id")
		if display.GetOverlayManager().Remove(id) {
			c.JSON(http.StatusOK, gin.H{"deleted": id})
			return
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	})
}

func registerDebugRoutes(r *gin.Engine, drv *display.Driver) {
	r.POST("/api/debug/alert/:kind", func(c *gin.Context) {
		mod, ok := drv.ActiveModule().(*weather.Module)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "weather module not active"})
			return
		}

		kind := c.Param("kind")
		if kind == "clear" {
			mod.SetAlerts(nil)
			c.JSON(http.StatusOK, gin.H{"injected": "clear"})
			return
		}

		alert, ok := weather.DebugAlert(kind)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown kind: " + kind})
			return
		}
		mod.SetAlerts([]weather.WeatherAlert{alert})
		c.JSON(http.StatusOK, gin.H{"injected": kind})
	})
}

// ── module config helpers ───────────────────────────────────────────────────

// rawModuleConfig returns config.modules.<name> as-is, with no runtime
// injections — matches Python's config.get('modules', {}).get(name, {}).
func rawModuleConfig(data config.Data, name string) map[string]any {
	m := moduleConfigMap(moduleConfigField(&data, name))
	if m == nil {
		m = map[string]any{}
	}
	return m
}

// injectedModuleConfig is rawModuleConfig plus the runtime globals certain
// modules expect at activation time — ports _module_cfg().
func injectedModuleConfig(data config.Data, name string) map[string]any {
	m := rawModuleConfig(data, name)

	if name == "f1_timing" {
		if _, ok := m["host"]; !ok {
			host := data.MultiviewerHost
			if host == "" {
				host = "localhost"
			}
			m["host"] = host
		}
	}
	if name == "home" {
		m["weather_cfg"] = rawModuleConfig(data, "weather")
	}
	return m
}

// mergeModuleConfig merges body's keys into config.modules.<name> in place
// (partial update — existing keys not present in body are preserved).
// Unknown module names are silently ignored, same as Python's dict.get
// falling through.
func mergeModuleConfig(d *config.Data, name string, body map[string]any) {
	target := moduleConfigField(d, name)
	if target == nil {
		return
	}
	cur := moduleConfigMap(target)
	if cur == nil {
		cur = map[string]any{}
	}
	for k, v := range body {
		cur[k] = v
	}
	merged, err := json.Marshal(cur)
	if err != nil {
		return
	}
	_ = json.Unmarshal(merged, target)
}

// moduleConfigField returns a pointer to the typed sub-struct for name, or
// nil if name isn't a known module config key.
func moduleConfigField(d *config.Data, name string) any {
	switch name {
	case "home":
		return &d.Modules.Home
	case "f1_timing":
		return &d.Modules.F1Timing
	case "f1_countdown":
		return &d.Modules.F1Countdown
	case "f1_standings":
		return &d.Modules.F1Standings
	case "clock":
		return &d.Modules.Clock
	case "weather":
		return &d.Modules.Weather
	case "nfl":
		return &d.Modules.NFL
	default:
		return nil
	}
}

// moduleConfigMap marshals a typed module-config struct (or its pointer) to
// a generic map — the JSON round-trip a dynamically-typed language gets for
// free, done explicitly since Go's config is statically typed.
func moduleConfigMap(v any) map[string]any {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}
