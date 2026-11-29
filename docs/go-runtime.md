# Go runtime: phases 1 and 2

The Go application runs the clock module through the existing Pitwall dashboard
and setup wizard. Templates and CSS are shared with Python and embedded into the
Go executable. Python remains the production application; no service definitions
have been changed.

## Local development

Requires Go 1.22 or newer. From the repository root:

```sh
make run
# Open http://127.0.0.1:7476
```

`make run` uses `build/go-config.json`, falling back to `config.example.json` until
settings are first saved. This keeps development changes separate from the
production configuration. The browser keeps its existing navigation, module
settings, global settings, network page, brightness/power controls, and setup
wizard. Toggle the preview button in the top-right corner to see the display.

The clock renders local 12-hour time, UTC, and optional OpenWeatherMap weather.
Set its API key, location, and units in module settings or setup. An optional IANA
timezone, such as `America/New_York`, overrides the device timezone. Weather is
fetched immediately on activation/configuration changes and every ten minutes,
with a ten-second timeout. Failed requests retain the last successful weather
snapshot; `/api/status` exposes the current fetch error and age.

Only ported modules appear in the Go module list. If an existing config selects
an unported module, Go runs the clock and logs the fallback without overwriting
the saved selection. Other modules' settings and unknown configuration keys are
retained when saving. Activating the clock explicitly saves that selection.

```sh
make test
go vet ./...
# Use a particular config (changes from the UI will be saved to this file):
./build/pitwall-stub -config /path/to/go-config.json -config-fallback config.example.json
# Retain the phase 1 diagnostic and its temporary controls:
make diagnostic
```

Plain `go build ./cmd/pitwall` uses the software backend even with CGo enabled.
The direct binary defaults to `config.json`; only a missing file triggers the
fallback. Invalid configuration fails startup. Power is a temporary control;
brightness, module selection, module settings, and setup completion persist.
GPIO slowdown changes require a restart. Browser-configured display automation
is described in [automations.md](automations.md).

The server binds to localhost by default. Use `-listen :7476` for LAN access.
Like the existing Python admin UI, these controls have no authentication.

## Hardware builds and development deployment

Initialize the existing matrix submodule after cloning:

```sh
git submodule update --init --recursive
make native  # On the Pi: Go, gcc, g++, make, and tar required
```

For a Linux ARM64 cross-build, install the GNU AArch64 C/C++ toolchain, then:

```sh
make arm64
# Output: build/pitwall-arm64
make deploy-go PI=pitwall PI_USER=pitwall PI_DIR=/home/pitwall/pitwall
# Uploads as pitwall-go; does not replace the Python service or restart it.
```

For the complete Go deployment (binary, splash, setup executable, service
units, and preserved existing configuration), run:

```sh
make deploy-arm64 PI=pitwall PI_USER=pitwall
# Or for a first install:
./install/deploy-pitwall.sh pitwall@pitwall --enable
```

Native and ARM64 builds use separate ignored C library build directories to
avoid mixing architectures. Hardware builds require CGo and the `hardware` tag.
The startup splash remains a separate Go module and reuses these library builds.
Templates and static assets are embedded, so a development deployment only needs
the executable and a config file.

For a manual Pi run, stop the existing display service and any splash process
first; only one process can own the matrix GPIO. From the Pi project directory:

```sh
cp config.json go-config.json
sudo systemctl stop pitwall
sudo ./pitwall-go -config go-config.json -config-fallback '' -listen :7476
```

After stopping the Go process with Ctrl-C, switch back with:

```sh
sudo systemctl start pitwall
```

The private `go-config.json` copy keeps test settings separate from Python. It is
ignored by Git. There is no automatic production cutover in this phase.

## Pi acceptance checks (pending)

1. Check local/UTC time, timezone/DST, and optional weather on the physical panels.
2. Use the existing dashboard to activate the clock repeatedly and edit its
   settings. Confirm the UI and display remain responsive during weather failures.
3. Change brightness, set brightness to zero, and toggle power off/on.
4. Open multiple previews while changing controls. Let the app run for an extended
   period and watch memory and completed-frame FPS (normally 1 for the clock).
5. Restart Go and verify configuration survives; send SIGTERM and verify the
   display blanks and the process exits.
6. Run `-diagnostic` for the original orientation, RGB, panel-boundary, and 25 FPS
   moving-bar checks, then restart the Python service.

## Runtime ownership

`Driver.Run` exclusively owns the matrix. Modules render into software RGBA
memory and never perform network I/O in the render path. The clock's weather
worker publishes immutable snapshots under a short lock.

A registry provides module factories and setup fields. Configuration changes
create a validated replacement instance. Application mutations serialize file
updates and lifecycle changes: save first, cancel and join the old worker, then
start and publish the replacement. Rendering and status reads use separate locks
and continue during saves. Shutdown cancels active requests and joins workers.

Configuration uses a private temporary file, file sync, and atomic rename before
publishing the in-memory update. Failed saves leave the previous runtime state
intact. Raw JSON preserves unported modules and extension fields.

The shared MJPEG encoder reads independent frame-buffer snapshots. The preview
uses 5x circular emitters and 30% Gaussian glow, matching the existing visual
style; all viewers reuse the same encoded frame. HTTP encoding does not hold the
render-loop lock. FPS measures completed frames over a rolling two-second window;
control changes can temporarily increase it by forcing an immediate refresh.

## Verification

- User confirmed the phase 1 browser test passed.
- Phase 2 software and host-native CGo builds pass.
- Race-detector tests cover configuration persistence/failures, shared frames,
  repeated module replacement, concurrent updates, weather cancellation,
  timezone/DST, and the existing web API.
- Automated headless Chrome checks passed for navigation, LED preview, clock
  activation/configuration, masked API-key input, global configuration,
  brightness/power, network info, setup completion, and restart persistence.
  No JavaScript exceptions were observed; dashboard and setup screenshots were
  reviewed against the existing design.
- Weather tests use a controlled HTTP transport. Live OpenWeatherMap validation,
  ARM64 cross-compilation, physical Pi checks, and the Pi soak run remain pending.

Home/widgets, F1 modules, standalone weather alerts, notification overlays,
E-ink and production cutover remain future work. The
dedicated Go `pitwall-setup` executable now owns AP provisioning, its Gin
captive portal, LED QR setup state, and BlueZ credential service; see
[`setup-runtime.md`](setup-runtime.md). The existing weather-alert debug
buttons return an error while clock is active, consistent with the Python API.
