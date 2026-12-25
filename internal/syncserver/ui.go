package syncserver

import "net/http"

const managementHTML = `<!doctype html><html><head><meta charset="utf-8"><title>WoWSync 管理</title><style>body{font:14px system-ui;max-width:900px;margin:32px auto;padding:0 16px}input,button{padding:7px;margin:4px}pre{background:#f4f4f4;padding:12px;overflow:auto}.card{border:1px solid #ddd;padding:16px;margin:12px 0;border-radius:8px}</style></head><body><h1>WoWSync 管理</h1><div class="card"><input id="token" placeholder="API Key" type="password"><input id="user" placeholder="用户 ID"><input id="space" placeholder="同步空间"><input id="version" placeholder="版本 ID"><input id="device" placeholder="设备名称" value="web-ui"><button onclick="loadHistory()">查看历史</button><button onclick="loadLatest()">查看最新版本</button><button onclick="rollback()">回滚选中版本</button></div><div class="card"><h3>服务状态</h3><button onclick="health()">检查服务</button><pre id="out">尚未查询</pre></div><script>const out=document.getElementById('out');function headers(){return {'X-API-Key':document.getElementById('token').value,'X-User':document.getElementById('user').value}}async function post(path,body){let r=await fetch(path,{method:'POST',headers:{...headers(),'Content-Type':'application/json'},body:JSON.stringify(body)});let t=await r.text();try{out.textContent=JSON.stringify(JSON.parse(t),null,2)}catch(_){out.textContent=r.status+' '+t}}async function call(path){let r=await fetch(path,{headers:headers()});let t=await r.text();try{out.textContent=JSON.stringify(JSON.parse(t),null,2)}catch(_){out.textContent=r.status+' '+t}}function health(){call('/healthz')}function loadHistory(){call('/v1/sync/history?space='+encodeURIComponent(document.getElementById('space').value))}function loadLatest(){call('/v1/sync/latest?space='+encodeURIComponent(document.getElementById('space').value))}function rollback(){let body={space:document.getElementById('space').value,version:document.getElementById('version').value,device:document.getElementById('device').value};post('/v1/sync/rollback',body)}</script></body></html>`

func (s *Store) ui(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(managementHTML))
}
