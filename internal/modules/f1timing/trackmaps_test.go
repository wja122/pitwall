package f1timing

import (
	"image"
	"strings"
	"testing"
)

func TestEmbeddedTrackMapsAreVisibleAtLEDResolution(t *testing.T) {
	entries, err := trackPNGs.ReadDir("tracks/png")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 20 {
		t.Fatalf("only %d track maps embedded", len(entries))
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".png") {
			continue
		}
		mapImage := trackMapForCircuit(strings.TrimSuffix(entry.Name(), ".png"))
		if mapImage == nil || mapImage.Bounds() != image.Rect(0, 0, 112, 80) {
			t.Fatalf("%s is missing or has the wrong dimensions", entry.Name())
		}
		visible := false
		for y := 0; y < 80 && !visible; y++ {
			for x := 0; x < 112; x++ {
				_, _, _, alpha := mapImage.At(x, y).RGBA()
				if alpha > 0 {
					visible = true
					break
				}
			}
		}
		if !visible {
			t.Fatalf("%s has no visible track pixels", entry.Name())
		}
	}
	for _, alias := range []string{"INTERLAGOS", "SÃO PAULO", "RED BULL RING", "COTA", "ABU DHABI", "ALBERT PARK", "CIRCUIT GILLES-VILLENEUVE", "AUTÓDROMO HERMANOS RODRÍGUEZ", "LAS VEGAS STRIP CIRCUIT", "SUZUKA CIRCUIT", "SILVERSTONE CIRCUIT", "AUTODROMO ENZO E DINO FERRARI"} {
		if trackMapForCircuit(alias) == nil {
			t.Fatalf("missing map for %q", alias)
		}
	}
}
