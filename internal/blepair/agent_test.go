package blepair

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestAgentAcceptsJustWorksAndRejectsPasskeys(t *testing.T) {
	a := &agent{}
	device := dbus.ObjectPath("/org/bluez/hci0/dev_01_02_03_04_05_06")
	if err := a.RequestAuthorization(device); err != nil {
		t.Fatalf("RequestAuthorization() = %v, want accept", err)
	}
	if err := a.RequestConfirmation(device, 0); err != nil {
		t.Fatalf("RequestConfirmation() = %v, want accept", err)
	}
	if _, err := a.RequestPasskey(device); err == nil || err.Name != "org.bluez.Error.Rejected" {
		t.Fatalf("RequestPasskey() error = %v, want org.bluez.Error.Rejected", err)
	}
}
