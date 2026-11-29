package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		bad        bool
	}{
		{"defaults", `{}`, false},
		{"zero brightness", `{"brightness":0,"gpio_slowdown":0,"modules":{"weather":{"lat":null}}}`, false},
		{"out of range", `{"brightness":101}`, true},
		{"negative slowdown", `{"gpio_slowdown":-1}`, true},
		{"malformed", `{`, true},
		{"null", `null`, true},
		{"wrong type", `{"brightness":"75"}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tt.body), 0600); err != nil {
				t.Fatal(err)
			}
			c, err := Load(path, "")
			if (err != nil) != tt.bad {
				t.Fatalf("Load error = %v", err)
			}
			if tt.name == "defaults" && (c.Brightness != 75 || c.GPIOSlowdown != 4) {
				t.Fatalf("defaults: %+v", c)
			}
			if tt.name == "zero brightness" && (c.Brightness != 0 || c.GPIOSlowdown != 0) {
				t.Fatal("explicit zero overwritten")
			}
		})
	}
}

func TestFallbackOnlyWhenMissing(t *testing.T) {
	dir := t.TempDir()
	primary := filepath.Join(dir, "config.json")
	fallback := filepath.Join(dir, "example.json")
	if err := os.WriteFile(fallback, []byte(`{"brightness":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(primary, fallback)
	if err != nil || c.Brightness != 42 {
		t.Fatalf("fallback: %v, %v", c.Brightness, err)
	}
	if err := os.WriteFile(primary, []byte(`broken`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(primary, fallback); err == nil {
		t.Fatal("invalid primary silently replaced")
	}
}
