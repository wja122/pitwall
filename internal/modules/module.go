// Package modules defines modules whose rendering never performs network I/O.
package modules

import (
	"context"
	"encoding/json"
	"fmt"
	"image/draw"
	"sort"
	"time"
)

// Each instance has immutable configuration. Updates create a new instance;
// Stop cancels and joins the previous worker before Start launches its successor.
type Module interface {
	Start(context.Context)
	Stop()
	Render(draw.Image, time.Time)
	Config() map[string]any
	Status() map[string]any
	FPS() int
}

type Field map[string]any
type Spec struct {
	Name        string                                `json:"name"`
	Description string                                `json:"description"`
	DefaultFPS  int                                   `json:"default_fps"`
	Fields      []Field                               `json:"fields"`
	New         func(json.RawMessage) (Module, error) `json:"-"`
}

// Registry is populated at startup and then read-only.
type Registry struct{ specs map[string]Spec }

func NewRegistry(specs ...Spec) *Registry {
	r := &Registry{specs: make(map[string]Spec)}
	for _, s := range specs {
		if _, ok := r.specs[s.Name]; ok {
			panic("duplicate module: " + s.Name)
		}
		r.specs[s.Name] = s
	}
	return r
}
func (r *Registry) Get(name string) (Spec, bool) { s, ok := r.specs[name]; return s, ok }
func (r *Registry) New(name string, cfg json.RawMessage) (Module, error) {
	s, ok := r.Get(name)
	if !ok {
		return nil, fmt.Errorf("unknown module: %s", name)
	}
	return s.New(cfg)
}
func (r *Registry) All() []Spec {
	all := make([]Spec, 0, len(r.specs))
	for _, s := range r.specs {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all
}
