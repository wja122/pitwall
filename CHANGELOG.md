# Changelog

All notable Pitwall changes are documented here.

## Unreleased

## 0.0.5 - 2026-11-01

- Expanded pit-state labels to `IN PIT` and `PIT OUT`.

## 0.0.4 - 2026-11-01

- Moved the leader/interval indicator from each driver row to the header above
  the timing column.

## 0.0.3 - 2026-11-01

- Added gaps between mini-sector tiles and prevented row background colors from
  covering mini-sector bars.
- Label race timing values as `L` (leader gap) or `I` (interval to the car
  ahead).

## 0.0.2 - 2026-11-01

- Added mini-sector status bars above full sector bars, with one-pixel gaps
  between sectors.
- Show the active yellow-flag sector in the status bar.
- Kept six timing rows fixed, continuously scrolled the next three, and
  reserved the final row for the latest race-control message.

## 0.0.1 - 2026-11-01

- Added the initial release version marker and exposed it through the dashboard
  status response and `pitwall -version`.
- Added F1 race-tower switching between gap to leader and interval to the car
  ahead, configurable from 1 to 120 seconds (10 seconds by default).
