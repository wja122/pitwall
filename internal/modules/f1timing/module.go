package f1timing

import (
	"fmt"
	"image/draw"
	"sync"

	"pitwall/internal/display"
	"pitwall/internal/modules"
)

func init() {
	modules.Register("f1_timing", "Live F1 timing tower (requires F1MV)", 25, nil, func(cfg map[string]any) modules.Module {
		return newModule(cfg)
	})
}

// Module is the live F1 timing tower module, sourced from F1 MultiViewer.
type Module struct {
	mu       sync.Mutex
	host     string
	port     int
	client   *Client
	renderer *Renderer
	active   bool
}

func newModule(cfg map[string]any) *Module {
	host := "localhost"
	if v, ok := cfg["host"].(string); ok && v != "" {
		host = v
	}
	port := 10101
	if v, ok := cfg["port"]; ok {
		port = numAsInt(v, port)
	}
	return &Module{
		host:     host,
		port:     port,
		client:   NewClient(host, port),
		renderer: NewRenderer(),
	}
}

func (m *Module) Name() string        { return "f1_timing" }
func (m *Module) Description() string { return "Live F1 timing tower (requires F1MV)" }
func (m *Module) DefaultFPS() int     { return 25 }

func (m *Module) Start() {
	m.mu.Lock()
	m.active = true
	client := m.client
	m.mu.Unlock()
	client.Start()
}

func (m *Module) Stop() {
	m.mu.Lock()
	m.active = false
	client := m.client
	m.mu.Unlock()
	client.Stop()
}

func (m *Module) Render(img draw.Image) {
	m.mu.Lock()
	client := m.client
	renderer := m.renderer
	m.mu.Unlock()

	state, errMsg := client.GetState()
	if state == nil {
		display.ClearCanvas(img)
		msg := errMsg
		if msg == "" {
			msg = "WAITING FOR F1MV..."
		}
		if len(msg) > 24 {
			msg = msg[:24]
		}
		display.DrawF35Centered(img, display.Width/2, 92, 1, msg, rgba(60, 60, 60))
		return
	}
	renderer.Render(img, state)
}

func (m *Module) GetConfig() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string]any{"host": m.host, "port": m.port}
}

func (m *Module) SetConfig(cfg map[string]any) {
	m.mu.Lock()
	changed := false
	if v, ok := cfg["host"].(string); ok && v != m.host {
		m.host = v
		changed = true
	}
	if v, ok := cfg["port"]; ok {
		if p := numAsInt(v, m.port); p != m.port {
			m.port = p
			changed = true
		}
	}
	var oldClient, newClient *Client
	active := m.active
	if changed {
		oldClient = m.client
		m.client = NewClient(m.host, m.port)
		newClient = m.client
	}
	m.mu.Unlock()

	if changed {
		oldClient.Stop()
		if active {
			newClient.Start()
		}
	}
}

func (m *Module) GetStatus() map[string]any {
	m.mu.Lock()
	client := m.client
	m.mu.Unlock()

	state, errMsg := client.GetState()
	status := map[string]any{
		"connected": state != nil,
		"error":     nil,
		"session":   nil,
		"circuit":   nil,
		"lap":       nil,
	}
	if errMsg != "" {
		status["error"] = errMsg
	}
	if state != nil {
		status["session"] = state.SessionName
		status["circuit"] = state.Circuit
		status["lap"] = fmt.Sprintf("%d/%d", state.CurrentLap, state.TotalLaps)
	}
	return status
}

func (m *Module) SetupFields() []modules.FieldDescriptor { return nil }
