package syncserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHistoryVersionAndRollback(t *testing.T) {
	ts := httptest.NewServer(NewStore().Handler())
	defer ts.Close()
	f := File{Path: "x", Content: "a", Hash: hash("a")}
	b, _ := json.Marshal(commitRequest{Space: "s", Device: "d", Files: []File{f}})
	req, _ := http.NewRequest("POST", ts.URL+"/v1/sync/commit", bytes.NewReader(b))
	req.Header.Set("X-User", "u")
	req.Header.Set("Content-Type", "application/json")
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	var out struct {
		Version Version `json:"version"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	res.Body.Close()
	req, _ = http.NewRequest("GET", ts.URL+"/v1/sync/history?space=s", nil)
	req.Header.Set("X-User", "u")
	res, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	var hs []Version
	json.NewDecoder(res.Body).Decode(&hs)
	if len(hs) != 1 {
		t.Fatalf("history %d", len(hs))
	}
	res.Body.Close()
	b, _ = json.Marshal(rollbackRequest{Space: "s", Version: out.Version.ID, Device: "r"})
	req, _ = http.NewRequest("POST", ts.URL+"/v1/sync/rollback", bytes.NewReader(b))
	req.Header.Set("X-User", "u")
	req.Header.Set("Content-Type", "application/json")
	res, e = http.DefaultClient.Do(req)
	if e != nil || res.StatusCode != 200 {
		t.Fatal(e, res.StatusCode)
	}
}
