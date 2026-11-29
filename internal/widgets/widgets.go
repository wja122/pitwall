package widgets

import (
	"encoding/json"
	"fmt"
	"image/draw"
	"pitwall/internal/modules"
	"pitwall/internal/modules/f1countdown"
	"pitwall/internal/modules/weather"
	"time"
)

type Widget interface {
	modules.Module
	RenderWidget(draw.Image, time.Time)
}

func New(name string, cfg json.RawMessage) (Widget, error) {
	var m modules.Module
	var err error
	switch name {
	case "weather":
		m, err = weather.New(cfg)
	case "f1_countdown":
		m, err = f1countdown.New(cfg)
	default:
		return nil, fmt.Errorf("unknown widget: %s", name)
	}
	if err != nil {
		return nil, err
	}
	return m.(Widget), nil
}
func All() []map[string]any {
	return []map[string]any{{"name": "f1_countdown", "description": "Next F1 session countdown", "supported_heights": []int{67, 68, 136}}, {"name": "weather", "description": "Current conditions and high/low", "supported_heights": []int{67, 68, 136}}}
}
