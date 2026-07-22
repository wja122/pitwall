// Package modules defines the contract every Pitwall display module must
// satisfy. Ported from modules/base.py's BaseModule.
package modules

import "image/draw"

// Module is the contract every display module must implement.
//
// The display goroutine calls Render at the module's target FPS and owns
// no other synchronization for it — implementations must be safe to call
// concurrently with every other method, which may be called from HTTP
// handler goroutines at any time.
type Module interface {
	Name() string
	Description() string
	DefaultFPS() int

	Start()
	Stop()
	Render(img draw.Image)

	GetConfig() map[string]any
	SetConfig(cfg map[string]any)
	GetStatus() map[string]any

	// SetupFields describes config that must be collected before this
	// module can function (setup wizard). Return nil if none is needed.
	SetupFields() []FieldDescriptor
}

// SelectOption is one choice in a FieldDescriptor of type "select".
type SelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FieldDescriptor describes one piece of config the setup wizard should
// collect — ported from BaseModule.setup_fields()'s dict shape.
type FieldDescriptor struct {
	Key         string         `json:"key"`
	Label       string         `json:"label"`
	Type        string         `json:"type"` // text|password|number|select|toggle
	Required    bool           `json:"required"`
	Placeholder string         `json:"placeholder,omitempty"`
	Hint        string         `json:"hint,omitempty"`
	Default     any            `json:"default,omitempty"`
	Options     []SelectOption `json:"options,omitempty"`
	Step        string         `json:"step,omitempty"` // HTML number input step, e.g. "any"
}
