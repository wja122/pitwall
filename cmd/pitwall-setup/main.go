// pitwall-setup is the first-boot executable. It deliberately contains no
// dashboard/module imports: systemd can start it as soon as Wi-Fi and BlueZ
// exist, before the regular Pitwall service becomes eligible to run.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pitwall/internal/config"
	"pitwall/internal/display"
	"pitwall/internal/setup"
	"pitwall/internal/wifiscan"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	configPath := flag.String("config", "config.json", "configuration file")
	fallback := flag.String("config-fallback", "config.example.json", "fallback configuration file")
	addr := flag.String("listen", ":80", "captive-portal HTTP address")
	iface := flag.String("interface", "wlan0", "Wi-Fi interface")
	hotspot := flag.String("hotspot", "PITWALL-SETUP", "temporary hotspot SSID")
	password := flag.String("hotspot-password", "", "temporary WPA2 password; generated when omitted")
	noBLE := flag.Bool("no-ble", false, "disable the BLE credentials service")
	noHandoff := flag.Bool("no-handoff", false, "keep setup running after a successful connection")
	preview := flag.Bool("preview", false, "serve the browser UX demo without hardware or network changes")
	flag.Parse()
	if *preview {
		return runPreview(*addr)
	}

	store, err := config.Open(*configPath, *fallback)
	if err != nil {
		return err
	}
	cfg := store.Snapshot().Config()
	if cfg.ProvisioningComplete {
		log.Print("Pitwall is already provisioned; setup service exits.")
		return nil
	}
	if *password == "" {
		*password, err = setup.RandomHotspotPassword()
		if err != nil {
			return err
		}
	}
	if len(*password) < 8 {
		return fmt.Errorf("hotspot password must be at least 8 characters")
	}

	renderer, err := setup.NewSetupRenderer(setup.WifiPayload(*hotspot, *password))
	if err != nil {
		return err
	}
	matrix, err := display.NewMatrix(display.MatrixConfig{Rows: 64, Cols: 64, ChainLength: 3, Parallel: 2, Brightness: cfg.Brightness, HardwareMapping: "regular", PixelMapperConfig: "Rotate:90", GpioSlowdown: cfg.GPIOSlowdown, DisableHardwarePulsing: true})
	if err != nil {
		return err
	}
	driver, err := display.NewDriver(matrix, cfg.Brightness, 60, renderer.Render)
	if err != nil {
		matrix.Close()
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := setup.UnblockRadio(ctx, "bluetooth"); err != nil {
		log.Printf("could not unblock Bluetooth radio: %v", err)
	}
	displayErr := make(chan error, 1)
	go func() { displayErr <- driver.Run(ctx) }()

	controller := setup.NewController(ctx, store, renderer, *iface, *noHandoff)
	// Cache nearby networks before Start takes wlan0 away from NetworkManager
	// to operate the temporary hotspot.
	controller.PrimeNetworks()
	nearby, nearbyErr := wifiscan.Scan(*iface)
	if nearbyErr != nil {
		log.Printf("initial BLE Wi-Fi scan unavailable; picker will report the error: %v", nearbyErr)
	}
	if err := controller.Start(*hotspot, *password); err != nil {
		cancel()
		<-displayErr
		return fmt.Errorf("start setup hotspot: %w", err)
	}
	defer controller.Stop()
	log.Printf("setup mode ready: Wi-Fi %q, portal http://%s, QR payload active", *hotspot, setup.Gateway)
	var ble *setup.BLE
	if !*noBLE {
		ble, err = setup.StartBLE(*hotspot, func(ssid, password string) error { return controller.Submit(ssid, password, "ble") }, controller.Status, controller.BLEConnected, func() ([]wifiscan.AccessPoint, error) {
			if nearbyErr != nil {
				return nil, nearbyErr
			}
			return nearby, nil
		})
		if err != nil {
			log.Printf("BLE setup unavailable: %v", err)
		} else {
			defer ble.Close()
			log.Printf("BLE setup advertising %s", setup.BLEServiceUUID)
		}
	}
	server := &http.Server{Addr: *addr, Handler: setup.Handler(controller), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()
	select {
	case err := <-displayErr:
		if err != nil {
			return err
		}
		return nil
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-controller.Done():
	case <-ctx.Done():
	}
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	_ = server.Shutdown(shutdown)
	cancel()
	return <-displayErr
}

func runPreview(addr string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	server := &http.Server{Addr: addr, Handler: setup.Handler(setup.NewPreviewController()), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("Pitwall setup UX preview: http://%s", addr)
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
