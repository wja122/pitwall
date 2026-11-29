package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pitwall/internal/application"
	"pitwall/internal/config"
	"pitwall/internal/controlble"
	"pitwall/internal/display"
	"pitwall/internal/modules/catalog"
	"pitwall/internal/preview"
	"pitwall/internal/version"
	"pitwall/internal/web"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	path := flag.String("config", "config.json", "configuration file")
	fallback := flag.String("config-fallback", "config.example.json", "fallback if config is missing")
	addr := flag.String("listen", "127.0.0.1:7476", "HTTP address")
	diagnostic := flag.Bool("diagnostic", false, "show the phase 1 diagnostic instead of the clock dashboard")
	noBLE := flag.Bool("no-ble", false, "disable the paired Bluetooth LE control service")
	showVersion := flag.Bool("version", false, "print the Pitwall version and exit")
	fps := flag.Int("fps", 25, "diagnostic render FPS (1..120)")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Version)
		return nil
	}
	store, err := config.Open(*path, *fallback)
	if err != nil {
		return err
	}
	cfg := store.Snapshot().Config()
	if *fps < 1 || *fps > 120 {
		return fmt.Errorf("fps must be 1..120")
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	brightness := cfg.Brightness
	if brightness == 0 {
		brightness = 1
	}
	m, err := display.NewMatrix(display.MatrixConfig{Rows: 64, Cols: 64, ChainLength: 3, Parallel: 2, Brightness: brightness, HardwareMapping: "regular", PixelMapperConfig: "Rotate:90", GpioSlowdown: cfg.GPIOSlowdown, DisableHardwarePulsing: true})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var d *display.Driver
	var handler http.Handler
	if *diagnostic {
		d, err = display.NewDriver(m, cfg.Brightness, *fps, display.Diagnostic)
		if err == nil {
			handler = preview.Handler(d)
		}
	} else {
		var app *application.App
		app, err = application.New(ctx, m, store, catalog.New())
		if err == nil {
			defer app.Close()
			d = app.Driver
			handler, err = web.Handler(app, display.IsStub)
			if err == nil && !*noBLE {
				if ble, bleErr := controlble.Start(app); bleErr != nil {
					log.Printf("Bluetooth LE control unavailable: %v", bleErr)
				} else {
					defer ble.Close()
					log.Printf("Bluetooth LE control advertising %s", controlble.ServiceUUID)
				}
			}
			if name, _ := app.Active(); name != cfg.ActiveModule {
				log.Printf("configured module %q is not ported; running %s without changing saved selection", cfg.ActiveModule, name)
			}
		}
	}
	if err != nil {
		m.Close()
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	serverErr := make(chan error, 1)
	go func() { err := server.Serve(listener); serverErr <- err; stop() }()
	log.Printf("Pitwall Go: http://%s", listener.Addr())
	err = d.Run(ctx)
	stop()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if e := server.Shutdown(shutdown); e != nil {
		_ = server.Close()
		if err == nil {
			err = e
		}
	}
	if e := <-serverErr; err == nil && !errors.Is(e, http.ErrServerClosed) {
		err = e
	}
	return err
}
