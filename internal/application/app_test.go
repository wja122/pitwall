package application

import (
	"context"
	"encoding/json"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pitwall/internal/config"
	"pitwall/internal/modules"
)

type output struct{ *image.RGBA }

func (*output) Render() error     { return nil }
func (*output) Close()            {}
func (*output) SetBrightness(int) {}

type worker struct {
	active  *atomic.Int32
	overlap *atomic.Bool
	cancel  context.CancelFunc
	done    chan struct{}
}

func (m *worker) Start(ctx context.Context) {
	ctx, m.cancel = context.WithCancel(ctx)
	m.done = make(chan struct{})
	if m.active.Add(1) != 1 {
		m.overlap.Store(true)
	}
	go func() { <-ctx.Done(); m.active.Add(-1); close(m.done) }()
}
func (m *worker) Stop()                      { m.cancel(); <-m.done }
func (*worker) Render(draw.Image, time.Time) {}
func (*worker) Config() map[string]any       { return map[string]any{} }
func (*worker) Status() map[string]any       { return map[string]any{} }
func (*worker) FPS() int                     { return 1 }

func TestRepeatedActivationAndReconfigurationStopsPreviousWorkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	_ = os.WriteFile(path, []byte(`{"active_module":"clock"}`), 0600)
	store, _ := config.Open(path, "")
	var active atomic.Int32
	var overlap atomic.Bool
	r := modules.NewRegistry(modules.Spec{Name: "clock", New: func(json.RawMessage) (modules.Module, error) { return &worker{active: &active, overlap: &overlap}, nil }})
	a, err := New(context.Background(), &output{image.NewRGBA(image.Rect(0, 0, 128, 192))}, store, r)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 10; n++ {
				if err := a.Activate("clock"); err != nil {
					t.Error(err)
				}
				if err := a.Configure("clock", map[string]json.RawMessage{"fps": json.RawMessage("1")}); err != nil {
					t.Error(err)
				}
				_, m := a.Active()
				_ = m.Status()
				a.Render(image.NewRGBA(image.Rect(0, 0, 128, 192)), time.Now())
			}
		}()
	}
	wg.Wait()
	a.Close()
	if overlap.Load() || active.Load() != 0 {
		t.Fatal("workers overlapped or leaked")
	}
	if err := a.Activate("clock"); err != ErrClosed {
		t.Fatal("closed app restarted a worker")
	}
}
