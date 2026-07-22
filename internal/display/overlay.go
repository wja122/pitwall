package display

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultTTL and MaxTTL bound how long a notification without/with an
// explicit TTL stays alive.
const (
	DefaultTTL = 30 * time.Second
	MaxTTL     = 3600 * time.Second
)

var (
	defaultOverlayBG = color.RGBA{0, 0, 0, 255}
	defaultOverlayFG = color.RGBA{255, 255, 255, 255}
)

// Notification is a single live overlay notification — either a full-screen
// takeover or bound to one home-module widget slot. Ported from
// display/overlay.py's Notification dataclass.
type Notification struct {
	ID        string
	Style     string // "full" or "home_slot"
	Title     string
	Body      string
	BG        color.RGBA
	FG        color.RGBA
	CreatedAt time.Time
	ExpiresAt time.Time
	Slot      *int // only meaningful when Style == "home_slot"
}

// NotificationJSON is the wire representation for the (future) web API.
type NotificationJSON struct {
	ID        string  `json:"id"`
	Style     string  `json:"style"`
	Title     string  `json:"title"`
	Body      string  `json:"body"`
	BGColor   string  `json:"bg_color"`
	FGColor   string  `json:"fg_color"`
	Slot      *int    `json:"slot"`
	CreatedAt float64 `json:"created_at"`
	ExpiresAt float64 `json:"expires_at"`
}

// ToJSON converts to the wire representation.
func (n *Notification) ToJSON() NotificationJSON {
	return NotificationJSON{
		ID:        n.ID,
		Style:     n.Style,
		Title:     n.Title,
		Body:      n.Body,
		BGColor:   hexColor(n.BG),
		FGColor:   hexColor(n.FG),
		Slot:      n.Slot,
		CreatedAt: float64(n.CreatedAt.UnixNano()) / 1e9,
		ExpiresAt: float64(n.ExpiresAt.UnixNano()) / 1e9,
	}
}

func hexColor(c color.RGBA) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// OverlayManager is a thread-safe registry of active notifications plus the
// render helpers that paint them. Ported from display/overlay.py.
type OverlayManager struct {
	mu    sync.Mutex
	items map[string]*Notification
}

// NewOverlayManager creates an empty manager. Most callers want the shared
// singleton via GetOverlayManager instead.
func NewOverlayManager() *OverlayManager {
	return &OverlayManager{items: make(map[string]*Notification)}
}

// AddOptions configures a new notification. BGColor/FGColor are "#RRGGBB"
// strings (empty = default); TTLSeconds <= 0 picks DefaultTTL.
type AddOptions struct {
	Style      string
	Title      string
	Body       string
	BGColor    string
	FGColor    string
	TTLSeconds float64
	Slot       *int
}

// Add creates, stores, and returns a new notification.
func (m *OverlayManager) Add(opts AddOptions) *Notification {
	ttl := DefaultTTL
	if opts.TTLSeconds > 0 {
		ttl = time.Duration(opts.TTLSeconds * float64(time.Second))
	}
	if ttl < time.Second {
		ttl = time.Second
	} else if ttl > MaxTTL {
		ttl = MaxTTL
	}

	now := time.Now()
	item := &Notification{
		ID:        generateID(),
		Style:     opts.Style,
		Title:     opts.Title,
		Body:      opts.Body,
		BG:        parseHexColor(opts.BGColor, defaultOverlayBG),
		FG:        parseHexColor(opts.FGColor, defaultOverlayFG),
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
		Slot:      opts.Slot,
	}

	m.mu.Lock()
	m.items[item.ID] = item
	m.mu.Unlock()
	return item
}

// Remove deletes a notification by id. Returns false if it wasn't found.
func (m *OverlayManager) Remove(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[id]; !ok {
		return false
	}
	delete(m.items, id)
	return true
}

// Clear drops every notification and returns the count cleared.
func (m *OverlayManager) Clear() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.items)
	m.items = make(map[string]*Notification)
	return n
}

// List returns a snapshot of currently live notifications, oldest first.
func (m *OverlayManager) List() []*Notification {
	m.purgeExpired()
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Notification, 0, len(m.items))
	for _, n := range m.items {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// ActiveFull returns the most recent non-expired full-screen notification, or nil.
func (m *OverlayManager) ActiveFull() *Notification {
	m.purgeExpired()
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest *Notification
	for _, n := range m.items {
		if n.Style != "full" {
			continue
		}
		if latest == nil || n.CreatedAt.After(latest.CreatedAt) {
			latest = n
		}
	}
	return latest
}

// ActiveHomeSlot returns the most recent non-expired home-slot notification
// for this slot, or nil.
func (m *OverlayManager) ActiveHomeSlot(slot int) *Notification {
	m.purgeExpired()
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest *Notification
	for _, n := range m.items {
		if n.Style != "home_slot" || n.Slot == nil || *n.Slot != slot {
			continue
		}
		if latest == nil || n.CreatedAt.After(latest.CreatedAt) {
			latest = n
		}
	}
	return latest
}

func (m *OverlayManager) purgeExpired() {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.items {
		if !v.ExpiresAt.After(now) {
			delete(m.items, k)
		}
	}
}

// RenderFull paints the active full-screen notification over the whole canvas.
func (m *OverlayManager) RenderFull(img draw.Image) {
	n := m.ActiveFull()
	if n == nil {
		return
	}
	FillRect(img, image.Rect(0, 0, Width, Height), n.BG)
	renderTextBlock(img, 0, 0, Width, Height, n.Title, n.Body, n.FG)
}

// RenderHomeSlot paints a home-slot notification into (x, y, w, h). Returns
// true if something was drawn.
func (m *OverlayManager) RenderHomeSlot(img draw.Image, slot, x, y, w, h int) bool {
	n := m.ActiveHomeSlot(slot)
	if n == nil {
		return false
	}
	FillRect(img, image.Rect(x, y, x+w, y+h), n.BG)
	renderTextBlock(img, x, y, w, h, n.Title, n.Body, n.FG)
	return true
}

func generateID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var overlayManager = NewOverlayManager()

// GetOverlayManager returns the process-wide overlay manager singleton —
// shared by the driver, the (future) home module, and the (future) web
// routes without explicit wiring, same as display/overlay.py's module-level
// singleton.
func GetOverlayManager() *OverlayManager { return overlayManager }

// ── Text block rendering ────────────────────────────────────────────────────

const (
	f57Advance = 6
	f35Advance = 4
	f57LineH   = 9 // 7px glyph + 2px leading
	f35LineH   = 7 // 5px glyph + 2px leading
)

// renderTextBlock draws title (F57) above body (F35, word-wrapped),
// centered in the (x, y, w, h) box.
func renderTextBlock(img draw.Image, x, y, w, h int, title, body string, fg color.RGBA) {
	cx := x + w/2
	curY := y + 4

	if title != "" {
		maxTitleChars := w / f57Advance
		if maxTitleChars < 1 {
			maxTitleChars = 1
		}
		t := strings.ToUpper(title)
		if len(t) > maxTitleChars {
			t = t[:maxTitleChars-1] + "."
		}
		tx := cx - TextWidth57(t, 1)/2
		DrawF57(img, tx, curY, 1, t, fg, Width+1)
		curY += f57LineH + 2
	}

	if body != "" {
		maxBodyChars := w / f35Advance
		if maxBodyChars < 1 {
			maxBodyChars = 1
		}
		remaining := h - (curY - y) - 2
		maxLines := remaining / f35LineH
		if maxLines < 0 {
			maxLines = 0
		}
		lines := wrapText(strings.ToUpper(body), maxBodyChars)
		if len(lines) > maxLines {
			lines = lines[:maxLines]
		}
		for _, line := range lines {
			lx := cx - TextWidth35(line, 1)/2
			DrawF35(img, lx, curY, 1, line, fg, Width+1)
			curY += f35LineH
		}
	}
}

// wrapText greedily word-wraps text to maxChars per line. Words longer than
// maxChars get hard-broken.
func wrapText(text string, maxChars int) []string {
	if text == "" || maxChars <= 0 {
		return nil
	}
	var lines []string
	cur := ""
	for _, word := range strings.Fields(text) {
		for len(word) > maxChars {
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			lines = append(lines, word[:maxChars])
			word = word[maxChars:]
		}
		switch {
		case cur == "":
			cur = word
		case len(cur)+1+len(word) <= maxChars:
			cur = cur + " " + word
		default:
			lines = append(lines, cur)
			cur = word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// parseHexColor parses "#RRGGBB" / "RRGGBB", falling back on bad input.
func parseHexColor(value string, fallback color.RGBA) color.RGBA {
	s := strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(s) != 6 {
		return fallback
	}
	r, err1 := strconv.ParseUint(s[0:2], 16, 8)
	g, err2 := strconv.ParseUint(s[2:4], 16, 8)
	b, err3 := strconv.ParseUint(s[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return fallback
	}
	return color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
}
