# Pitwall: Python → Go Port Plan

## Implementation status — September 26, 2026

Phase 1 has a root Go module, diagnostic executable, corrected CGo wrapper,
isolated native/ARM64 library build targets, typed config loading, a render loop,
thread-safe preview snapshots, brightness/power/FPS controls, and shutdown tests.
The user confirmed the phase 1 browser test passed.

Phase 2 adds the module contract/registry, clock with cancellable weather fetching,
timezone support, atomic configuration persistence, and the existing dashboard
and setup wizard served by Go. Shared templates and CSS retain their design.
The original API routes needed by these pages are implemented. The LED preview
also retains circular emitters and glow. Other application modules, notifications,
E-ink, provisioning, and production cutover remain future work.

Software and host-native hardware builds pass. ARM64 cross-compilation and Pi
acceptance checks are still pending. See [Go runtime instructions](docs/go-runtime.md).

The remainder of this document is the original roadmap, not a completion report.
The default executable now runs the clock; `-diagnostic` retains the phase 1
renderer and controls. Only implemented modules appear in the Go module list.

## Context

Both stated problems share the same root cause: **Python's GIL**.

- The display render thread calls thousands of Python functions per frame at 25 FPS
- Flask's request handler runs on the same interpreter lock
- They contend for the GIL — the render loop misses its timing window (clunky scroll, flag flash), and Flask requests queue behind it (web UI hangs)

Go eliminates this: goroutines run on real OS threads. The render goroutine and HTTP handler goroutines are genuinely parallel, no lock contention between them.

---

## What Already Exists in Go (`startup/`)

`startup/` lives locally (not yet pushed), and contains the following working Go files:

| File | What it provides |
|---|---|
| `matrix.go` | CGo wrapper for `librgbmatrix` — `NewMatrix`, `Render` (vsync swap), `Set(x,y,r,g,b)`, `Fill` |
| `matrix_stub.go` | Software fallback for dev, stub HTTP preview |
| `draw.go` | Draw primitives — ported from `display/renderer.py` |
| `font.go` | Bitmap font renderer + F57/F35 glyph tables — ported from `display/fonts.py` |
| `anim.go` | Splash animation (runs before main pitwall app) |
| `server.go` | HTTP server with startup-specific routes (`/handoff`, `/status`, `/reboot`) |
| `Makefile` | Cross-compile + native + stub targets, CGo vendor setup |
| `go.mod` | Module definition |

**These files will be copied into `pitwall/internal/display/`** (matrix, draw, font, stub) rather than shared via a Go workspace. The startup binary stays as its own self-contained module.

---

## What Exists in Python (Full Scope)

```
display/
  driver.py       — display thread, stub/real matrix, FPS loop
  buffer.py       — FrameBuffer, FPS counter, preview bytes
  renderer.py     — SetPixel-based draw primitives + bitmap font draw
  fonts.py        — F57 (5×7) and F35 (3×5) bitmap glyph tables
  overlay.py      — OverlayManager singleton: full-screen + home-slot notifications
  icons.py        — ALERT_ICON bitmap (used by weather)

modules/
  base.py         — BaseModule ABC
  registry.py     — @register decorator + discover() via pkgutil
  clock/          — time + OWM weather, 1 FPS
  f1_countdown/   — Jolpica API, countdown/hero views, 1 FPS
  f1_timing/
    module.py     — thin wrapper, delegates to client + renderer
    f1mv.py       — GraphQL poll, state normalisation, latch patterns
    renderer.py   — scroll state machine, _ClipCanvas, flag bar, sector bars
  weather/        — NWS 3-step fetch, alert ticker, takeover flash, 10 FPS
  home/           — clock bar + widget slots, layout geometry
  setup/          — AP provisioning screen (renders on matrix during setup)

widgets/
  base.py         — BaseWidget ABC (render into bounding box)
  registry.py     — @register_widget + discover()
  weather/        — compact weather widget for HomeModule slots
  f1_countdown/   — compact countdown widget for HomeModule slots

eink/
  serial_push.py  — serial pusher, mode/IP change detection, 60s heartbeat

provisioning/
  ap_mode.py      — hostapd/dnsmasq control via subprocess
  wifi_setup.py   — nmcli scan/connect
  captive_portal.py — Flask app on :80 for first-boot WiFi setup

web/
  app.py          — Flask: 15 routes, MJPEG preview, LED sim (numpy/PIL)
  templates/      — index.html, setup.html
  static/         — app.js, style.css
```

### Known Bug in Python (fix during port)

`modules/weather/module.py:_fetch_nws_alerts()` constructs `WeatherAlert` without the required `damage_threat` and `pds` fields. The dataclass requires them positionally; this throws `TypeError` at runtime whenever NWS returns active alerts. The debug endpoint works only because it hardcodes those fields. **Fix in Go by populating them from the NWS properties dict (they may be absent/null — default to `""` / `false`).**

---

## Proposed Repo Structure

```
pitwall/
├── go.mod                       # module pitwall
├── go.sum
├── Makefile                     # cross/native/stub/deploy targets
├── vendor/
│   └── rpi-rgb-led-matrix/      # git submodule
├── cmd/pitwall/main.go          # entry point
├── internal/
│   ├── display/                 # copied from startup/ + additions
│   │   ├── matrix.go            # CGo wrapper for librgbmatrix
│   │   ├── matrix_stub.go       # software fallback (build tag: stub)
│   │   ├── draw.go              # fill_rect, draw_hline, draw_text, draw_icon, etc.
│   │   ├── font.go              # F57 + F35 glyph tables
│   │   ├── driver.go            # render goroutine, FPS ticker, module swap
│   │   ├── buffer.go            # FrameBuffer with rolling FPS counter
│   │   └── overlay.go           # OverlayManager singleton
│   ├── config/
│   │   └── config.go            # typed config, sync.RWMutex, JSON load/save
│   ├── modules/
│   │   ├── module.go            # Module interface
│   │   ├── registry.go          # init() registration
│   │   ├── clock/
│   │   ├── f1countdown/
│   │   ├── f1timing/
│   │   │   ├── client.go        # GraphQL poll, state, latches (f1mv.py)
│   │   │   └── renderer.go      # scroll machine, flag bar, sector bars
│   │   ├── weather/
│   │   ├── home/
│   │   └── setup/               # AP provisioning screen
│   ├── widgets/
│   │   ├── widget.go            # Widget interface (render into bounds)
│   │   ├── registry.go
│   │   ├── weather/
│   │   └── f1countdown/
│   ├── web/
│   │   └── server.go            # net/http, all 15 routes, MJPEG, LED sim
│   ├── eink/
│   │   └── pusher.go            # serial push, reconnect, heartbeat
│   └── provisioning/
│       └── provisioning.go      # AP mode, captive portal, WiFi connect
├── web/                         # UNCHANGED — served as static files
│   ├── templates/
│   └── static/
├── main.py                      # removed after cutover
└── (Python source)              # removed after cutover
```

---

## Module Interface

```go
// internal/modules/module.go
type Module interface {
    Name()        string
    Description() string
    DefaultFPS()  int
    Start()
    Stop()
    Render(img draw.Image)          // called from display goroutine
    GetConfig() map[string]any      // called from HTTP goroutines
    SetConfig(map[string]any)       // called from HTTP goroutines
    GetStatus() map[string]any      // called from HTTP goroutines
    SetupFields() []FieldDescriptor // for setup wizard
}
```

Registration via `init()` in each module package; main imports each with `_ "pitwall/internal/modules/clock"` etc.

```go
// internal/widgets/widget.go
type Widget interface {
    Name()             string
    Description()      string
    SupportedHeights() []int
    Start()
    Stop()
    Render(img draw.Image, x, y, w, h int)
}
```

---

## Port Sequence

Each step is independently testable. Run `make stub` after each to validate in browser without Pi hardware.

```
Step 1 ─── Scaffolding + copy display package ─────────── ~3 hrs  (startup/ already working)
Step 2 ─── (merged into Step 1 — draw/font already exist)
Step 3 ─── Config + display driver + frame buffer ──── ~4 hrs
Step 4 ─── Overlay manager ────────────────────────────── ~3 hrs
Step 5 ─── Module interface + registry + web skeleton ── ~6 hrs
Step 6 ─── E-ink pusher ────────────────────────────────── ~3 hrs
Step 7 ─── Clock module ─────────────────────────────────── ~5 hrs
Step 8 ─── F1 Countdown module ──────────────────────── ~5 hrs
Step 9 ─── F1 Timing module (most complex) ─────────── ~12 hrs
Step 10 ── Weather module (fix alert bug) ───────────── ~10 hrs
Step 11 ── Widgets (weather + f1_countdown) ──────────── ~5 hrs
Step 12 ── Home module ──────────────────────────────────── ~4 hrs
Step 13 ── LED preview simulation ──────────────────────── ~4 hrs
Step 14 ── Provisioning (AP mode, captive portal) ───── ~8 hrs
Step 15 ── Cutover ──────────────────────────────────────── ~2 hrs
```

### Step 1 — Scaffolding + copy display package from startup/ (~3 hrs)

`startup/` has working CGo code — this step is copy-and-adapt, not write-from-scratch.

- `go.mod` (`module pitwall`, same Go version as startup/)
- `Makefile` — mirror startup/Makefile; add `deploy` target (see Build Process below)
- `vendor/rpi-rgb-led-matrix` — same git submodule (or symlink to startup/vendor if monorepo)
- Copy and adjust imports:
  - `startup/matrix.go` + `matrix_stub.go` → `internal/display/matrix.go` + `matrix_stub.go`
  - `startup/draw.go` → `internal/display/draw.go`
  - `startup/font.go` → `internal/display/font.go`
- Add to `internal/display/draw.go`: `draw_icon` from Python `display/icons.py` and the ALERT_ICON bitmap (not in startup/)

**Test:** `make deploy` — binary starts on Pi, matrix initialises without crash, "PITWALL" renders centred.

### Step 3 — Config + display driver + frame buffer (~4 hrs)

- `internal/config/config.go` — typed struct mirroring `config.example.json`, `sync.RWMutex`, JSON load from `config.json` → `config.example.json` fallback
- `internal/display/buffer.go` — `FrameBuffer` with `Update([]byte)`, `Frame() []byte`, rolling FPS via `sync.Mutex`; mirrors `display/buffer.py`
- `internal/display/driver.go` — port `display/driver.py`:
  - `SetModule(m Module)` — calls old `Stop()`, new `Start()` under lock
  - `SetBrightness`, `SetPower`, `SetFPS`
  - Render goroutine: `time.NewTicker` at module's `DefaultFPS()`, call `Render`, `SwapOnVSync`, `FrameBuffer.Update`

**Test:** `make deploy` — binary starts, display is blank at 1 FPS.

### Step 4 — Overlay manager (~3 hrs)

Port `display/overlay.py` → `internal/display/overlay.go`:
- `Notification` struct with `ID`, `Style`, `Title`, `Body`, `BG`, `FG`, `CreatedAt`, `ExpiresAt`, `Slot`
- `OverlayManager` with `Add`, `Remove`, `Clear`, `List`, `ActiveFull`, `ActiveHomeSlot`, `RenderFull`, `RenderHomeSlot`
- Module-level singleton `var manager = &OverlayManager{}`; expose `GetOverlayManager()`
- The `_wrap` text-wrapping helper also lives here

### Step 5 — Module interface + registry + web skeleton (~6 hrs)

- `internal/modules/module.go` + `internal/modules/registry.go` — `init()` registration pattern
- Stub clock module that renders "PITWALL OK" in white — enough to exercise the full path
- `internal/web/server.go` — port all 15 routes from `web/app.py` using **Gin**:
  - `GET /` → render `index.html` via `gin.Context.HTML` with dw/dh/pw/ph/scale
  - `GET /setup` → `setup.html`
  - `GET /api/setup/fields` and `POST /api/setup/complete`
  - `GET /api/status`, `GET /api/system`
  - `GET /api/modules`, `POST /api/module/:name/activate`
  - `GET /api/module/:name/config`, `POST /api/module/:name/config`
  - `POST /api/brightness`, `POST /api/power`
  - `GET /api/config`, `POST /api/config`
  - `POST /api/notify`, `GET /api/notify`, `DELETE /api/notify`, `DELETE /api/notify/:id`
  - `GET /api/widgets`
  - `POST /api/debug/alert/:kind` (weather debug, conditional on weather module active)
  - `GET /preview/stream` (MJPEG — always available, not conditional on stub mode since we're on real hardware)
  - `r.Static("/static", "./web/static")` and `r.LoadHTMLGlob("web/templates/*")`

**Test:** `make deploy` — web UI loads on `:5000`, module list shows "clock", stub clock module renders on matrix.

### Step 6 — E-ink pusher (~3 hrs)

Port `eink/serial_push.py` → `internal/eink/pusher.go`:
- External dependency: `go.bug.st/serial` (only non-stdlib dep)
- `EinkPusher` struct: serial port, reconnect loop (10s backoff), push on mode/IP change, 60s heartbeat
- `PushSetupOnce` static method for provisioning
- `_build_detail` per-mode logic for detail string

**Test:** `make deploy` — JSON payloads appear on the E-ink display when mode changes.

### Step 7 — Clock module (~5 hrs)

Port `modules/clock/module.py`:
- `time.Format` for 12hr time: `"3:04"` (no leading zero), timezone from `time.LoadLocation`
- OWM weather poll goroutine via `net/http`, every 10 min
- All layout constants from `_Y_*` in the Python file; port each draw call

**Test:** Clock renders correctly at 1 FPS; weather appears after API call with a valid OWM key.

### Step 8 — F1 Countdown module (~5 hrs)

Port `modules/f1_countdown/module.py`:
- Jolpica API fetch via `net/http`
- `time.Parse(time.RFC3339, ...)` for schedule datetimes
- Three render modes (days/hours/minutes hero), progress bar
- SESSION LIVE detection

**Test:** Countdown updates correctly; SESSION LIVE triggers at the right threshold.

### Step 9 — F1 Timing module (~12 hrs)

Port `modules/f1_timing/f1mv.py` → `internal/modules/f1timing/client.go`:
- GraphQL poll goroutine via `net/http`, 500ms interval
- `sync.Mutex`-protected `TimingState`
- Incremental RCM processing, latch patterns for fastest lap / investigating / penalty
- `investigating` / `penalty` sets → `map[string]struct{}`
- `timer_display()` with live extrapolation: `time.Until(endAt)`, `_format_hms`

Port `modules/f1_timing/renderer.py` → `internal/modules/f1timing/renderer.go`:
- `_ClipCanvas` → Go struct wrapping `draw.Image` with y-clamp
- Scroll state machine (`_Scroll` struct with `phase`, `offset`, `since`)
  - `HOLD_S = 5.0`, `SCROLL_S = 0.5` — use `time.Since()` for phase transitions
- Flag bar with flash timing: `int(time.Now().Unix()*2) % 2` for 2Hz flash
- Per-row: accent rectangle, TLA, gap/time right-aligned, sector bars at bottom of row
- Dotted separator between static (7) and cycling (3) rows

**Test:** Full timing tower renders at 25 FPS; scroll is smooth; flag bar correct under SC/VSC/RED.

### Step 10 — Weather module (~10 hrs)

Port `modules/weather/module.py` → `internal/modules/weather/`:
- Two goroutines: weather (10 min), alerts (2 min)
- Three-step NWS fetch chain: `points → stations → observation + forecast`
- Ticker scroll: `tickerX` float, decrement by 1 per frame, wrap on `< -textWidth`
- Takeover flash: `time.Since(takeoverSince)` for 60s window, 0.6s intro flash at 10Hz
- **Fix alert bug**: populate `DamageThreat` and `PDS` from NWS alert properties dict (keys: `parameters.damageThreat`, `parameters.tornadoDetection`; default to `""` / `false` if absent — these fields exist in NWS extended properties, not the top-level properties)

**Test:** Weather renders; alerts ticker scrolls; WARNING triggers full-screen takeover; debug endpoint works.

### Step 11 — Widgets (~5 hrs)

- `internal/widgets/widget.go` — `Widget` interface + `BaseWidget`
- `internal/widgets/registry.go` — `init()` registration
- Port `widgets/weather/widget.py` — compact conditions + high/low for 55px or 111px slot
- Port `widgets/f1_countdown/widget.py` — compact countdown for 55px or 111px slot

**Test:** In home module (Step 12), widget slots render correctly.

### Step 12 — Home module (~4 hrs)

Port `modules/home/module.py`:
- Layout geometry constants (`_WIDGET_Y = 81`, `three_tall`, `two_tall` slot rects)
- `render_clock` from `modules/home/clock.py` (TZ+UTC mode and TZ-only mode)
- Widget slot rendering: `overlay.RenderHomeSlot()` takes priority over widget
- Widget restart on `SetConfig` when layout/slot changes

**Test:** Home module renders clock + two widget slots; overlay notification replaces a slot correctly.

### Step 13 — LED preview simulation (~4 hrs)

Port the numpy/PIL Gaussian blur LED simulation from `web/app.py → _make_led_frame`:
- Constants: `_SCALE=5`, `_LED_FILL=0.63`, `_GLOW=0.30`, `_STREAM_FPS=15`
- Precompute boolean mask at startup (circular LED emitter, radius = `scale*fill/2`)
- Per-frame: scale up → zero out gaps → Gaussian blur with `github.com/disintegration/imaging` → composite at `_GLOW` weight → JPEG
- Serve as MJPEG with `multipart/x-mixed-replace; boundary=frame`

**Test:** Preview stream in stub mode looks visually correct (circular LED emitters with glow).

### Step 14 — Provisioning subsystem (~8 hrs)

Port `provisioning/` → `internal/provisioning/provisioning.go`:
- `APMode.Start()` / `Stop()` — `exec.Command` calls for hostapd/dnsmasq control (mirrors the Python subprocess calls)
- `ScanWifiNetworks()` — `exec.Command("nmcli", ...)` parse output
- `ConnectAndReboot()` — nmcli connect + `systemctl reboot`
- Captive portal HTTP server on `:80` (net/http, same routes as `captive_portal.py`)
- Setup display via `SetupModule` (port `modules/setup/module.py` — draws PITWALL SETUP MODE screen)
- `main.go` checks `config.provisioning_complete` and branches to provisioning vs normal startup

**Test:** First-boot path runs, AP comes up, captive portal is reachable.

### Step 15 — Cutover (~2 hrs)

- Update systemd service `ExecStart` to point to the Go binary
- Remove `main.py`, `display/`, `modules/`, `widgets/`, `eink/`, `provisioning/`, `web/app.py`, `pyproject.toml`, `.venv/`, `uv.lock`, `.python-version`
- Keep `config.json` — identical schema, no migration needed
- Keep `web/templates/`, `web/static/` — served unchanged by the Go server

---

## Dependency Diagram

```
Step 1: matrix (CGo)
Step 2: draw primitives + fonts
Step 3: config + driver + buffer      ← depends on 1, 2
Step 4: overlay manager               ← depends on 2
Step 5: module interface + web shell  ← depends on 3, 4
Step 6: eink pusher                   ← depends on 3 (driver state)
         │
Step 7:  clock          ─┐
Step 8:  f1_countdown   ─┤  ← all depend on 2, 3, 5
Step 9:  f1_timing      ─┤
Step 10: weather        ─┤
Step 12: home           ─┘  ← also depends on 11 (widgets)
Step 11: widgets            ← depends on 2, 3
Step 13: LED preview sim    ← depends on 5 (web server)
Step 14: provisioning       ← depends on 3, 5, display
Step 15: cutover            ← all done
```

---

## Build Process

Primary dev loop is **cross-compile → SCP → run on Pi**. The stub mode exists but is not the gating test path.

```makefile
PI ?= pitwall.local          # override with PI=192.168.x.x
PI_USER ?= pi
PI_DIR  ?= /home/pi

# Primary: cross-compile and push to Pi
deploy:
	CGO_ENABLED=1 GOARCH=arm64 GOOS=linux CC=aarch64-linux-gnu-gcc \
	    go build -o pitwall-arm64 ./cmd/pitwall
	scp pitwall-arm64 $(PI_USER)@$(PI):$(PI_DIR)/pitwall
	ssh $(PI_USER)@$(PI) "sudo systemctl restart pitwall || sudo $(PI_DIR)/pitwall"

# Native build directly on Pi:
native:
	CGO_ENABLED=1 go build -o pitwall ./cmd/pitwall

# Stub mode (optional, no hardware needed):
stub:
	go build -tags stub -o pitwall-stub ./cmd/pitwall
	./pitwall-stub
```

External Go dependencies:
- `github.com/gin-gonic/gin` — HTTP router and JSON API framework
- `go.bug.st/serial` — serial port for E-ink
- `github.com/disintegration/imaging` — Gaussian blur for LED sim preview (optional; can defer)
- Everything else is stdlib or `golang.org/x/image`

---

## What Stays the Same

| Item | Reason |
|---|---|
| `web/templates/index.html`, `setup.html` | Served unchanged by Go's `html/template` |
| `web/static/style.css`, `app.js` | Served as static files |
| `config.json` schema | Identical, no migration needed |
| `eink/firmware/` (PlatformIO) | Separate MCU project, unaffected |

---

## Risks

| Risk | Severity | Mitigation |
|---|---|---|
| CGo build from scratch (no startup/ baseline) | Medium | rpi-rgb-led-matrix has a well-documented C API; the CGo layer is thin |
| `go.bug.st/serial` maturity | Low | Most-used Go serial library, 5+ years old |
| Weather NWS multi-step fetch chain | Medium | Port last; NWS API is stable; fix the Python bug during port |
| Alert `damage_threat`/`pds` bug | Low | Fix is clear: populate from NWS `parameters` dict |
| LED simulation (Gaussian blur) | Low | `imaging` library well-established; optional feature |
| Scroll animation timing | Low | `time.Since()` is more precise than Python `time.time()` |
| Provisioning subprocess calls | Medium | Linux commands (nmcli, hostapd) same on Pi; test with integration test |

---

## Verification

At each step: `make deploy` → test on actual hardware. The Python app can stay running until Step 15 gives you something solid to replace it; each Go module step is additive and doesn't require the Python app to be down.

Full system verification on Pi (after cutover):
1. `make native` on Pi
2. `sudo ./pitwall` — normal startup (provisioning_complete=true)
3. Open web UI on `:5000` — no hangs under rapid clicking
4. Activate F1 timing, verify 25 FPS sustained in `/api/status`
5. Activate weather, trigger simulated alert via `POST /api/debug/alert/tornado`
6. Verify scroll animation is smooth at 25 FPS (no judder from 2m distance)
7. Test first-boot: set `provisioning_complete=false`, restart, verify AP and captive portal
8. Reboot — systemd restarts cleanly

**Rough total estimate: 65–80 hours.** The CGo matrix, draw primitives, and bitmap fonts already work in `startup/` — Steps 1+2 collapse from ~12 hrs to ~3. The remaining difference from the original draft is the overlay manager, provisioning subsystem, and widgets layer that the draft missed.
