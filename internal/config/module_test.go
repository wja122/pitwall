package config

import (
	"encoding/json"
	"testing"
)

func TestModuleContextPreservesSource(t *testing.T) {
	cfg, err := Decode([]byte(`{"multiviewer_host":"192.0.2.1","modules":{"f1_timing":{},"home":{"layout":"two_tall"},"weather":{"lat":40,"lon":-80},"f1_countdown":{"show_all_sessions":false}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var timing map[string]any
	_ = json.Unmarshal(ForModule(cfg, "f1_timing"), &timing)
	if timing["host"] != "192.0.2.1" {
		t.Fatal("global host not injected")
	}
	var home map[string]json.RawMessage
	_ = json.Unmarshal(ForModule(cfg, "home"), &home)
	if len(home["weather_cfg"]) == 0 || len(home["countdown_cfg"]) == 0 {
		t.Fatal("widget sources missing")
	}
	if string(cfg.Modules["f1_timing"]) != "{}" {
		t.Fatal("injection mutated source")
	}
	cfg.Modules["f1_timing"] = json.RawMessage(`{"host":"override"}`)
	_ = json.Unmarshal(ForModule(cfg, "f1_timing"), &timing)
	if timing["host"] != "override" {
		t.Fatal("explicit host ignored")
	}
}
