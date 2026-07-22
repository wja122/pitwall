package modules

import "sort"

// Factory constructs a fresh Module instance from its per-module config
// (the "modules.<name>" sub-tree of config.json, already merged with any
// runtime globals it needs).
type Factory func(cfg map[string]any) Module

type registryEntry struct {
	description string
	defaultFPS  int
	setupFields []FieldDescriptor
	factory     Factory
}

var registry = map[string]registryEntry{}

// Register adds a module factory under name. Call from an init() in each
// module's package — main blank-imports every module package
// (_ "pitwall/internal/modules/clock") purely to trigger these, the same
// role Python's registry.discover() plays via pkgutil.
//
// setupFields mirrors BaseModule.setup_fields() being a classmethod in
// Python (queryable without an instance) — pass nil if the module needs no
// setup-wizard fields.
func Register(name, description string, defaultFPS int, setupFields []FieldDescriptor, factory Factory) {
	registry[name] = registryEntry{description: description, defaultFPS: defaultFPS, setupFields: setupFields, factory: factory}
}

// New constructs a fresh instance of the named module, or (nil, false) if
// no module is registered under that name.
func New(name string, cfg map[string]any) (Module, bool) {
	entry, ok := registry[name]
	if !ok {
		return nil, false
	}
	return entry.factory(cfg), true
}

// Info is the metadata the web UI's module list needs, without having to
// construct an instance first.
type Info struct {
	Name        string
	Description string
	DefaultFPS  int
	SetupFields []FieldDescriptor
}

// All returns metadata for every registered module, sorted by name.
func All() []Info {
	out := make([]Info, 0, len(registry))
	for name, entry := range registry {
		out = append(out, Info{
			Name:        name,
			Description: entry.description,
			DefaultFPS:  entry.defaultFPS,
			SetupFields: entry.setupFields,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Exists reports whether a module is registered under name.
func Exists(name string) bool {
	_, ok := registry[name]
	return ok
}
