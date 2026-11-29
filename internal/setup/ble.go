package setup

import (
	"encoding/json"
	"fmt"
	"strings"

	"pitwall/internal/blepair"
	"pitwall/internal/wifiscan"

	"github.com/godbus/dbus/v5"
)

// These UUIDs are stable API surface. The credentials characteristic accepts
// UTF-8 JSON: {"ssid":"network","password":"secret"}. The status
// characteristic returns a small UTF-8 JSON document and is safe to read.
const (
	BLEServiceUUID     = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a001"
	BLECredentialsUUID = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a002"
	BLEStatusUUID      = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a003"
	BLENetworksUUID    = "7a50d6d0-2d0d-4a10-a280-9afdb0f4a004"
	bleRoot            = dbus.ObjectPath("/com/pitwall/setup")
	bleServicePath     = dbus.ObjectPath("/com/pitwall/setup/service0")
	bleCredentialsPath = dbus.ObjectPath("/com/pitwall/setup/service0/char0")
	bleStatusPath      = dbus.ObjectPath("/com/pitwall/setup/service0/char1")
	bleNetworksPath    = dbus.ObjectPath("/com/pitwall/setup/service0/char2")
	bleAdvertisement   = dbus.ObjectPath("/com/pitwall/setup/advertisement0")
)

type CredentialPayload struct {
	SSID     string `json:"ssid"`
	Password string `json:"password"`
}
type BLE struct {
	conn      *dbus.Conn
	submit    func(string, string) error
	status    func() Status
	onConnect func()
	networks  func() ([]wifiscan.AccessPoint, error)
	pairing   *blepair.Registration
}
type objectManager struct{ ble *BLE }
type properties struct {
	values map[string]map[string]dbus.Variant
}
type credentialsCharacteristic struct{ ble *BLE }
type statusCharacteristic struct{ ble *BLE }
type networksCharacteristic struct{ ble *BLE }
type advertisement struct{ localName string }

func StartBLE(localName string, submit func(string, string) error, status func() Status, onConnect func(), networks func() ([]wifiscan.AccessPoint, error)) (*BLE, error) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return nil, fmt.Errorf("connect to system D-Bus: %w", err)
	}
	b := &BLE{conn: conn, submit: submit, status: status, onConnect: onConnect, networks: networks}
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
	managed := map[dbus.ObjectPath]map[string]map[string]dbus.Variant{
		bleServicePath:     {"org.bluez.GattService1": {"UUID": dbus.MakeVariant(BLEServiceUUID), "Primary": dbus.MakeVariant(true), "Includes": dbus.MakeVariant([]dbus.ObjectPath{})}},
		bleCredentialsPath: {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(BLECredentialsUUID), "Service": dbus.MakeVariant(bleServicePath), "Flags": dbus.MakeVariant([]string{"write", "write-without-response", "encrypt-write"})}},
		bleStatusPath:      {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(BLEStatusUUID), "Service": dbus.MakeVariant(bleServicePath), "Flags": dbus.MakeVariant([]string{"read", "encrypt-read"})}},
		bleNetworksPath:    {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(BLENetworksUUID), "Service": dbus.MakeVariant(bleServicePath), "Flags": dbus.MakeVariant([]string{"read", "encrypt-read"})}},
	}
	if err := conn.Export(&objectManager{b}, bleRoot, "org.freedesktop.DBus.ObjectManager"); err != nil {
		return nil, err
	}
	if err := conn.Export(&properties{managed[bleServicePath]}, bleServicePath, "org.freedesktop.DBus.Properties"); err != nil {
		return nil, err
	}
	if err := conn.Export(&properties{managed[bleCredentialsPath]}, bleCredentialsPath, "org.freedesktop.DBus.Properties"); err != nil {
		return nil, err
	}
	if err := conn.Export(&properties{managed[bleStatusPath]}, bleStatusPath, "org.freedesktop.DBus.Properties"); err != nil {
		return nil, err
	}
	if err := conn.Export(&properties{managed[bleNetworksPath]}, bleNetworksPath, "org.freedesktop.DBus.Properties"); err != nil {
		return nil, err
	}
	if err := conn.Export(&credentialsCharacteristic{b}, bleCredentialsPath, "org.bluez.GattCharacteristic1"); err != nil {
		return nil, err
	}
	if err := conn.Export(&statusCharacteristic{b}, bleStatusPath, "org.bluez.GattCharacteristic1"); err != nil {
		return nil, err
	}
	if err := conn.Export(&networksCharacteristic{b}, bleNetworksPath, "org.bluez.GattCharacteristic1"); err != nil {
		return nil, err
	}
	if err := conn.Export(&advertisement{localName}, bleAdvertisement, "org.bluez.LEAdvertisement1"); err != nil {
		return nil, err
	}
	if err := conn.Export(&properties{map[string]map[string]dbus.Variant{"org.bluez.LEAdvertisement1": {"Type": dbus.MakeVariant("peripheral"), "ServiceUUIDs": dbus.MakeVariant([]string{BLEServiceUUID}), "LocalName": dbus.MakeVariant(localName), "Discoverable": dbus.MakeVariant(true)}}}, bleAdvertisement, "org.freedesktop.DBus.Properties"); err != nil {
		return nil, err
	}
	adapter := conn.Object("org.bluez", "/org/bluez/hci0")
	if call := adapter.Call("org.bluez.GattManager1.RegisterApplication", 0, bleRoot, map[string]dbus.Variant{}); call.Err != nil {
		return nil, fmt.Errorf("register BLE GATT application: %w", call.Err)
	}
	if call := adapter.Call("org.bluez.LEAdvertisingManager1.RegisterAdvertisement", 0, bleAdvertisement, map[string]dbus.Variant{}); call.Err != nil {
		return nil, fmt.Errorf("register BLE advertisement: %w", call.Err)
	}
	return b, nil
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
		connected, ok := changed["Connected"]
		if !ok {
			continue
		}
		value, ok := connected.Value().(bool)
		if ok && value && b.onConnect != nil {
			b.onConnect()
		}
	}
}

func (b *BLE) Close() {
	if b == nil || b.conn == nil {
		return
	}
	adapter := b.conn.Object("org.bluez", "/org/bluez/hci0")
	_ = adapter.Call("org.bluez.LEAdvertisingManager1.UnregisterAdvertisement", 0, bleAdvertisement).Err
	_ = adapter.Call("org.bluez.GattManager1.UnregisterApplication", 0, bleRoot).Err
	b.pairing.Close()
	b.conn.Close()
}
func (o *objectManager) GetManagedObjects() (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, *dbus.Error) {
	return map[dbus.ObjectPath]map[string]map[string]dbus.Variant{
		bleServicePath:     {"org.bluez.GattService1": {"UUID": dbus.MakeVariant(BLEServiceUUID), "Primary": dbus.MakeVariant(true), "Includes": dbus.MakeVariant([]dbus.ObjectPath{})}},
		bleCredentialsPath: {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(BLECredentialsUUID), "Service": dbus.MakeVariant(bleServicePath), "Flags": dbus.MakeVariant([]string{"write", "write-without-response", "encrypt-write"})}},
		bleStatusPath:      {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(BLEStatusUUID), "Service": dbus.MakeVariant(bleServicePath), "Flags": dbus.MakeVariant([]string{"read", "encrypt-read"})}},
		bleNetworksPath:    {"org.bluez.GattCharacteristic1": {"UUID": dbus.MakeVariant(BLENetworksUUID), "Service": dbus.MakeVariant(bleServicePath), "Flags": dbus.MakeVariant([]string{"read", "encrypt-read"})}},
	}, nil
}
func (p *properties) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if v, ok := p.values[iface][name]; ok {
		return v, nil
	}
	return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"unknown property"})
}
func (p *properties) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	if v, ok := p.values[iface]; ok {
		return v, nil
	}
	return nil, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"unknown interface"})
}
func (p *properties) Set(_, _ string, _ dbus.Variant) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", nil)
}
func (c *credentialsCharacteristic) WriteValue(value []byte, _ map[string]dbus.Variant) *dbus.Error {
	var payload CredentialPayload
	if err := json.Unmarshal(value, &payload); err != nil || strings.TrimSpace(payload.SSID) == "" {
		return dbus.NewError("org.bluez.Error.InvalidValueLength", []any{"expected JSON credentials payload"})
	}
	if err := c.ble.submit(payload.SSID, payload.Password); err != nil {
		return dbus.NewError("org.bluez.Error.Failed", []any{err.Error()})
	}
	return nil
}
func (c *statusCharacteristic) ReadValue(_ map[string]dbus.Variant) ([]byte, *dbus.Error) {
	data, _ := json.Marshal(c.ble.status())
	return data, nil
}
func (c *statusCharacteristic) StartNotify() *dbus.Error { return nil }
func (c *statusCharacteristic) StopNotify() *dbus.Error  { return nil }
func (c *networksCharacteristic) ReadValue(_ map[string]dbus.Variant) ([]byte, *dbus.Error) {
	if c.ble.networks == nil {
		return nil, dbus.NewError("org.bluez.Error.Failed", []any{"Wi-Fi scan unavailable"})
	}
	networks, err := c.ble.networks()
	if err != nil {
		return nil, dbus.NewError("org.bluez.Error.Failed", []any{"Wi-Fi scan failed"})
	}
	data, err := json.Marshal(networks)
	if err != nil {
		return nil, dbus.NewError("org.bluez.Error.Failed", []any{"could not encode Wi-Fi scan"})
	}
	return data, nil
}
func (*networksCharacteristic) StartNotify() *dbus.Error { return nil }
func (*networksCharacteristic) StopNotify() *dbus.Error  { return nil }
func (a *advertisement) Release() *dbus.Error            { return nil }
