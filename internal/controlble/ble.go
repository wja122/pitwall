// Package controlble exposes the normal Pitwall controls over a small,
// paired Bluetooth LE GATT service. It is intentionally not an HTTP proxy.
package controlble

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"

	"pitwall/internal/application"
	"pitwall/internal/blepair"
	"pitwall/internal/systemstats"

	"github.com/godbus/dbus/v5"
)

// Stable BLE API UUIDs. Both characteristics require an encrypted link, so a
// phone must pair with Pitwall before it can read state or change the display.
const (
	ServiceUUID      = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a101"
	CommandUUID      = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a102"
	StatusUUID       = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a103"
	SystemStatusUUID = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a104"

	rootPath         = dbus.ObjectPath("/com/pitwall/control")
	servicePath      = dbus.ObjectPath("/com/pitwall/control/service0")
	commandPath      = dbus.ObjectPath("/com/pitwall/control/service0/char0")
	statusPath       = dbus.ObjectPath("/com/pitwall/control/service0/char1")
	systemStatusPath = dbus.ObjectPath("/com/pitwall/control/service0/char2")
	advertPath       = dbus.ObjectPath("/com/pitwall/control/advertisement0")
)

// Status is intentionally compact enough for a BLE characteristic read and
// excludes configuration secrets and network details.
type Status struct {
	Module     string `json:"module"`
	Brightness int    `json:"brightness"`
	Power      bool   `json:"power"`
}

type target interface {
	Status() Status
	Brightness(int) error
	Power(bool)
	Activate(string) error
	Configure(string, map[string]json.RawMessage) error
}

type appTarget struct{ app *application.App }

func (a appTarget) Status() Status {
	name, _ := a.app.Active()
	state := a.app.Driver.State()
	return Status{Module: name, Brightness: state.Brightness, Power: state.Power}
}
func (a appTarget) Brightness(value int) error { return a.app.Brightness(value) }
func (a appTarget) Power(on bool)              { a.app.Driver.SetPower(on) }
func (a appTarget) Activate(name string) error { return a.app.Activate(name) }
func (a appTarget) Configure(name string, patch map[string]json.RawMessage) error {
	return a.app.Configure(name, patch)
}

type command struct {
	Command    string                     `json:"command"`
	Brightness *int                       `json:"brightness"`
	On         *bool                      `json:"on"`
	Module     string                     `json:"module"`
	Patch      map[string]json.RawMessage `json:"patch"`
}

func apply(t target, value []byte) error {
	if len(value) == 0 || len(value) > 4096 {
		return fmt.Errorf("command must be a JSON object up to 4096 bytes")
	}
	var c command
	if err := json.Unmarshal(value, &c); err != nil {
		return fmt.Errorf("invalid command JSON")
	}
	switch c.Command {
	case "brightness":
		if c.Brightness == nil {
			return fmt.Errorf("brightness is required")
		}
		return t.Brightness(*c.Brightness)
	case "power":
		if c.On == nil {
			return fmt.Errorf("on is required")
		}
		t.Power(*c.On)
		return nil
	case "activate":
		if strings.TrimSpace(c.Module) == "" {
			return fmt.Errorf("module is required")
		}
		return t.Activate(c.Module)
	case "configure":
		if strings.TrimSpace(c.Module) == "" || len(c.Patch) == 0 {
			return fmt.Errorf("module and patch are required")
		}
		return t.Configure(c.Module, c.Patch)
	default:
		return fmt.Errorf("unsupported command")
	}
}

type BLE struct {
	conn               *dbus.Conn
	control            target
	pairing            *blepair.Registration
	ctx                context.Context
	cancel             context.CancelFunc
	notifyMu           sync.Mutex
	statusNotifyCancel context.CancelFunc
	statusNotifyID     uint64
	notifyWG           sync.WaitGroup
}
type objectManager struct{ ble *BLE }
type properties struct {
	values map[string]map[string]dbus.Variant
}
type commandCharacteristic struct{ ble *BLE }
type statusCharacteristic struct{ ble *BLE }
type systemStatusCharacteristic struct{ ble *BLE }
type advertisement struct{}

// Start registers the Pitwall control service on the built-in hci0 adapter.
// An unavailable controller is non-fatal to the dashboard; callers should log
// the returned error and retain normal web control.
func Start(app *application.App) (*BLE, error) {
	if app == nil {
		return nil, fmt.Errorf("Pitwall application is required")
	}
	// Raspberry Pi OS can retain a software Bluetooth block across boots. Do
	// not fail a working controller just because rfkill is unavailable.
	_ = exec.Command("rfkill", "unblock", "bluetooth").Run()
	conn, err := dbus.SystemBus()
	if err != nil {
		return nil, fmt.Errorf("connect to system D-Bus: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &BLE{conn: conn, control: appTarget{app: app}, ctx: ctx, cancel: cancel}
	pairing, err := blepair.Register(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	b.pairing = pairing
	if err := conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus.Properties"), dbus.WithMatchMember("PropertiesChanged")); err != nil {
		pairing.Close()
		conn.Close()
		return nil, fmt.Errorf("watch BLE device state: %w", err)
	}
	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	go b.watchConnections(signals)
	managed := b.managed()
	for path, values := range managed {
		if err := conn.Export(&properties{values}, path, "org.freedesktop.DBus.Properties"); err != nil {
			conn.Close()
			return nil, err
		}
	}
	if err := conn.Export(&objectManager{b}, rootPath, "org.freedesktop.DBus.ObjectManager"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Export(&commandCharacteristic{b}, commandPath, "org.bluez.GattCharacteristic1"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Export(&statusCharacteristic{b}, statusPath, "org.bluez.GattCharacteristic1"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Export(&systemStatusCharacteristic{b}, systemStatusPath, "org.bluez.GattCharacteristic1"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Export(&advertisement{}, advertPath, "org.bluez.LEAdvertisement1"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Export(&properties{map[string]map[string]dbus.Variant{"org.bluez.LEAdvertisement1": {
		"Type": dbus.MakeVariant("peripheral"), "ServiceUUIDs": dbus.MakeVariant([]string{ServiceUUID}), "LocalName": dbus.MakeVariant("PITWALL"), "Discoverable": dbus.MakeVariant(true),
	}}}, advertPath, "org.freedesktop.DBus.Properties"); err != nil {
		conn.Close()
		return nil, err
	}
	adapter := conn.Object("org.bluez", "/org/bluez/hci0")
	if call := adapter.Call("org.bluez.GattManager1.RegisterApplication", 0, rootPath, map[string]dbus.Variant{}); call.Err != nil {
		conn.Close()
		return nil, fmt.Errorf("register BLE GATT application: %w", call.Err)
	}
	if call := adapter.Call("org.bluez.LEAdvertisingManager1.RegisterAdvertisement", 0, advertPath, map[string]dbus.Variant{}); call.Err != nil {
		_ = adapter.Call("org.bluez.GattManager1.UnregisterApplication", 0, rootPath).Err
		conn.Close()
		return nil, fmt.Errorf("register BLE advertisement: %w", call.Err)
	}
	return b, nil
}

func (b *BLE) managed() map[dbus.ObjectPath]map[string]map[string]dbus.Variant {
	return map[dbus.ObjectPath]map[string]map[string]dbus.Variant{
		servicePath:      {"org.bluez.GattService1": {"UUID": dbus.MakeVariant(ServiceUUID), "Primary": dbus.MakeVariant(true), "Includes": dbus.MakeVariant([]dbus.ObjectPath{})}},
		commandPath:      {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(CommandUUID), "Service": dbus.MakeVariant(servicePath), "Flags": dbus.MakeVariant([]string{"write", "write-without-response", "encrypt-write"})}},
		statusPath:       {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(StatusUUID), "Service": dbus.MakeVariant(servicePath), "Flags": dbus.MakeVariant([]string{"read", "encrypt-read"})}},
		systemStatusPath: {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(SystemStatusUUID), "Service": dbus.MakeVariant(servicePath), "Flags": dbus.MakeVariant([]string{"read", "notify", "encrypt-read"})}},
	}
}

func (b *BLE) Close() {
	if b == nil || b.conn == nil {
		return
	}
	if b.cancel != nil {
		b.cancel()
	}
	b.stopSystemStatusNotify()
	b.notifyWG.Wait()
	adapter := b.conn.Object("org.bluez", "/org/bluez/hci0")
	_ = adapter.Call("org.bluez.LEAdvertisingManager1.UnregisterAdvertisement", 0, advertPath).Err
	_ = adapter.Call("org.bluez.GattManager1.UnregisterApplication", 0, rootPath).Err
	b.pairing.Close()
	b.conn.Close()
}
func (b *BLE) watchConnections(signals <-chan *dbus.Signal) {
	for signal := range signals {
		if signal == nil || len(signal.Body) < 2 {
			continue
		}
		iface, ok := signal.Body[0].(string)
		if !ok || iface != "org.bluez.Device1" {
			continue
		}
		changed, ok := signal.Body[1].(map[string]dbus.Variant)
		if !ok {
			continue
		}
		if connected, ok := changed["Connected"]; ok {
			if value, ok := connected.Value().(bool); ok {
				log.Printf("Bluetooth LE device connected=%t", value)
			}
		}
	}
}
func (o *objectManager) GetManagedObjects() (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, *dbus.Error) {
	return o.ble.managed(), nil
}
func (p *properties) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if values, ok := p.values[iface]; ok {
		if value, ok := values[name]; ok {
			return value, nil
		}
	}
	return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"unknown property"})
}
func (p *properties) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	if values, ok := p.values[iface]; ok {
		return values, nil
	}
	return nil, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"unknown interface"})
}
func (*properties) Set(_, _ string, _ dbus.Variant) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", nil)
}
func (c *commandCharacteristic) WriteValue(value []byte, _ map[string]dbus.Variant) *dbus.Error {
	var command command
	_ = json.Unmarshal(value, &command)
	if err := apply(c.ble.control, value); err != nil {
		log.Printf("Bluetooth LE command rejected: %v", err)
		return dbus.NewError("org.bluez.Error.Failed", []any{err.Error()})
	}
	if command.Module != "" {
		log.Printf("Bluetooth LE command accepted: %s module=%q", command.Command, command.Module)
	} else {
		log.Printf("Bluetooth LE command accepted: %s", command.Command)
	}
	return nil
}
func (c *statusCharacteristic) ReadValue(_ map[string]dbus.Variant) ([]byte, *dbus.Error) {
	data, err := json.Marshal(c.ble.control.Status())
	if err != nil {
		return nil, dbus.NewError("org.bluez.Error.Failed", []any{"could not encode status"})
	}
	return data, nil
}
func (*statusCharacteristic) StartNotify() *dbus.Error { return nil }
func (*statusCharacteristic) StopNotify() *dbus.Error  { return nil }
func (c *systemStatusCharacteristic) ReadValue(_ map[string]dbus.Variant) ([]byte, *dbus.Error) {
	data, err := c.ble.systemStatusValue()
	if err != nil {
		return nil, dbus.NewError("org.bluez.Error.Failed", []any{"could not encode system status"})
	}
	return data, nil
}

func (b *BLE) systemStatusValue() ([]byte, error) {
	status := b.control.Status()
	snapshot := systemstats.Snapshot()
	snapshot["module"] = status.Module
	snapshot["brightness"] = status.Brightness
	snapshot["power"] = status.Power
	return json.Marshal(snapshot)
}

// StartNotify is invoked by BlueZ when the first connected central subscribes
// to the a104 characteristic. Advertising can only name the a101 service;
// characteristic values are delivered after GATT discovery and subscription.
func (c *systemStatusCharacteristic) StartNotify() *dbus.Error {
	return c.ble.startSystemStatusNotify()
}
func (c *systemStatusCharacteristic) StopNotify() *dbus.Error {
	c.ble.stopSystemStatusNotify()
	return nil
}

func (b *BLE) startSystemStatusNotify() *dbus.Error {
	if b == nil || b.conn == nil || b.control == nil {
		return dbus.NewError("org.bluez.Error.Failed", []any{"BLE control service is unavailable"})
	}
	b.notifyMu.Lock()
	defer b.notifyMu.Unlock()
	if b.statusNotifyCancel != nil {
		return nil
	}
	b.statusNotifyID++
	id := b.statusNotifyID
	parent := b.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	b.statusNotifyCancel = cancel
	b.notifyWG.Add(1)
	go func() {
		defer b.notifyWG.Done()
		defer func() {
			b.notifyMu.Lock()
			if b.statusNotifyID == id {
				b.statusNotifyCancel = nil
			}
			b.notifyMu.Unlock()
		}()

		// Send the first snapshot without making the client wait for a timer.
		b.emitSystemStatus()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				b.emitSystemStatus()
			}
		}
	}()
	return nil
}

func (b *BLE) stopSystemStatusNotify() {
	if b == nil {
		return
	}
	b.notifyMu.Lock()
	cancel := b.statusNotifyCancel
	b.statusNotifyCancel = nil
	b.statusNotifyID++
	b.notifyMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (b *BLE) emitSystemStatus() {
	data, err := b.systemStatusValue()
	if err != nil {
		log.Printf("Bluetooth LE system-status encode failed: %v", err)
		return
	}
	if err := b.conn.Emit(systemStatusPath, "org.freedesktop.DBus.Properties.PropertiesChanged", "org.bluez.GattCharacteristic1", map[string]dbus.Variant{"Value": dbus.MakeVariant(data)}, []string{}); err != nil {
		log.Printf("Bluetooth LE system-status notification failed: %v", err)
	}
}
func (*advertisement) Release() *dbus.Error { return nil }
