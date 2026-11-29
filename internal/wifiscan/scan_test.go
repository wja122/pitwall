package wifiscan

import "testing"

func TestParseReturnsStrongestUniqueAccessPoints(t *testing.T) {
	result := Parse([]byte(`BSS 00:11:22:33:44:55(on wlan0)
	signal: -68.00 dBm
	capability: ESS Privacy
	RSN:
	SSID: Garage
BSS 00:11:22:33:44:56(on wlan0)
	signal: -42.50 dBm
	SSID: Guest
BSS 00:11:22:33:44:57(on wlan0)
	signal: -51.00 dBm
	RSN:
	SSID: Garage
`))
	if len(result) != 2 {
		t.Fatalf("networks = %#v", result)
	}
	if result[0] != (AccessPoint{SSID: "Guest", PasswordRequired: false, RSSI: -42.5}) {
		t.Fatalf("first network = %#v", result[0])
	}
	if result[1] != (AccessPoint{SSID: "Garage", PasswordRequired: true, RSSI: -51}) {
		t.Fatalf("second network = %#v", result[1])
	}
}
