// Package widgets defines the contract every Home-module widget must
// satisfy. Ported from widgets/base.py's BaseWidget.
package widgets

import "image/draw"

// Widget renders into a sub-region of the Home module's canvas.
//
// Unlike full-screen Modules, widgets receive explicit (x, y, w, h) bounds
// and must confine all drawing to that rectangle. They manage their own
// background data goroutines internally.
type Widget interface {
	Name() string
	Description() string
	// SupportedHeights are the pixel heights this widget can render at —
	// always a subset of the Home module's slot heights (55 for
	// three_tall, 111 for two_tall).
	SupportedHeights() []int

	Start()
	Stop()
	// Render draws one frame into the (x, y, w, h) bounding box. Called
	// from the display goroutine — must be safe to call concurrently with
	// Start/Stop.
	Render(img draw.Image, x, y, w, h int)
}
