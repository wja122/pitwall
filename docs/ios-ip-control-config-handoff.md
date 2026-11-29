# Pitwall IP control and configuration handoff for iOS

This is the normal-runtime HTTP API for an iOS app on the same local network. It is the preferred surface for module discovery and configuration. BLE is for nearby paired control and is covered in [ios-ble-handoff.md](ios-ble-handoff.md).

## Connection and security contract

- **Base URL:** `http://<pitwall-ip>:7476`
- **Discovery:** the current IP is available in BLE system status (`…a104`) and `GET /api/system`. There is no mDNS or HTTPS contract today.
- **Authentication:** none. The service is plain HTTP; do not expose port 7476 outside a trusted LAN.
- **JSON:** send `Content-Type: application/json` for a request body. Every response, including errors, is JSON. An error has the form `{"error":"…"}`.
- **Shared state:** Pitwall has one display, not per-user sessions. iOS changes affect every viewer.

Mutation bodies must be JSON objects no larger than 64 KiB. Validation failures are `400`; an unknown module is `404`; a shutdown in progress is `503`; an unexpected persistence problem is `500`. On failure, refresh the relevant GET endpoint instead of assuming device state changed.

## Recommended app flow

1. Get the base URL, normally from paired BLE system status.
2. Read `GET /api/status` and `GET /api/modules` before rendering controls.
3. Build setup/configuration UI from `GET /api/setup/fields` or a per-module config response; the server is the source of truth for fields and validation.
4. Send sparse module patches (only changed keys), then refresh the config/status.
5. Use `GET /api/config` for global settings or a persisted snapshot. It intentionally omits `wifi_password`.

## Read endpoints

### `GET /api/status`

```json
{"mode":"home","fps":1,"stub":false,"preview_available":true,"power":true,"brightness":75,"layout":"three_tall","module_status":{"clock_mode":"tz_utc","layout":"three_tall","widgets":{}}}
```

`layout` is meaningful for `home` and can be `null` elsewhere. `module_status` is module-specific; decode it as a flexible object. `stub` means a development/no-hardware display.

### `GET /api/modules`

Lists the compiled module catalog, sorted by name:

```json
[{"name":"clock","description":"Local + UTC time with current weather","default_fps":1,"is_active":false},{"name":"home","description":"Clock with configurable info widgets","default_fps":1,"is_active":true}]
```

Do not hard-code module names. The current catalog is `clock`, `home`, `weather`, `f1_countdown`, and `f1_timing`, but the endpoint is authoritative.

### `GET /api/module/{name}/config`

Returns one known module’s effective configuration. Active modules return live config; inactive ones return saved config with defaults applied. It may include `__schema__` to help a generic UI render fields. Do not include `__schema__` in a save patch.

### `GET /api/setup/fields`

The best endpoint for a configuration/setup form:

```json
{"setup_complete":true,"active_module":"home","modules":[{"name":"home","description":"Clock with configurable info widgets","fields":[{"key":"clock_mode","type":"select","options":[...]}],"current_config":{"clock_mode":"tz_utc","layout":"three_tall","fps":1}}]}
```

Each module has metadata plus current configuration. Field metadata currently includes `key`, `label`, `type`, `required`, `placeholder`, `hint`, `default`, `step`, and/or `options`. Decode flexibly so future metadata does not break the app. A required field may be null in a fresh configuration; collect it before activation when the module needs it.

### `GET /api/config`

Returns the persisted configuration with `wifi_password` removed. It can contain extension keys and modules not compiled into this runtime. Read it as a snapshot, not as a document to blindly write back.

### `GET /api/system`

```json
{"cpu_temp_c":48.2,"mem_total_mb":4096,"mem_used_mb":1234,"mem_pct":30,"uptime":"6h42m","uptime_s":24120,"ip":"192.168.1.42"}
```

All values may be `null`. This endpoint is informational, not a health guarantee.

### `GET /api/widgets`

Lists widgets available to the home screen. It is only needed for an advanced home-layout UI; module configuration covers ordinary setup.

## Control endpoints

### Activate a module

`POST /api/module/{name}/activate` has no required body.

```http
POST /api/module/home/activate
Content-Type: application/json

{}
```

Response: `{"active":"home"}`. It persists `active_module`. Use a name from `/api/modules`.

### Patch module config

`POST /api/module/{name}/config` merge-updates only the supplied fields, persists atomically, and refreshes the active module when necessary.

```http
POST /api/module/home/config
Content-Type: application/json

{"clock_mode":"tz_only","layout":"two_tall"}
```

Response: `{"saved":"home"}`. Never send `__schema__`. The merged complete config is validated before any write, so an invalid patch makes no partial change.

### Brightness and power

```http
POST /api/brightness
Content-Type: application/json

{"brightness":40}
```

Brightness is an integer from `0` through `100`, persists across restarts, and returns `{"brightness":40}`. Send a final slider value rather than every drag event to avoid repeated config writes.

```http
POST /api/power
Content-Type: application/json

{"on":false}
```

Power blanks/unblanks the panel and returns `{"power":false}`. It is runtime-only and resets to `true` on restart.

### Global config

`POST /api/config` merge-updates only the following allowlist:

| Key | Valid value | Meaning |
| --- | --- | --- |
| `brightness` | integer `0...100` | Persisted display brightness. |
| `gpio_slowdown` | integer `0...10` | Hardware timing; normally leave it alone in iOS. |
| `multiviewer_host` | non-null string | Default F1 timing host. |
| `multiviewer_auto_switch` | Boolean | Saved F1 timing behavior setting. |
| `multiviewer_hold_seconds` | number `>= 0` | Saved F1 timing hold period. |

Example: `{"multiviewer_host":"192.168.1.20","multiviewer_hold_seconds":30}`. Response: `{"saved":true}`. Unlisted keys and `null` values return `400`. Prefer `/api/brightness` for a dedicated brightness control.

### Complete a module-setup wizard

`POST /api/setup/complete` saves several module patches, selects the active module, and marks module setup complete:

```json
{"active_module":"home","module_configs":{"home":{"clock_mode":"tz_only"},"weather":{"lat":40.4406,"lon":-79.9959,"units":"imperial"}}}
```

Response: `{"ok":true,"active_module":"home"}`. This endpoint does not set up Wi-Fi; Wi-Fi provisioning belongs to the first-boot BLE service or captive portal.

## Current module configuration reference

Use the discovery/config endpoints as authoritative. These constraints are useful for typed Swift models:

| Module | Main configuration keys |
| --- | --- |
| `home` | `clock_mode`: `tz_utc` or `tz_only`; `layout`: `three_tall` or `two_tall`; `slot_0`/`slot_1`: empty, `weather`, or `f1_countdown`; optional IANA `timezone`; `fps`: `1...120`. `slot_1` is not rendered in `two_tall`. |
| `clock` | Optional `api_key`, `location`, IANA `timezone`; `units`: `imperial` or `metric`; `fps`: `1...120`. |
| `weather` | `lat`: `-90...90` or null; `lon`: `-180...180` or null; `units`: `imperial` or `metric`; `fps`: `1...120`. It does not fetch until both coordinates are set. |
| `f1_timing` | Optional `host` (blank means `localhost`) and `port` (`1...65535`); `interval_cycle_seconds`: `1...120`; `fps`: `1...120`. |
| `f1_countdown` | `show_all_sessions`: Boolean; `fps`: `1...120`. |

The persisted document also includes operational fields such as `provisioning_complete`, `setup_complete`, `wifi_ssid`, `eink_port`, and `modules`. The normal config API cannot write those fields and intentionally cannot change Wi-Fi credentials.

## iOS networking notes

- The URL is HTTP. The app needs a narrowly scoped App Transport Security exception for local HTTP traffic unless Pitwall later adds HTTPS. Declare local-network usage text if the app discovers/connects to local devices.
- Keep the base URL user-editable until a discovery mechanism is productized. The BLE-reported IP is a useful handoff, but DHCP can change it.
- Decode response objects with optional/flexible fields and ignore unknown JSON keys so config and metadata can evolve.
