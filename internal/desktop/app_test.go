package desktop

import (
	"bytes"
	"encoding/json"
	"github.com/dlarmor/WoWSync/internal/syncserver"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopAppLifecycle(t *testing.T) {
	remote := httptest.NewServer(syncserver.NewStore().Handler())
	defer remote.Close()

	wowRoot := t.TempDir()
	svDir := filepath.Join(wowRoot, "WTF", "Account", "ACC", "SavedVariables")
	if err := os.MkdirAll(svDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svDir, "OneWoW.lua"), []byte("OneWoWDB={}"), 0600); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "wowsync.json")
	app := &App{ConfigPath: cfgPath}
	h := app.Handler()

	// UI renders
	uiRec := httptest.NewRecorder()
	h.ServeHTTP(uiRec, httptest.NewRequest("GET", "/", nil))
	if uiRec.Code != 200 || !strings.Contains(uiRec.Body.String(), "WoWSync 桌面托盘客户端") {
		t.Fatalf("unexpected UI response: %d", uiRec.Code)
	}

	// First-run config
	cfgBody, _ := json.Marshal(Config{Server: remote.URL, Space: "sp1", Device: "mac", Root: wowRoot})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/config", bytes.NewReader(cfgBody)))
	if rec.Code != 200 {
		t.Fatalf("config failed: %d %s", rec.Code, rec.Body.String())
	}

	// Push via Agent API
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/push", nil))
	if rec.Code != 200 {
		t.Fatalf("push failed: %d %s", rec.Code, rec.Body.String())
	}

	// History & Tray status
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/history", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "OneWoW.lua") {
		t.Fatalf("history failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tray", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"ready"`) {
		t.Fatalf("tray failed: %d %s", rec.Code, rec.Body.String())
	}
}
