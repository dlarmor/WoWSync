package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/dlarmor/WoWSync/internal/macro"
	"github.com/dlarmor/WoWSync/internal/model"
	"github.com/dlarmor/WoWSync/internal/notify"
	"github.com/dlarmor/WoWSync/internal/scanner"
	"github.com/dlarmor/WoWSync/internal/syncserver"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
)

// Config mirrors the local WoWSync client configuration.
type Config struct {
	Server string `json:"server"`
	Token  string `json:"token"`
	User   string `json:"user,omitempty"`
	Space  string `json:"space"`
	Device string `json:"device"`
	Root   string `json:"root"`
}

// App serves the local desktop tray & maintenance GUI, reusing the remote SyncServer API.
type App struct {
	Update     atomic.Value
	ConfigPath string
}

func DefaultConfigPath() string {
	if p := os.Getenv("WOWSYNC_CONFIG"); p != "" {
		return p
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".wowsync.json")
}

func (a *App) loadConfig() Config {
	var c Config
	b, err := os.ReadFile(a.ConfigPath)
	if err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.Server == "" {
		c.Server = "http://127.0.0.1:8787"
	}
	if c.Space == "" {
		c.Space = "default"
	}
	if c.Device == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "desktop"
		}
		c.Device = host
	}
	return c
}

func (a *App) saveConfig(c Config) error {
	if err := os.MkdirAll(filepath.Dir(a.ConfigPath), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.ConfigPath, b, 0600)
}

// DetectWoWPaths returns existing World of Warcraft _retail_ directories if found.
func DetectWoWPaths() []string {
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			"/Applications/World of Warcraft/_retail_",
			"/Applications/World of Warcraft",
		}
	case "windows":
		candidates = []string{
			`C:\Program Files (x86)\World of Warcraft\_retail_`,
			`C:\Program Files\World of Warcraft\_retail_`,
		}
	default:
		h, _ := os.UserHomeDir()
		candidates = []string{
			filepath.Join(h, "Games/world-of-warcraft/_retail_"),
		}
	}
	var found []string
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			found = append(found, p)
		}
	}
	return found
}

// Handler returns the HTTP handler for the desktop maintenance UI and tray bridge.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/update-status", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, a.Update.Load()) })
	mux.HandleFunc("/", a.serveUI)
	mux.HandleFunc("/api/tray", a.handleTray)
	mux.HandleFunc("/api/config", a.handleConfig)
	mux.HandleFunc("/api/login", a.handleLogin)
	mux.HandleFunc("/api/detect-wow", a.handleDetectWoW)
	mux.HandleFunc("/api/history", a.handleHistory)
	mux.HandleFunc("/api/remote", a.handleRemote)
	mux.HandleFunc("/api/supported", a.handleSupported)
	mux.HandleFunc("/api/push", a.handlePush)
	mux.HandleFunc("/api/pull", a.handlePull)
	mux.HandleFunc("/api/rollback", a.handleRollback)
	mux.HandleFunc("/api/snapshots", a.handleSnapshots)
	mux.HandleFunc("/api/snapshots/restore", a.handleSnapshotRestore)
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *App) handleTray(w http.ResponseWriter, r *http.Request) {
	c := a.loadConfig()
	configured := c.Root != "" && c.Server != ""
	queued := 0
	conflicts := 0
	if c.Root != "" {
		if items, err := (syncserver.OfflineQueue{Root: c.Root}).List(); err == nil {
			queued = len(items)
			for _, it := range items {
				if it.Status == "conflict" {
					conflicts++
				}
			}
		}
	}
	state := "ready"
	if !configured {
		state = "needs_setup"
	} else if conflicts > 0 {
		state = "conflict"
	} else if queued > 0 {
		state = "offline_queued"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"state":      state,
		"configured": configured,
		"space":      c.Space,
		"device":     c.Device,
		"queued":     queued,
		"conflicts":  conflicts,
	})
}

func (a *App) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		c := a.loadConfig()
		c.Token = "" // never leak raw token to browser JS
		writeJSON(w, http.StatusOK, c)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in Config
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cur := a.loadConfig()
	if in.Server != "" {
		cur.Server = strings.TrimRight(in.Server, "/")
	}
	if in.Space != "" {
		cur.Space = in.Space
	}
	if in.Device != "" {
		cur.Device = in.Device
	}
	if in.Root != "" {
		cur.Root = in.Root
	}
	if in.Token != "" {
		cur.Token = in.Token
	}
	if in.User != "" {
		cur.User = in.User
	}
	if err := a.saveConfig(cur); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	cur.Token = ""
	writeJSON(w, http.StatusOK, cur)
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		User     string `json:"user"`
		Password string `json:"password"`
		Token    string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c := a.loadConfig()
	if in.Token != "" {
		c.Token = in.Token
		if in.User != "" {
			c.User = in.User
		}
		_ = a.saveConfig(c)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": "token"})
		return
	}
	body, _ := json.Marshal(map[string]string{
		"id":       in.User,
		"password": in.Password,
		"device":   c.Device,
	})
	resp, err := http.Post(strings.TrimRight(c.Server, "/")+"/v1/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		http.Error(w, string(raw), resp.StatusCode)
		return
	}
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		http.Error(w, "invalid login response", http.StatusBadGateway)
		return
	}
	c.User = in.User
	c.Token = out.AccessToken
	if err := a.saveConfig(c); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": c.User})
}

func (a *App) handleDetectWoW(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"paths": DetectWoWPaths()})
}

func (a *App) proxyGet(w http.ResponseWriter, path string) {
	c := a.loadConfig()
	req, err := http.NewRequest("GET", strings.TrimRight(c.Server, "/")+path, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if c.Token != "" {
		req.Header.Set("X-API-Key", c.Token)
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.User != "" {
		req.Header.Set("X-User", c.User)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (a *App) handleHistory(w http.ResponseWriter, r *http.Request) {
	c := a.loadConfig()
	a.proxyGet(w, "/v1/sync/history?space="+c.Space)
}

func (a *App) handleRemote(w http.ResponseWriter, r *http.Request) {
	c := a.loadConfig()
	a.proxyGet(w, "/v1/sync/download?space="+c.Space)
}

func (a *App) handleSupported(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"plugins": []map[string]any{
		{"name": "OneWoW", "files": []string{"OneWoW.lua"}, "mode": "field-level merge"},
		{"name": "SavedInstances", "files": []string{"SavedInstances.lua"}, "mode": "field-level merge"},
		{"name": "WoW macros", "files": []string{"macros-cache.txt"}, "mode": "scoped sync"},
	}})
}

func (a *App) handlePush(w http.ResponseWriter, r *http.Request) {
	_ = notify.Send("WoWSync", "开始同步")
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	c := a.loadConfig()
	if c.Root == "" {
		http.Error(w, "configure WoW root first", http.StatusBadRequest)
		return
	}
	inv, err := scanner.Scan(c.Root)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	files := make([]syncserver.File, 0, len(inv.Files))
	for _, x := range inv.Files {
		b, err := os.ReadFile(filepath.Join(c.Root, x.Path))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		files = append(files, syncserver.File{Path: x.Path, Addon: x.Addon, Scope: x.Scope, Content: string(b), Hash: x.Sha256})
	}
	macros, err := macro.Scan(c.Root)
	if err == nil {
		for _, m := range macros.Files {
			b, err := macro.Read(c.Root, m)
			if err != nil {
				continue
			}
			sc := model.Account
			if m.Scope == macro.Character {
				sc = model.Character
			}
			h := sha256.Sum256(b)
			files = append(files, syncserver.File{Path: m.Path, Addon: "macros", Scope: sc, Content: string(b), Hash: hex.EncodeToString(h[:])})
		}
	}
	client := syncserver.Client{BaseURL: strings.TrimRight(c.Server, "/"), Token: c.Token}
	v, conf, err := client.Commit(c.Space, c.Device, nil, files)
	if err != nil {
		_, _ = (syncserver.OfflineQueue{Root: c.Root}).Enqueue(c.Space, c.Device, nil, files)
		_ = notify.Send("WoWSync", "同步失败，已加入离线队列")
		writeJSON(w, http.StatusAccepted, map[string]any{"queued": true, "error": err.Error()})
		return
	}
	if len(conf) > 0 {
		_ = notify.Send("WoWSync", "同步完成，但存在冲突")
	} else {
		_ = notify.Send("WoWSync", "同步成功")
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": v, "conflicts": conf})
}

func (a *App) handlePull(w http.ResponseWriter, r *http.Request) {
	_ = notify.Send("WoWSync", "开始同步")
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	c := a.loadConfig()
	if c.Root == "" {
		http.Error(w, "configure WoW root first", http.StatusBadRequest)
		return
	}
	v, err := syncserver.Client{BaseURL: strings.TrimRight(c.Server, "/"), Token: c.Token}.Download(c.Space)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	snap, err := syncserver.Apply(c.Root, v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = notify.Send("WoWSync", "同步成功")
	writeJSON(w, http.StatusOK, map[string]any{"version": v.ID, "snapshot": snap})
}

func (a *App) handleRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Version == "" {
		http.Error(w, "version required", http.StatusBadRequest)
		return
	}
	c := a.loadConfig()
	body, _ := json.Marshal(map[string]string{"space": c.Space, "version": in.Version, "device": c.Device})
	req, _ := http.NewRequest("POST", strings.TrimRight(c.Server, "/")+"/v1/sync/rollback", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("X-API-Key", c.Token)
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.User != "" {
		req.Header.Set("X-User", c.User)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (a *App) handleSnapshots(w http.ResponseWriter, r *http.Request) {
	c := a.loadConfig()
	if c.Root == "" {
		writeJSON(w, http.StatusOK, []string{})
		return
	}
	entries, err := os.ReadDir(filepath.Join(c.Root, ".wowsync-snapshots"))
	if err != nil {
		writeJSON(w, http.StatusOK, []string{})
		return
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(c.Root, ".wowsync-snapshots", e.Name()))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) handleSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Snapshot string `json:"snapshot"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Snapshot == "" {
		http.Error(w, "snapshot required", http.StatusBadRequest)
		return
	}
	c := a.loadConfig()
	if c.Root == "" {
		http.Error(w, "configure WoW root first", http.StatusBadRequest)
		return
	}
	if err := syncserver.RestoreSnapshot(c.Root, in.Snapshot); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restored": in.Snapshot})
}

const desktopHTML = `<!doctype html><html><head><meta charset="utf-8"><title>WoWSync 桌面客户端</title>
<style>body{font:14px system-ui;max-width:960px;margin:24px auto;padding:0 16px;background:#f8fafc;color:#0f172a}
.card{background:#fff;border:1px solid #e2e8f0;border-radius:10px;padding:16px;margin:12px 0}
input,button{padding:8px 10px;margin:4px;border-radius:6px;border:1px solid #cbd5e1}
button{background:#0f172a;color:#fff;cursor:pointer;border:none}
pre{background:#f1f5f9;padding:12px;border-radius:6px;overflow:auto}</style></head>
<body><h1>WoWSync 桌面托盘客户端</h1>
<small id="updateStatus"></small>
<script>
async function showUpdate(){
 const status=await (await fetch('/api/update-status',{cache:'no-store'})).json();
 document.getElementById('updateStatus').textContent=status;
 if(status && status.includes('正在检查')) setTimeout(showUpdate,2000);
}
showUpdate();
</script>
<div class="card"><h3>托盘状态</h3><pre id="tray">加载中...</pre><button onclick="refreshTray()">刷新状态</button></div>
<div class="card"><h3>首次配置与 WoW 路径</h3>
<input id="server" placeholder="服务端地址"><input id="space" placeholder="同步空间"><input id="device" placeholder="设备名"><input id="root" placeholder="WoW _retail_ 路径" style="width:320px">
<button onclick="detectWoW()">自动检测路径</button><button onclick="saveCfg()">保存配置</button></div>
<div class="card"><h3>账号登录</h3>
<input id="user" placeholder="用户 ID"><input id="password" type="password" placeholder="密码"><input id="token" type="password" placeholder="或直接填 API Key">
<button onclick="login()">登录</button></div>
<div class="card"><h3>同步、冲突与历史回滚</h3>
<button onclick="pushNow()">立即上传</button><button onclick="pullNow()">拉取应用</button><button onclick="loadRemote()">远程内容</button><button onclick="loadSupported()">支持的插件</button><button onclick="loadHistory()">查看历史</button><button onclick="loadSnaps()">本地快照</button>
<br><input id="ver" placeholder="回滚版本 ID"><button onclick="rollbackVer()">回滚远端版本</button>
<input id="snap" placeholder="本地快照目录" style="width:300px"><button onclick="restoreSnap()">恢复本地快照</button>
<pre id="out">就绪</pre></div>
<script>
const out=document.getElementById('out'),tray=document.getElementById('tray');
async function api(p,o){let r=await fetch(p,o);let t=await r.text();try{return JSON.parse(t)}catch(_){return t}}
async function refreshTray(){tray.textContent=JSON.stringify(await api('/api/tray'),null,2)}
async function loadCfg(){let c=await api('/api/config');server.value=c.server||'';space.value=c.space||'';device.value=c.device||'';root.value=c.root||'';user.value=c.user||''}
async function detectWoW(){let x=await api('/api/detect-wow');if(x.paths&&x.paths.length){root.value=x.paths[0]}out.textContent=JSON.stringify(x,null,2)}
async function saveCfg(){out.textContent=JSON.stringify(await api('/api/config',{method:'POST',body:JSON.stringify({server:server.value,space:space.value,device:device.value,root:root.value})}),null,2);refreshTray()}
async function login(){out.textContent=JSON.stringify(await api('/api/login',{method:'POST',body:JSON.stringify({user:user.value,password:password.value,token:token.value})}),null,2)}
async function pushNow(){out.textContent=JSON.stringify(await api('/api/push',{method:'POST'}),null,2);refreshTray()}
async function pullNow(){out.textContent=JSON.stringify(await api('/api/pull',{method:'POST'}),null,2);refreshTray()}
async function loadHistory(){out.textContent=JSON.stringify(await api('/api/history'),null,2)}
async function loadRemote(){out.textContent=JSON.stringify(await api('/api/remote'),null,2)}
async function loadSupported(){out.textContent=JSON.stringify(await api('/api/supported'),null,2)}
async function loadSnaps(){out.textContent=JSON.stringify(await api('/api/snapshots'),null,2)}
async function rollbackVer(){out.textContent=JSON.stringify(await api('/api/rollback',{method:'POST',body:JSON.stringify({version:ver.value})}),null,2)}
async function restoreSnap(){out.textContent=JSON.stringify(await api('/api/snapshots/restore',{method:'POST',body:JSON.stringify({snapshot:snap.value})}),null,2)}
loadCfg();refreshTray();
</script></body></html>`

func (a *App) serveUI(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, desktopHTML)
}
