package f1timing

import (
	"bytes"
	"embed"
	"image"
	"image/png"
	"strings"
	"sync"
	"unicode"
)

//go:embed tracks/png/*.png
var trackPNGs embed.FS

type cachedTrackMap struct{ image image.Image }

var trackMapCache sync.Map

func trackMapForCircuit(circuit string) image.Image {
	slug := trackMapSlug(circuit)
	if slug == "" {
		return nil
	}
	if cached, ok := trackMapCache.Load(slug); ok {
		return cached.(cachedTrackMap).image
	}
	data, err := trackPNGs.ReadFile("tracks/png/" + slug + ".png")
	var img image.Image
	if err == nil {
		img, _ = png.Decode(bytes.NewReader(data))
	}
	entry, _ := trackMapCache.LoadOrStore(slug, cachedTrackMap{img})
	return entry.(cachedTrackMap).image
}

func trackMapSlug(circuit string) string {
	name := venueGlyphs.Replace(strings.ToUpper(strings.TrimSpace(circuit)))
	switch name {
	case "RED BULL RING", "AUSTRIA", "AUSTRIAN GRAND PRIX":
		return "spielberg"
	case "COTA", "CIRCUIT OF THE AMERICAS":
		return "austin"
	case "SAO PAULO", "BRAZIL", "AUTODROMO JOSE CARLOS PACE":
		return "interlagos"
	case "ABU DHABI", "YAS MARINA CIRCUIT":
		return "yas-marina"
	case "BARCELONA", "BARCELONA-CATALUNYA", "CIRCUIT DE BARCELONA-CATALUNYA":
		return "catalunya"
	case "SPA", "SPA FRANCORCHAMPS", "CIRCUIT DE SPA-FRANCORCHAMPS":
		return "spa-francorchamps"
	case "LOSAIL", "LOSAIL INTERNATIONAL CIRCUIT":
		return "lusail"
	case "ALBERT PARK", "MELBOURNE GRAND PRIX CIRCUIT":
		return "melbourne"
	case "CIRCUIT GILLES VILLENEUVE", "CIRCUIT GILLES-VILLENEUVE", "GILLES VILLENEUVE":
		return "montreal"
	case "AUTODROMO HERMANOS RODRIGUEZ", "HERMANOS RODRIGUEZ", "HERMANOS RODRIGUEZ CIRCUIT":
		return "mexico-city"
	case "SINGAPORE", "MARINA BAY STREET CIRCUIT":
		return "marina-bay"
	case "MIAMI INTERNATIONAL AUTODROME":
		return "miami"
	case "JEDDAH CORNICHE CIRCUIT":
		return "jeddah"
	case "BAKU CITY CIRCUIT":
		return "baku"
	case "BAHRAIN INTERNATIONAL CIRCUIT":
		return "bahrain"
	case "SHANGHAI INTERNATIONAL CIRCUIT":
		return "shanghai"
	case "AUTODROMO NAZIONALE MONZA":
		return "monza"
	case "CIRCUIT DE MONACO":
		return "monaco"
	case "AUTODROMO ENZO E DINO FERRARI":
		return "imola"
	case "LAS VEGAS STRIP CIRCUIT", "LAS VEGAS STREET CIRCUIT":
		return "las-vegas"
	case "SUZUKA CIRCUIT", "SUZUKA INTERNATIONAL RACING COURSE":
		return "suzuka"
	case "SILVERSTONE CIRCUIT":
		return "silverstone"
	}
	var slug strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && slug.Len() > 0 {
				slug.WriteByte('-')
			}
			slug.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return slug.String()
}
