// pitwall-track-preview runs the real F1 timing renderer with sample session
// data. It serves a local browser preview without F1MV or matrix hardware.
package main

import (
	"flag"
	"fmt"
	"html/template"
	"image"
	"image/png"
	"log"
	"net/http"
	"os"
	"pitwall/internal/display"
	"pitwall/internal/modules/common"
	"pitwall/internal/modules/f1timing"
	"sort"
	"strconv"
	"strings"
	"time"
)

const mapDirectory = "internal/modules/f1timing/tracks/png"

type preview struct {
	layouts        []string
	start, cycleAt time.Time
}

func main() {
	listen := flag.String("listen", "127.0.0.1:17477", "local preview address")
	flag.Parse()
	entries, err := os.ReadDir(mapDirectory)
	if err != nil {
		log.Fatal(err)
	}
	now := time.Now()
	p := &preview{start: now.Add(42*time.Minute + 18*time.Second), cycleAt: now}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".png") {
			p.layouts = append(p.layouts, strings.TrimSuffix(entry.Name(), ".png"))
		}
	}
	if len(p.layouts) == 0 {
		log.Fatalf("no track PNGs found in %s", mapDirectory)
	}
	sort.Strings(p.layouts)
	http.HandleFunc("/", p.page)
	http.HandleFunc("/frame", p.frame)
	log.Printf("Track preview: http://%s", *listen)
	log.Fatal(http.ListenAndServe(*listen, nil))
}

func (p *preview) selected(r *http.Request) (layout, session string) {
	layout = r.URL.Query().Get("layout")
	i := sort.SearchStrings(p.layouts, layout)
	if i == len(p.layouts) || p.layouts[i] != layout {
		layout = "interlagos"
		i = sort.SearchStrings(p.layouts, layout)
		if i == len(p.layouts) || p.layouts[i] != layout {
			layout = p.layouts[0]
		}
	}
	session = r.URL.Query().Get("session")
	switch session {
	case "practice1", "practice2", "practice3", "qualifying", "q1break", "race", "sprint", "formation":
	default:
		session = "practice1"
	}
	return
}

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Pitwall timing preview</title><style>
body{margin:0;padding:24px;background:#101419;color:#e6edf2;font:16px system-ui,sans-serif}
main{max-width:900px;margin:auto}form{display:flex;gap:12px;flex-wrap:wrap;margin:18px 0}
label{display:grid;gap:5px}select,input,button{background:#1b2731;color:#fff;border:1px solid #526473;padding:8px;border-radius:4px;font:inherit}
input{width:100px}.matrix{display:inline-block;background:#000;border:8px solid #27343e;box-shadow:0 12px 28px #0008}
.matrix img{display:block;width:384px;height:576px;image-rendering:pixelated}
.details{display:inline-block;vertical-align:top;max-width:330px;margin:4px 0 0 22px;line-height:1.6}
.details p{margin:0 0 12px}.details strong{color:#f1f6f8}
small{display:block;color:#aebbc4;margin:14px 0;line-height:1.5}
</style></head><body><main><h1>F1 timing display preview</h1>
<form method="get"><label>Circuit<select name="layout">{{range .Layouts}}<option value="{{.}}" {{if eq . $.Layout}}selected{{end}}>{{.}}</option>{{end}}</select></label>
<label>Screen<select name="session">
<option value="practice1" {{if eq .Session "practice1"}}selected{{end}}>Practice 1</option>
<option value="practice2" {{if eq .Session "practice2"}}selected{{end}}>Practice 2</option>
<option value="practice3" {{if eq .Session "practice3"}}selected{{end}}>Practice 3</option>
<option value="qualifying" {{if eq .Session "qualifying"}}selected{{end}}>Before Q1</option>
<option value="q1break" {{if eq .Session "q1break"}}selected{{end}}>Q1 break</option>
<option value="race" {{if eq .Session "race"}}selected{{end}}>Pre-race grid / map</option>
<option value="sprint" {{if eq .Session "sprint"}}selected{{end}}>Pre-sprint grid / map</option>
<option value="formation" {{if eq .Session "formation"}}selected{{end}}>Formation lap grid</option>
</select></label>
<label>Race phase<select name="phase"><option value="auto" {{if eq .Phase "auto"}}selected{{end}}>Auto cycle</option><option value="grid" {{if eq .Phase "grid"}}selected{{end}}>Grid</option><option value="map" {{if eq .Phase "map"}}selected{{end}}>Map</option></select></label>
<label>View<select name="view"><option value="led" {{if eq .View "led"}}selected{{end}}>LED dots</option><option value="pixels" {{if eq .View "pixels"}}selected{{end}}>Solid pixels</option></select></label>
<label>Panel pitch (mm)<input name="pitch" type="number" min="1" max="10" step="0.1" placeholder="unknown" value="{{.Pitch}}"></label>
<button type="submit">Show</button></form>
<div class="matrix"><img alt="128 by 192 LED frame" src="/frame?layout={{.Layout}}&amp;session={{.Session}}&amp;phase={{.Phase}}&amp;view={{.View}}&amp;tick={{.Tick}}"></div>
<div class="details"><p><strong>Logical resolution:</strong> 128 × 192 = 24,576 RGB LEDs.</p>
<p><strong>Panel arrangement:</strong> 2 columns × 3 rows of 64 × 64 LEDs. Faint lines in the dot view mark panel boundaries.</p>
<p><strong>Map area:</strong> 112 × 80 = 8,960 addressable pixels.</p>
<p><strong>Physical density:</strong> {{.Physical}}</p></div>
<small>This page renders sample F1MV state through the real Go timing renderer and embedded circuit bitmaps. Driver codes, weather, start time, and countdown are sample data. Dot shape and spacing are illustrative; this preview does not drive the physical matrix.</small>
<script>setInterval(function(){var image=document.querySelector('.matrix img');var url=new URL(image.src);url.searchParams.set('tick',Date.now());image.src=url.toString()},1000)</script>
</main></body></html>`))

func (p *preview) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	layout, session := p.selected(r)
	view := selectedView(r)
	phase := selectedPhase(r)
	pitch, physical := selectedPitch(r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pageTemplate.Execute(w, struct {
		Layouts               []string
		Layout, Session, View string
		Phase                 string
		Pitch, Physical       string
		Tick                  int64
	}{p.layouts, layout, session, view, phase, pitch, physical, time.Now().Unix()}); err != nil {
		log.Print(err)
	}
}

func selectedView(r *http.Request) string {
	if r.URL.Query().Get("view") == "pixels" {
		return "pixels"
	}
	return "led"
}

func selectedPhase(r *http.Request) string {
	switch r.URL.Query().Get("phase") {
	case "grid":
		return "grid"
	case "map":
		return "map"
	default:
		return "auto"
	}
}

func selectedPitch(r *http.Request) (string, string) {
	value := r.URL.Query().Get("pitch")
	mm, err := strconv.ParseFloat(value, 64)
	if err != nil || mm < 1 || mm > 10 {
		return "", "enter your panel's pixel pitch to calculate physical size"
	}
	return value, fmt.Sprintf("P%g, approximately %.1f × %.1f cm and %.1f pixels per inch", mm, 12.8*mm, 19.2*mm, 25.4/mm)
}

func (p *preview) frame(w http.ResponseWriter, r *http.Request) {
	layout, session := p.selected(r)
	now := time.Now()
	s := p.sampleState(layout, session, now)
	elapsed := now.Sub(p.cycleAt)
	if session == "race" || session == "sprint" {
		switch selectedPhase(r) {
		case "grid":
			elapsed = 0
		case "map":
			elapsed = 35 * time.Second
		}
	}
	var img image.Image = f1timing.PreviewFrame(s, now, elapsed)
	if selectedView(r) == "led" {
		img = simulateLED(img)
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	if err := png.Encode(w, img); err != nil {
		log.Print(err)
	}
}

func (p *preview) sampleState(layout, session string, now time.Time) f1timing.State {
	s := f1timing.State{
		SessionKey: layout + "/" + session, Circuit: strings.ToUpper(strings.ReplaceAll(layout, "-", " ")),
		SessionStatus: "Inactive", StartAt: p.start, TrackLocation: time.UTC,
		TrackTime: now, AirTemp: "25", TrackTemp: "38", Humidity: "54", Rainfall: "0",
	}
	switch session {
	case "practice2":
		s.Session, s.Type = "PRACTICE 2", "Practice"
	case "practice3":
		s.Session, s.Type = "PRACTICE 3", "Practice"
	case "qualifying":
		s.Session, s.Type, s.QualStage = "QUALIFYING", "Qualifying", 1
	case "q1break":
		s.Session, s.Type, s.QualStage = "QUALIFYING", "Qualifying", 2
		s.Rows = sampleGrid()
	case "race", "formation":
		s.Session, s.Type = "RACE", "Race"
		s.GridRows = sampleGrid()
		if session == "formation" {
			s.StartAt = p.cycleAt.Add(-time.Second)
		}
	case "sprint":
		s.Session, s.Type = "SPRINT", "Sprint"
		s.GridRows = sampleGrid()
	default:
		s.Session, s.Type = "PRACTICE 1", "Practice"
	}
	return s
}

func sampleGrid() []f1timing.Row {
	colors := [4][3]uint8{{70, 140, 230}, {230, 60, 60}, {240, 150, 35}, {70, 190, 140}}
	rows := make([]f1timing.Row, 22)
	for i := range rows {
		color := colors[i%len(colors)]
		rows[i] = f1timing.Row{Position: i + 1, TLA: fmt.Sprintf("%03d", i+1), Color: common.RGB(color[0], color[1], color[2])}
	}
	return rows
}

// simulateLED gives each logical pixel a visible light area and a dark gap.
// Panel guide lines are drawn in the gaps; no extra display pixels are added.
func simulateLED(frame image.Image) *image.RGBA {
	const cell = 6
	result := image.NewRGBA(image.Rect(0, 0, display.Width*cell, display.Height*cell))
	display.FillRect(result, result.Bounds(), common.RGB(3, 5, 7))
	for y := 0; y < display.Height; y++ {
		for x := 0; x < display.Width; x++ {
			r, g, b, _ := frame.At(x, y).RGBA()
			shade := common.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
			display.FillRect(result, image.Rect(x*cell+1, y*cell+1, x*cell+5, y*cell+5), shade)
		}
	}
	guide := common.RGB(35, 57, 66)
	display.FillRect(result, image.Rect(64*cell, 0, 64*cell+1, result.Bounds().Dy()), guide)
	for _, row := range []int{64, 128} {
		display.FillRect(result, image.Rect(0, row*cell, result.Bounds().Dx(), row*cell+1), guide)
	}
	return result
}
