// Package blepair supplies the headless BlueZ pairing agent used by Pitwall's
// encrypted GATT services.
package blepair

import (
	"fmt"

	"github.com/godbus/dbus/v5"
)

const agentPath = dbus.ObjectPath("/com/pitwall/pairing/agent0")

// Registration owns an Agent1 registration on a system-bus connection.
type Registration struct {
	conn *dbus.Conn
}

// Register makes Pitwall the default NoInputNoOutput agent. This permits an
// incoming phone to complete Bluetooth LE Just Works pairing, which is needed
// before BlueZ will allow access to characteristics marked encrypt-read or
// encrypt-write. Pitwall has no keyboard or display suitable for a PIN.
func Register(conn *dbus.Conn) (*Registration, error) {
	if conn == nil {
		return nil, fmt.Errorf("system D-Bus connection is required")
	}
	if err := conn.Export(&agent{}, agentPath, "org.bluez.Agent1"); err != nil {
		return nil, fmt.Errorf("export BLE pairing agent: %w", err)
	}
	manager := conn.Object("org.bluez", "/org/bluez")
	if call := manager.Call("org.bluez.AgentManager1.RegisterAgent", 0, agentPath, "NoInputNoOutput"); call.Err != nil {
		_ = conn.Export(nil, agentPath, "org.bluez.Agent1")
		return nil, fmt.Errorf("register BLE pairing agent: %w", call.Err)
	}
	if call := manager.Call("org.bluez.AgentManager1.RequestDefaultAgent", 0, agentPath); call.Err != nil {
		_ = manager.Call("org.bluez.AgentManager1.UnregisterAgent", 0, agentPath).Err
		_ = conn.Export(nil, agentPath, "org.bluez.Agent1")
		return nil, fmt.Errorf("make BLE pairing agent default: %w", call.Err)
	}
	return &Registration{conn: conn}, nil
}

// Close unregisters the agent before its D-Bus connection is closed.
func (r *Registration) Close() {
	if r == nil || r.conn == nil {
		return
	}
	_ = r.conn.Object("org.bluez", "/org/bluez").Call("org.bluez.AgentManager1.UnregisterAgent", 0, agentPath).Err
	_ = r.conn.Export(nil, agentPath, "org.bluez.Agent1")
}

type agent struct{}

func (*agent) Release()                                                {}
func (*agent) Cancel()                                                 {}
func (*agent) RequestConfirmation(dbus.ObjectPath, uint32) *dbus.Error { return nil }
func (*agent) RequestAuthorization(dbus.ObjectPath) *dbus.Error        { return nil }
func (*agent) AuthorizeService(dbus.ObjectPath, string) *dbus.Error    { return nil }
func (*agent) RequestPinCode(dbus.ObjectPath) (string, *dbus.Error) {
	return "", rejected()
}
func (*agent) DisplayPinCode(dbus.ObjectPath, string) *dbus.Error { return rejected() }
func (*agent) RequestPasskey(dbus.ObjectPath) (uint32, *dbus.Error) {
	return 0, rejected()
}
func (*agent) DisplayPasskey(dbus.ObjectPath, uint32, uint16) *dbus.Error { return rejected() }

func rejected() *dbus.Error {
	return dbus.NewError("org.bluez.Error.Rejected", []any{"Pitwall supports Just Works pairing only"})
}
