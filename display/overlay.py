"""Notification overlay engine.

Sits between the active module's render() and the matrix swap. Supports
two surfaces:

  - 'full'       — full-screen takeover, drawn over whatever module is active
  - 'home_slot'  — replaces a single HomeModule widget slot

Notifications are fire-and-forget with a TTL. Multiple may be in flight;
the renderer shows the most recently created non-expired notification per
surface (per slot for home_slot).

Exposed as a module-level singleton so the driver, the home module, and the
Flask routes all share the same state without explicit wiring.
"""
from __future__ import annotations

import threading
import time
import uuid
from dataclasses import dataclass
from typing import Any, Optional

from display.fonts import F35, F57
from display.renderer import (
    HEIGHT,
    WIDTH,
    draw_text_centered,
    fill_rect,
)

DEFAULT_TTL_SECONDS = 30.0
MAX_TTL_SECONDS = 3600.0
DEFAULT_BG = (0, 0, 0)
DEFAULT_FG = (255, 255, 255)


def _parse_hex(value: Optional[str], fallback: tuple[int, int, int]) -> tuple[int, int, int]:
    """Parse '#RRGGBB' / 'RRGGBB' to an (r, g, b) tuple, falling back on bad input."""
    if not value:
        return fallback
    s = value.strip().lstrip('#')
    if len(s) != 6:
        return fallback
    try:
        return (int(s[0:2], 16), int(s[2:4], 16), int(s[4:6], 16))
    except ValueError:
        return fallback


@dataclass
class Notification:
    """A single live notification."""

    id:         str
    style:      str
    title:      str
    body:       str
    bg:         tuple[int, int, int]
    fg:         tuple[int, int, int]
    created_at: float
    expires_at: float
    slot:       Optional[int] = None

    def to_dict(self) -> dict[str, Any]:
        return {
            'id':         self.id,
            'style':      self.style,
            'title':      self.title,
            'body':       self.body,
            'bg_color':   '#{:02X}{:02X}{:02X}'.format(*self.bg),
            'fg_color':   '#{:02X}{:02X}{:02X}'.format(*self.fg),
            'slot':       self.slot,
            'created_at': self.created_at,
            'expires_at': self.expires_at,
        }


class OverlayManager:
    """Thread-safe registry of active notifications, plus render helpers."""

    def __init__(self) -> None:
        self._items: dict[str, Notification] = {}
        self._lock = threading.Lock()

    # ------------------------------------------------------------------
    # Mutation
    # ------------------------------------------------------------------

    def add(
        self,
        style:       str,
        title:       str,
        body:        str,
        bg_color:    Optional[str] = None,
        fg_color:    Optional[str] = None,
        ttl_seconds: Optional[float] = None,
        slot:        Optional[int] = None,
    ) -> Notification:
        """Create a new notification, store it, and return it."""
        ttl = float(ttl_seconds if ttl_seconds is not None else DEFAULT_TTL_SECONDS)
        ttl = max(1.0, min(MAX_TTL_SECONDS, ttl))
        now = time.time()
        item = Notification(
            id=uuid.uuid4().hex[:12],
            style=style,
            title=title,
            body=body,
            bg=_parse_hex(bg_color, DEFAULT_BG),
            fg=_parse_hex(fg_color, DEFAULT_FG),
            created_at=now,
            expires_at=now + ttl,
            slot=slot,
        )
        with self._lock:
            self._items[item.id] = item
        return item

    def remove(self, nid: str) -> bool:
        """Delete a notification by id. Returns False if it wasn't found."""
        with self._lock:
            return self._items.pop(nid, None) is not None

    def clear(self) -> int:
        """Drop every notification. Returns the count cleared."""
        with self._lock:
            n = len(self._items)
            self._items.clear()
            return n

    def list(self) -> list[Notification]:
        """Snapshot of currently live notifications, oldest first."""
        self._purge_expired()
        with self._lock:
            return sorted(self._items.values(), key=lambda n: n.created_at)

    # ------------------------------------------------------------------
    # Render-side accessors
    # ------------------------------------------------------------------

    def active_full(self) -> Optional[Notification]:
        """Most recent non-expired full-screen notification, or None."""
        self._purge_expired()
        with self._lock:
            full = [n for n in self._items.values() if n.style == 'full']
        return max(full, key=lambda n: n.created_at) if full else None

    def active_home_slot(self, slot: int) -> Optional[Notification]:
        """Most recent non-expired home-slot notification for this slot, or None."""
        self._purge_expired()
        with self._lock:
            matches = [n for n in self._items.values()
                       if n.style == 'home_slot' and n.slot == slot]
        return max(matches, key=lambda n: n.created_at) if matches else None

    def _purge_expired(self) -> None:
        now = time.time()
        with self._lock:
            stale = [k for k, v in self._items.items() if v.expires_at <= now]
            for k in stale:
                del self._items[k]

    # ------------------------------------------------------------------
    # Rendering
    # ------------------------------------------------------------------

    def render_full(self, canvas: Any) -> None:
        """Paint the active full-screen notification over the entire canvas."""
        n = self.active_full()
        if n is None:
            return
        fill_rect(canvas, 0, 0, WIDTH, HEIGHT, *n.bg)
        _render_text_block(canvas, 0, 0, WIDTH, HEIGHT, n.title, n.body, n.fg)

    def render_home_slot(
        self, canvas: Any, slot: int,
        x: int, y: int, w: int, h: int,
    ) -> bool:
        """Paint a home-slot notification into (x, y, w, h). Returns True if drawn."""
        n = self.active_home_slot(slot)
        if n is None:
            return False
        fill_rect(canvas, x, y, w, h, *n.bg)
        _render_text_block(canvas, x, y, w, h, n.title, n.body, n.fg)
        return True


def _wrap(text: str, max_chars: int) -> list[str]:
    """Greedy word-wrap. Words longer than max_chars get hard-broken."""
    if not text or max_chars <= 0:
        return []
    lines: list[str] = []
    cur = ''
    for word in text.split():
        while len(word) > max_chars:
            if cur:
                lines.append(cur)
                cur = ''
            lines.append(word[:max_chars])
            word = word[max_chars:]
        if not cur:
            cur = word
        elif len(cur) + 1 + len(word) <= max_chars:
            cur = f'{cur} {word}'
        else:
            lines.append(cur)
            cur = word
    if cur:
        lines.append(cur)
    return lines


_F57_ADVANCE = 6
_F35_ADVANCE = 4
_F57_LINE_H  = 9   # 7px glyph + 2px leading
_F35_LINE_H  = 7   # 5px glyph + 2px leading


def _render_text_block(
    canvas: Any, x: int, y: int, w: int, h: int,
    title: str, body: str, fg: tuple[int, int, int],
) -> None:
    """Render title (F57) above body (F35, wrapped) centered in the box."""
    cx = x + w // 2
    cur_y = y + 4

    if title:
        max_title_chars = max(1, w // _F57_ADVANCE)
        t = title.upper()
        if len(t) > max_title_chars:
            t = t[:max_title_chars - 1] + '.'
        draw_text_centered(canvas, F57, cx, cur_y, *fg, t)
        cur_y += _F57_LINE_H + 2

    if body:
        max_body_chars = max(1, w // _F35_ADVANCE)
        remaining = h - (cur_y - y) - 2
        max_lines = max(0, remaining // _F35_LINE_H)
        for line in _wrap(body.upper(), max_body_chars)[:max_lines]:
            draw_text_centered(canvas, F35, cx, cur_y, *fg, line)
            cur_y += _F35_LINE_H


_manager = OverlayManager()


def get_overlay_manager() -> OverlayManager:
    """Return the process-wide overlay manager singleton."""
    return _manager
