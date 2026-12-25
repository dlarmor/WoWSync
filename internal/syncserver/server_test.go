package syncserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCommitDownloadAndConflict(t *testing.T) {
	ts := httptest.NewServer(NewStore().Handler())
	defer ts.Close()
	f := File{Path: "WTF/Account/A/SavedVariables/X.lua", Hash: hash("one"), Content: "one"}
	body, _ := json.Marshal(commitRequest{Space: "s", Device: "a", Files: []File{f}})
	res, e := http.Post(ts.URL+"/v1/sync/commit", "application/json", bytes.NewReader(body))
	if e != nil || res.StatusCode != 200 {
		t.Fatal(e, res.StatusCode)
	}
	res.Body.Close()
	res, e = http.Get(ts.URL + "/v1/sync/download?space=s")
	if e != nil {
		t.Fatal(e)
	}
	var v Version
	if json.NewDecoder(res.Body).Decode(&v); len(v.Files) != 1 {
		t.Fatal("download failed")
	}
	res.Body.Close()
	f.Content = "two"
	f.Hash = hash("two")
	body, _ = json.Marshal(commitRequest{Space: "s", Device: "b", Base: map[string]string{f.Path: hash("one")}, Files: []File{f}})
	res, e = http.Post(ts.URL+"/v1/sync/commit", "application/json", bytes.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	if out["ok"] != true {
		t.Fatal(out)
	}
}
