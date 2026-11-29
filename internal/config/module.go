package config

import "encoding/json"

// ForModule injects shared settings without writing them into module config.
func ForModule(c Config, name string) json.RawMessage {
	raw := c.Modules[name]
	if name != "home" && name != "f1_timing" && name != "sports_scoreboard" && name != "sports_slate" {
		return raw
	}
	values := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &values); err != nil || values == nil {
			return raw
		}
	}
	if name == "f1_timing" {
		if v, ok := values["host"]; !ok || string(v) == `""` {
			values["host"], _ = json.Marshal(c.MultiviewerHost)
		}
	}
	if name == "sports_scoreboard" || name == "sports_slate" {
		values["api_key"], _ = json.Marshal(c.BallDontLieKey)
	}
	if name == "home" {
		for key, source := range map[string]string{"weather_cfg": "weather", "countdown_cfg": "f1_countdown"} {
			v := c.Modules[source]
			if len(v) == 0 || string(v) == "null" {
				v = json.RawMessage(`{}`)
			}
			values[key] = v
		}
	}
	result, _ := json.Marshal(values)
	return result
}
