// Package preview provides temporary diagnostic controls, not the production API.
package preview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"time"

	"pitwall/internal/display"
)

func Handler(d *display.Driver) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	})
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			display.State
			FPS float64 `json:"fps"`
		}{d.State(), d.Buffer.FPS()})
	})
	mux.HandleFunc("POST /controls", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Brightness *int  `json:"brightness"`
			Power      *bool `json:"power"`
			FPS        *int  `json:"fps"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&v); err != nil {
			http.Error(w, "invalid controls", 400)
			return
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			http.Error(w, "expected one JSON object", 400)
			return
		}
		if (v.Brightness != nil && (*v.Brightness < 0 || *v.Brightness > 100)) || (v.FPS != nil && (*v.FPS < 1 || *v.FPS > 120)) {
			http.Error(w, "brightness must be 0..100; fps must be 1..120", 400)
			return
		}
		if v.Brightness != nil {
			_ = d.SetBrightness(*v.Brightness)
		}
		if v.Power != nil {
			d.SetPower(*v.Power)
		}
		if v.FPS != nil {
			_ = d.SetFPS(*v.FPS)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		w.Header().Set("Cache-Control", "no-store")
		ticker := time.NewTicker(time.Second / 15)
		defer ticker.Stop()
		rc := http.NewResponseController(w)
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
			var b bytes.Buffer
			if err := jpeg.Encode(&b, d.Buffer.Frame(), &jpeg.Options{Quality: 90}); err != nil {
				return
			}
			_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", b.Len()); err != nil {
				return
			}
			if _, err := w.Write(b.Bytes()); err != nil {
				return
			}
			if _, err := fmt.Fprint(w, "\r\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	})
	return mux
}

const page = `<!doctype html><html><head><meta charset="utf-8"><title>Pitwall Go diagnostic</title>
<style>body{background:#151515;color:#eee;font:16px monospace;max-width:640px;margin:24px auto}img{width:256px;height:384px;image-rendering:pixelated}label{display:block;margin:16px 0}button{padding:8px}pre{white-space:pre-wrap}</style></head>
<body><h1>Pitwall Go diagnostic</h1><img src="/stream" alt="Live display">
<label>Brightness <input id="brightness" type="range" min="0" max="100"></label>
<label>FPS <input id="fps" type="number" min="1" max="120" value="25"></label>
<label>Power <input id="power" type="checkbox" checked></label><pre id="status"></pre>
<script>async function update(){const s=await(await fetch('/status')).json();document.querySelector('#status').textContent=JSON.stringify(s,null,2);return s}
for(const id of ['brightness','fps','power'])document.getElementById(id).onchange=async e=>{const value=id==='power'?e.target.checked:Number(e.target.value);const r=await fetch('/controls',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({[id]:value})});if(!r.ok)alert(await r.text());await update()};
update().then(s=>{document.getElementById('brightness').value=s.brightness;document.getElementById('fps').value=s.target_fps;document.getElementById('power').checked=s.power});setInterval(update,1000);</script></body></html>`
