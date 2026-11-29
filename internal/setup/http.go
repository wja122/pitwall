package setup

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const portalHTML = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Pitwall setup</title><style>
*{box-sizing:border-box}body{margin:0;background:#f5f6f8;color:#171920;font:16px -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}main{max-width:620px;margin:auto;padding:24px 16px}.brand{font-size:13px;font-weight:800;letter-spacing:.16em}.brand:before{content:"";display:inline-block;width:9px;height:9px;border-radius:9px;background:#e10600;margin-right:9px}h1{font-size:30px;letter-spacing:-.04em;margin:28px 0 7px}p{color:#747986;line-height:1.5}.steps{display:flex;gap:6px;margin:22px 0}.steps i{height:5px;flex:1;background:#ddd;border-radius:9px}.steps i:first-child,.steps i:nth-child(2).on{background:#e10600}.card{background:#fff;border:1px solid #e4e6eb;border-radius:16px;overflow:hidden}.bar{display:flex;justify-content:space-between;padding:14px 16px;border-bottom:1px solid #e4e6eb;font-weight:700}.refresh{border:0;background:none;color:#e10600;font:inherit;font-weight:700}.network{width:100%;display:flex;align-items:center;gap:12px;border:0;border-bottom:1px solid #eef0f3;background:#fff;padding:16px;text-align:left;font:inherit}.network:active{background:#fff3f2}.icon{color:#e10600;font-size:21px}.name{flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:650}.signal{color:#747986;font-size:13px}.manual{display:block;padding:16px;text-align:center;color:#e10600;font-weight:700}#form{display:none;margin-top:18px}label{display:block;font-size:13px;font-weight:700;margin:16px 0 7px}input{width:100%;height:52px;border:1px solid #c9cdd5;border-radius:11px;padding:0 13px;font:inherit}input:focus{outline:2px solid #e10600;border-color:#e10600}.primary{width:100%;height:52px;margin-top:18px;border:0;border-radius:11px;background:#e10600;color:#fff;font:700 16px inherit}.status{display:none;margin-top:18px;padding:14px;border-radius:11px;font-weight:650}.connecting{display:block;background:#fff5df;color:#9c5d00}.failed{display:block;background:#fff0ef;color:#a62925}.complete{display:block;background:#e8f8f1;color:#08734c}</style></head><body><main><div class="brand">PITWALL</div><h1>Connect Pitwall</h1><p>Choose the Wi-Fi network that Pitwall should join. Your password is sent directly to this device.</p><div class="steps"><i></i><i id="progress"></i><i></i></div><section class="card" id="list"><div class="bar">Nearby networks<button class="refresh" onclick="load()">Refresh</button></div><div id="networks"></div><a class="manual" onclick="choose('')">Enter a network manually</a></section><section id="form"><label>Network name</label><input id="ssid" autocapitalize="none" autocomplete="off"><label>Password <span style="font-weight:400;color:#747986">(blank if open)</span></label><input id="password" type="password" autocomplete="current-password"><button class="primary" onclick="connect()">Connect Pitwall</button></section><div id="status" class="status"></div></main><script>
let N=document.querySelector('#networks'),F=document.querySelector('#form'),S=document.querySelector('#ssid'),P=document.querySelector('#password'),O=document.querySelector('#status');function esc(s){let n=document.createElement('i');n.textContent=s;return n.innerHTML}function quality(n){return n>=75?'Excellent':n>=50?'Good':n>=25?'Fair':'Weak'}async function load(){N.textContent='Looking for nearby networks…';try{let d=await fetch('/api/networks').then(r=>r.json());N.innerHTML=d.map(x=>'<button class="network"><span class="icon">⌁</span><span class="name"></span><span class="signal">'+quality(x.signal)+'</span></button>').join('');[...N.children].forEach((x,i)=>{x.querySelector('.name').textContent=d[i].ssid;x.onclick=()=>choose(d[i].ssid)})}catch(e){N.textContent='Unable to scan. Enter a network manually.'}}function choose(s){S.value=s;F.style.display='block';document.querySelector('#list').style.display='none';S.focus()}function show(kind,message){O.className='status '+kind;O.textContent=message}async function connect(){if(!S.value.trim()){S.focus();return}let r=await fetch('/api/connect',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({ssid:S.value.trim(),password:P.value})}),d=await r.json();if(!r.ok){show('failed',d.error||'Could not begin setup.');return}show('connecting','Connecting to '+S.value+'…');document.querySelector('#progress').classList.add('on');poll()}async function poll(){try{let s=await fetch('/api/status').then(r=>r.json());if(s.phase==='complete')show('complete','Connected. Pitwall is restarting.');else if(s.phase==='failed')show('failed',s.error||'Could not connect.');else setTimeout(poll,1200)}catch(e){setTimeout(poll,1200)}}load();</script></body></html>`

const matrixStub = `<section style="margin:18px 0 22px;padding:15px;background:#171920;border-radius:16px;text-align:center;color:#fff"><div style="font-size:12px;font-weight:800;letter-spacing:.12em;margin-bottom:11px">LED MATRIX PREVIEW</div><img id="matrix" alt="Pitwall LED matrix setup screen" src="/api/matrix-preview.png" style="display:block;width:min(100%,320px);margin:auto;image-rendering:pixelated;border:1px solid #363942;border-radius:4px"><p style="margin:11px 0 0;color:#aeb4c1;font-size:13px">Live rendering of the physical setup display</p></section>`
const previewBLEControl = `<button onclick="simulateBLE()" style="width:100%;height:44px;margin:-8px 0 20px;border:1px solid #4ed8ff;border-radius:10px;background:#e8faff;color:#05617b;font:700 14px -apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif">Simulate BLE connection</button>`
const matrixScript = `function refreshMatrix(){let m=document.querySelector('#matrix');if(m)m.src='/api/matrix-preview.png?t='+Date.now()}setInterval(refreshMatrix,1000/60);`

func Handler(controller *Controller) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	router.GET("/", func(c *gin.Context) {
		controller.PortalConnected()
		inset := matrixStub
		if controller.IsPreview() {
			inset += previewBLEControl
		}
		page := strings.Replace(portalHTML, "</main>", inset+"</main>", 1)
		page = strings.Replace(page, "</script>", matrixScript+`function simulateBLE(){fetch('/api/preview/ble-connect',{method:'POST'}).then(refreshMatrix)}`+"</script>", 1)
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
	})
	router.GET("/api/matrix-preview.png", func(c *gin.Context) {
		png, err := controller.MatrixPNG()
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
			return
		}
		c.Data(http.StatusOK, "image/png", png)
	})
	router.POST("/api/preview/ble-connect", func(c *gin.Context) {
		if !controller.IsPreview() {
			c.Status(http.StatusNotFound)
			return
		}
		controller.BLEConnected()
		c.JSON(http.StatusOK, gin.H{"activity": "ble"})
	})
	router.GET("/api/networks", func(c *gin.Context) {
		n, err := controller.Networks()
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, n)
	})
	router.GET("/api/status", func(c *gin.Context) { c.JSON(http.StatusOK, controller.Status()) })
	router.POST("/api/connect", func(c *gin.Context) {
		var p CredentialPayload
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if err := c.ShouldBindJSON(&p); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid credentials payload."})
			return
		}
		if err := controller.Submit(p.SSID, p.Password, "portal"); err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"accepted": true})
	})
	router.NoRoute(func(c *gin.Context) { c.Redirect(http.StatusFound, "/") })
	return router
}
