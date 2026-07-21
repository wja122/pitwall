package main

import (
	"encoding/json"
	"image/color"
	"log"
	"os"
	"time"
)

type splashConfig struct {
	GpioSlowdown int `json:"gpio_slowdown"`
	Brightness   int `json:"brightness"`
}

func loadConfig() splashConfig {
	cfg := splashConfig{GpioSlowdown: 6, Brightness: 64}
	data, err := os.ReadFile("/home/pitwall/pitwall/config.json")
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.GpioSlowdown == 0 {
		cfg.GpioSlowdown = 6
	}
	if cfg.Brightness == 0 {
		cfg.Brightness = 64
	}
	return cfg
}

func main() {
	launched := time.Now()
	cfg := loadConfig()

	m, err := NewMatrix(MatrixConfig{
		Rows:                   64,
		Cols:                   64,
		ChainLength:            3,
		Parallel:               2,
		Brightness:             cfg.Brightness,
		HardwareMapping:        "regular",
		PixelMapperConfig:      "Rotate:90",
		GpioSlowdown:           cfg.GpioSlowdown,
		DisableHardwarePulsing: true,
	})
	if err != nil {
		log.Fatalf("matrix init: %v", err)
	}
	defer m.Close()

	// done is closed when pitwall-start signals /handoff.
	done := make(chan struct{})
	go startServer(done, launched)

	RunAnimation(m, done, launched)

	// Clear display before handing off to the main app.
	for y := 0; y < displayH; y++ {
		for x := 0; x < displayW; x++ {
			m.Set(x, y, color.Black)
		}
	}
	_ = m.Render()
}
