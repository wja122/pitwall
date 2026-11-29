package f1timing

import (
	"image"
	"pitwall/internal/display"
	"strings"
	"time"
)

// PreviewFrame runs the same renderer as the display with supplied sample
// state. The local track preview uses it to show the real layout without F1MV
// or physical matrix hardware.
func PreviewFrame(s State, now time.Time, elapsed time.Duration) *image.RGBA {
	t := &Timing{state: &s, renderSessionKey: s.SessionKey, renderSessionStatus: strings.ToUpper(s.SessionStatus)}
	if elapsed > 0 && (s.Type == "Race" || s.Type == "Sprint") {
		if now.Before(s.StartAt) {
			t.preRaceGridAt = now.Add(-elapsed)
		} else {
			t.beforeScreenAt = now.Add(-elapsed)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, display.Width, display.Height))
	t.Render(img, now)
	return img
}
