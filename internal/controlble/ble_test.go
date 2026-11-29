package controlble

import (
	"encoding/json"
	"errors"
	"testing"
)

type fakeTarget struct {
	brightness int
	power      bool
	module     string
	patch      map[string]json.RawMessage
}

func (f *fakeTarget) Status() Status {
	return Status{Module: f.module, Brightness: f.brightness, Power: f.power}
}
func (f *fakeTarget) Brightness(value int) error {
	if value < 0 || value > 100 {
		return errors.New("brightness must be 0..100")
	}
	f.brightness = value
	return nil
}
func (f *fakeTarget) Power(on bool) { f.power = on }
func (f *fakeTarget) Activate(name string) error {
	f.module = name
	return nil
}
func (f *fakeTarget) Configure(name string, patch map[string]json.RawMessage) error {
	f.module, f.patch = name, patch
	return nil
}

func TestApplyCommands(t *testing.T) {
	target := &fakeTarget{module: "clock", brightness: 75, power: true}
	for _, input := range []string{
		`{"command":"brightness","brightness":40}`,
		`{"command":"power","on":false}`,
		`{"command":"activate","module":"home"}`,
		`{"command":"configure","module":"home","patch":{"clock_mode":"tz_only"}}`,
	} {
		if err := apply(target, []byte(input)); err != nil {
			t.Fatalf("apply(%s): %v", input, err)
		}
	}
	if target.brightness != 40 || target.power || target.module != "home" || string(target.patch["clock_mode"]) != `"tz_only"` {
		t.Fatalf("unexpected target state: %+v", target)
	}
}

func TestApplyRejectsBadCommands(t *testing.T) {
	target := &fakeTarget{}
	for _, input := range []string{"", `[]`, `{}`, `{"command":"power"}`, `{"command":"brightness","brightness":101}`} {
		if err := apply(target, []byte(input)); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestSystemStatusCharacteristic(t *testing.T) {
	b := &BLE{control: &fakeTarget{module: "home", brightness: 75, power: true}}
	data, err := (&systemStatusCharacteristic{b}).ReadValue(nil)
	if err != nil {
		t.Fatalf("ReadValue() error: %v", err)
	}
	var status map[string]any
	if err := json.Unmarshal(data, &status); err != nil {
		t.Fatalf("decode system status: %v", err)
	}
	if status["module"] != "home" || status["brightness"] != float64(75) || status["power"] != true {
		t.Fatalf("unexpected display status: %#v", status)
	}
	for _, field := range []string{"cpu_temp_c", "mem_total_mb", "mem_used_mb", "mem_pct", "uptime", "uptime_s", "ip"} {
		if _, ok := status[field]; !ok {
			t.Errorf("system status omitted %q", field)
		}
	}
}

func TestManagedIncludesSystemStatus(t *testing.T) {
	managed := (&BLE{}).managed()
	props := managed[systemStatusPath]["org.bluez.GattCharacteristic1"]
	if got := props["UUID"].Value(); got != SystemStatusUUID {
		t.Fatalf("system-status UUID = %v, want %s", got, SystemStatusUUID)
	}
	flags, ok := props["Flags"].Value().([]string)
	if !ok {
		t.Fatalf("system-status flags have type %T, want []string", props["Flags"].Value())
	}
	for _, flag := range flags {
		if flag == "notify" {
			return
		}
	}
	t.Fatalf("system-status flags = %v, want notify", flags)
}
