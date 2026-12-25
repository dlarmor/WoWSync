package syncserver

import (
	"bytes"
	"encoding/json"
	"github.com/dlarmor/WoWSync/internal/model"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPreviewIncludesDelete(t *testing.T) {
	ts := httptest.NewServer(NewStore().Handler())
	defer ts.Close()
	in := previewRequest{Before: model.Inventory{Files: []model.File{{Path: "WTF/old.lua", Sha256: "abc"}}}, After: model.Inventory{}}
	b, _ := json.Marshal(in)
	r, e := http.Post(ts.URL+"/v1/sync/preview", "application/json", bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	var p struct {
		Items []struct {
			Action string `json:"Action"`
		} `json:"Items"`
	}
	if json.NewDecoder(r.Body).Decode(&p) != nil || len(p.Items) != 1 {
		t.Fatalf("bad preview")
	}
}
