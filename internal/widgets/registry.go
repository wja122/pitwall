package widgets

import "sort"

// Factory constructs a fresh Widget instance from its config.
type Factory func(cfg map[string]any) Widget

type registryEntry struct {
	description      string
	supportedHeights []int
	factory          Factory
}

var registry = map[string]registryEntry{}

// Register adds a widget factory under name. Call from an init() in each
// widget's package — mirrors modules.Register.
func Register(name, description string, supportedHeights []int, factory Factory) {
	registry[name] = registryEntry{description: description, supportedHeights: supportedHeights, factory: factory}
}

// New constructs a fresh instance of the named widget, or (nil, false) if
// no widget is registered under that name.
func New(name string, cfg map[string]any) (Widget, bool) {
	entry, ok := registry[name]
	if !ok {
		return nil, false
	}
	return entry.factory(cfg), true
}

// Info is the metadata the web UI's widget picker needs.
type Info struct {
	Name             string
	Description      string
	SupportedHeights []int
}

// All returns metadata for every registered widget, sorted by name.
func All() []Info {
	out := make([]Info, 0, len(registry))
	for name, entry := range registry {
		out = append(out, Info{Name: name, Description: entry.description, SupportedHeights: entry.supportedHeights})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Exists reports whether a widget is registered under name.
func Exists(name string) bool {
	_, ok := registry[name]
	return ok
}
