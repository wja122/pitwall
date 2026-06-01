# Pitwall HTTP API

Reference for the Flask API exposed by `web/app.py`. Written for external agents
(Hermes and friends) that read or drive the display.

---

## 1. Orientation

- **Base URL:** `http://<pi-ip>/` — default Flask port, plain HTTP, LAN only.
- **Auth:** none. Anything on the LAN can call anything.
- **Content type:** every request/response body is JSON. `POST` bodies that
  expect JSON also need the `Content-Type: application/json` header.
- **State model:** one display, one active module, one set of notification
  overlays. There is no per-client state — every caller sees the same view.
- **Persistence:** module activation, brightness, and config writes are
  persisted to `config.json` and survive restarts. `power` and notifications
  are in-memory only.
- **Errors:** `4xx` with `{"error": "<message>"}`. Success responses vary by
  endpoint — see each entry.

---

## 2. How an agent should use this API

The display is shared with the human user. Be conservative.

1. **Read before you write.** `GET /api/status` and `GET /api/modules` tell
   you what's already on screen. If `mode == 'f1_timing'`, the user is
   probably watching a session — don't interrupt with non-urgent overlays.
2. **Prefer notifications over module switches.** Switching modules takes
   over the whole screen and loses the user's prior context. A notification
   with `style: "home_slot"` is the least-invasive option; `style: "full"`
   with a short TTL is the next step up. Activating a different module
   should be reserved for explicit user intent.
3. **Always set a TTL.** Default is 30 s, max is 3600 s (1 hour). For
   things that should clear themselves (game starts, server outages, build
   notifications) lean short. The display is glanceable, not a backlog.
4. **Idempotency.** Re-activating the current module is a no-op in effect.
   Re-posting a notification creates a new one — there is no dedup. If you
   want to update an existing notification, `DELETE` it and post a new one.
5. **Layout matters for home slots.** Slot `1` only exists when
   `layout == 'three_tall'`. Read it from `/api/status` first.

---

## 3. Discovery

When you arrive cold, these are the calls that tell you what's possible.

### `GET /api/status`
Current state of the display. Cheap — poll this freely.

```json
{
  "mode": "home",          // active module name, or "none"
  "fps": 1.0,              // measured frame rate
  "stub": false,           // true on dev machines (no real LED panel)
  "power": true,           // display on/off
  "brightness": 75,        // 0-100
  "layout": "three_tall"   // home layout, or null when home isn't active
}
```

`layout` values when `mode == 'home'`:
- `"three_tall"` — two widget slots (`0` top, `1` bottom)
- `"two_tall"` — one widget slot (`0` only)

### `GET /api/modules`
Every module that can be activated.

```json
[
  {
    "name": "clock",
    "description": "Big digital clock",
    "default_fps": 1,
    "is_active": false
  },
  ...
]
```

### `GET /api/widgets`
Widgets that can be slotted into the home module (read-only — agents don't
configure widgets directly; the user does that via the web UI).

```json
[
  { "name": "weather", "description": "...", "supported_heights": [55, 111] },
  ...
]
```

### `GET /api/system`
Pi host stats. Any field may be `null` on a non-Pi host.

```json
{
  "cpu_temp_c": 48.2,
  "mem_total_mb": 3792,
  "mem_used_mb": 612,
  "mem_pct": 16,
  "uptime": "2h14m",
  "uptime_s": 8052,
  "ip": "192.168.1.47"
}
```

### `GET /api/config`
Full `config.json` minus secrets (`wifi_password` stripped). Use this when
you need to know things like `multiviewer_host` or the saved layout for a
module that isn't currently active.

### `GET /api/module/<name>/config`
Current config for one module. If the module is active, returns its live
config (may include runtime fields). Otherwise returns the on-disk slice.

---

## 4. Module control

### `POST /api/module/<name>/activate`
Switch the active module. No body needed.

```http
POST /api/module/f1_timing/activate
```

Response: `{ "active": "f1_timing" }`. Returns `404` with
`{"error": "unknown module: <name>"}` if the name isn't registered.

### `POST /api/module/<name>/config`
Merge-update a module's config. Only the keys you send are touched; the rest
of the module's config is left alone. Persists to disk and, if the module
is active, the live instance picks up the change without a restart.

```json
{ "delay_offset_seconds": 30 }
```

Response: `{ "saved": "<name>" }`.

---

## 5. Display control

### `POST /api/brightness`
```json
{ "brightness": 60 }
```
`0`–`100`, clamped. Response: `{ "brightness": 60 }`. Persisted.

### `POST /api/power`
```json
{ "on": false }
```
Blanks the panel. Response: `{ "power": false }`. **Not persisted** — resets
to `true` on restart.

### `POST /api/config`
Update a global setting. Only these keys are accepted; anything else is
silently dropped:

- `multiviewer_host`
- `multiviewer_auto_switch`
- `multiviewer_hold_seconds`
- `gpio_slowdown`
- `brightness`

Response: `{ "saved": true }`.

---

## 6. Notifications (overlay engine)

Fire-and-forget overlays drawn on top of whatever module is active. Two
surfaces:

- **`full`** — covers the whole 128×192 canvas, ignores the active module.
- **`home_slot`** — replaces one home widget slot (renders only while the
  `home` module is active; otherwise it waits silently until home becomes
  active or the TTL expires).

When multiple notifications exist on the same surface, the **most recently
created non-expired one renders**. Older ones stay in the list and resurface
as newer ones expire or are deleted.

Colors are agent-controlled — the API does not assign meaning to red vs. green.

### `POST /api/notify`
Create a notification.

```json
{
  "style": "full",
  "title": "PIRATES",
  "body": "Top of the 1st in 5 min",
  "bg_color": "#001F4D",
  "fg_color": "#FFD700",
  "ttl_seconds": 30
}
```

| Field         | Required             | Notes |
|---------------|----------------------|-------|
| `style`       | yes                  | `"full"` or `"home_slot"`. |
| `title`       | one of title/body    | F57 bitmap, upper-cased by the renderer, truncated to fit. |
| `body`        | one of title/body    | F35 bitmap, word-wrapped to fit. |
| `bg_color`    | no                   | `#RRGGBB`. Default `#000000`. |
| `fg_color`    | no                   | `#RRGGBB`. Default `#FFFFFF`. |
| `ttl_seconds` | no                   | `1`–`3600`. Default `30`. |
| `slot`        | yes for `home_slot`  | `0` (top) or `1` (bottom, three-tall only). |

Response `201`:
```json
{
  "id": "a1b2c3d4e5f6",
  "style": "full",
  "title": "PIRATES",
  "body": "Top of the 1st in 5 min",
  "bg_color": "#001F4D",
  "fg_color": "#FFD700",
  "slot": null,
  "created_at": 1748800000.0,
  "expires_at": 1748800030.0
}
```

Save the `id` if you want to dismiss the notification before its TTL.

### `GET /api/notify`
List all live (non-expired) notifications, oldest first. Same shape as the
create response.

### `DELETE /api/notify/<id>`
Dismiss one notification. `404` `{"error": "not found"}` if the id doesn't
exist or has already expired.

### `DELETE /api/notify`
Clear every active notification.

```json
{ "cleared": 3 }
```

---

## 7. Recipes

Common patterns, copy-pasteable.

### Show an alert for 30 seconds
```http
POST /api/notify
{
  "style": "full",
  "title": "BUILD FAILED",
  "body": "main branch — see CI",
  "bg_color": "#400000",
  "fg_color": "#FFFFFF"
}
```

### Put ambient info in a home slot
First check the layout:
```http
GET /api/status
→ { ..., "mode": "home", "layout": "three_tall", ... }
```
Then post to slot `0` (top) or `1` (bottom):
```http
POST /api/notify
{
  "style": "home_slot",
  "slot": 1,
  "title": "STANDUP",
  "body": "IN 10 MIN",
  "ttl_seconds": 600
}
```

### Replace a notification with an updated one
There is no in-place update. Delete and re-post:
```http
DELETE /api/notify/<old_id>
POST   /api/notify   { ...new payload... }
```

### Switch to a module then come back
The agent is responsible for tracking the prior mode.
```http
GET /api/status                         → { "mode": "home", ... }
POST /api/module/f1_timing/activate     → display now shows timing
... later ...
POST /api/module/home/activate          → back to home
```

### Dim at night
```http
POST /api/brightness   { "brightness": 20 }
```

### Drain everything you posted
```http
DELETE /api/notify
```
This clears *every* notification, including ones posted by the user via the
web UI (there is no per-caller scoping).

### Check if the user is actively watching something
```http
GET /api/status
```
If `mode` is `f1_timing` or another high-attention module, prefer
`home_slot` notifications or skip non-urgent ones entirely.

---

## 8. Error handling

All errors come back as `{"error": "<message>"}`.

| Status | When |
|--------|------|
| `400`  | Bad JSON, missing required field, invalid enum (`style`, `slot`), out-of-range value, non-numeric TTL. |
| `404`  | Unknown module name, unknown notification id. |

Network-level failures (the Pi is offline, Flask is down) surface as
connection refused / timeout from the HTTP client — there is no built-in
retry. Treat the API as best-effort.

---

## 9. Gotchas

- **`home_slot` is silent when home isn't active.** A `home_slot`
  notification posted while `mode != 'home'` does nothing visible. It still
  counts against the list and will appear if/when home becomes active
  before the TTL expires. Check `GET /api/status` first if you need to know
  whether it'll be visible.
- **Slot `1` does not exist in `two_tall` layout.** Posting `slot: 1`
  while `layout == 'two_tall'` is accepted by the API but never renders.
- **Text is upper-cased by the renderer.** Don't pre-upper-case payloads —
  the bitmap fonts only have uppercase glyphs and the renderer handles it.
- **Brightness 0 ≠ power off.** `brightness: 0` still runs the panel,
  it's just black. `power: false` halts the render loop.
- **No long-poll / websocket.** Agents that need to react to display state
  changes must poll `/api/status` (cheap; default `1` fps when idle).
- **No request IDs.** Two identical `POST /api/notify` calls create two
  notifications. The agent must dedup at its layer if needed.
- **No auth.** Any client on the LAN can change settings or clear your
  notifications. Don't depend on exclusive control.

---

## 10. Endpoint index

| Method | Path                                   | Purpose |
|--------|----------------------------------------|---------|
| GET    | `/api/status`                          | Active module, fps, power, brightness, home layout. |
| GET    | `/api/system`                          | Pi host stats. |
| GET    | `/api/modules`                         | List modules. |
| POST   | `/api/module/<name>/activate`          | Switch active module. |
| GET    | `/api/module/<name>/config`            | Read module config. |
| POST   | `/api/module/<name>/config`            | Merge-update module config. |
| GET    | `/api/widgets`                         | List home-module widgets. |
| POST   | `/api/brightness`                      | Set brightness (0–100). |
| POST   | `/api/power`                           | On/off (not persisted). |
| GET    | `/api/config`                          | Read full config (no secrets). |
| POST   | `/api/config`                          | Update allowed global keys. |
| POST   | `/api/notify`                          | Create notification. |
| GET    | `/api/notify`                          | List live notifications. |
| DELETE | `/api/notify`                          | Clear all notifications. |
| DELETE | `/api/notify/<id>`                     | Dismiss one notification. |

### Not for agents
- `GET /`, `GET /setup` — HTML pages for the human admin UI.
- `GET /preview/stream` — MJPEG of a simulated panel; only mounted in stub
  mode on dev machines.
- `GET /api/setup/fields`, `POST /api/setup/complete` — first-boot wizard.
- `POST /api/debug/alert/<kind>` — injects a fake NWS alert into the
  weather module for testing. Weather-specific, fixture-based, not a
  general notification primitive.
