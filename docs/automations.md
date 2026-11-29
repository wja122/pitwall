# Display automations (Go v1)

The browser dashboard has an Automations page. Rules are stored in the `automations`
object of the Go configuration file and evaluated by the Go process. A future
mobile client can use the same HTTP API. Automations are disabled by default.

## Rules

Each enabled rule chooses one registered display mode. Higher priority wins;
equal priorities keep the order shown in the saved rule list. When no rule
matches, Pitwall shows the preferred display in `active_module`. Automatic mode
changes do not overwrite that preference.

The v1 builder supports:

- **F1 session window:** select session types (or all), minutes before the
  scheduled start, minutes after the actual finish, and whether the matching
  MultiViewer feed must be healthy, unavailable, or either.
- **Daily window:** start and end times in the device's local timezone. Windows
  can cross midnight.

The F1 weekend preset installs two rules. It shows `f1_timing` from ten minutes
before a session when matching F1MV data is healthy. Otherwise it shows
`f1_countdown`. Both return to the preferred display after the session window.
The countdown display shows its existing LIVE card after scheduled start.

The schedule is fetched independently of the active display every four hours
from the calendar endpoint already used by `f1_countdown`. The local F1MV feed
is checked every five seconds. The monitor retains its last calendar in memory
if a refresh fails, and primes the countdown display with that calendar when
switching to fallback. A cold start without internet has no calendar until a
fetch succeeds. Feed data must identify the same session and be less than 15
seconds old. Switching between timing and countdown requires 15 seconds of a
stable decision to prevent flapping. A finished feed keeps the rule active for its configured after
period. A live session can overrun its scheduled duration, capped at six hours
from its scheduled start; without feed data, the scheduled duration is used.

Manual mode changes become the new preferred display and temporarily hold off
rules. The hold lasts one hour normally, or six hours when a rule was active.
The status API reports the effective mode, preferred mode, selected rule, reason,
feed health, next session, and manual hold time.

## API

- `GET /api/automations` returns the saved config, current status, and F1 preset.
- `POST /api/automations` validates and atomically saves a complete config.
- `POST /api/automations/preview` evaluates a complete config against current
  conditions without saving or switching the display. The browser's **Test now**
  control uses this endpoint.

Rule IDs must be unique. The server validates triggers, times, offsets, priority,
and registered mode names. There is no rule scripting or external action in v1.
Weather alert triggers, brightness actions, and remote/mobile access are future
work. The older `multiviewer_auto_switch` and `multiviewer_hold_seconds` config
keys remain preserved for compatibility; the v1 engine uses `automations`.
