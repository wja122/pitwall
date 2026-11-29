package setup

import (
	"bytes"
	"image"
	"testing"
	"time"
)

func TestWifiPayloadEscapesReservedCharacters(t *testing.T) {
	payload := WifiPayload("Pit;Wall:One", `a\\b,c`)
	want := `WIFI:T:WPA;S:Pit\;Wall\:One;P:a\\\\b\,c;;`
	if payload != want {
		t.Fatalf("payload = %q, want %q", payload, want)
	}
}

func TestRandomHotspotPasswordIsWPACompatible(t *testing.T) {
	p, err := RandomHotspotPassword()
	if err != nil {
		t.Fatal(err)
	}
	if len(p) < 8 || len(p) > 63 {
		t.Fatalf("invalid WPA password length %d", len(p))
	}
}

func TestRendererShowsTransportActivityOnQRTrack(t *testing.T) {
	renderer, err := NewSetupRenderer(WifiPayload("PITWALL-SETUP", "PREVIEW-1234"))
	if err != nil {
		t.Fatal(err)
	}
	withoutActivity := image.NewRGBA(image.Rect(0, 0, 128, 192))
	renderer.Render(withoutActivity, time.Unix(10, 0))
	renderer.SetActivity("ble")
	withActivity := image.NewRGBA(image.Rect(0, 0, 128, 192))
	renderer.Render(withActivity, time.Unix(10, 0))
	if bytes.Equal(withoutActivity.Pix, withActivity.Pix) {
		t.Fatal("BLE activity did not change setup display")
	}
}
