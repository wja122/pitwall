package main

import (
	"context"
	"encoding/json"
	"image/color"
	"log"
	"os"
	"os/signal"
	"syscall"
)

type splashConfig struct {
	GpioSlowdown int `json:"gpio_slowdown"`
	Brightness   int `json:"brightness"`
}

func loadConfig() splashConfig {
	cfg := splashConfig{GpioSlowdown: 4, Brightness: 64}
	data, err := os.ReadFile("/etc/pitwall/config.json")
	if err != nil {
		data, err = os.ReadFile("/opt/pitwall/config.example.json")
	}
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.GpioSlowdown == 0 {
		cfg.GpioSlowdown = 4
	}
	if cfg.Brightness == 0 {
		cfg.Brightness = 64
	}
	return cfg
}

func main() {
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

	// This screen is deliberately rendered once. It is the first user-visible
	// process after systemd has loaded GPIO modules; networking and BlueZ are
	// not dependencies. The panel's hardware refresh keeps it visible without
	// an animation loop or an HTTP control server.
	RenderBootScreen(m)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	// Clear display before handing off to the main app.
	for y := 0; y < displayH; y++ {
		for x := 0; x < displayW; x++ {
			m.Set(x, y, color.Black)
		}
	}
	_ = m.Render()
}
