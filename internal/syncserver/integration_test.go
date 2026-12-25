package syncserver

import (
	"net/http/httptest"
	"testing"
)

func TestAuthenticatedSpacesAndConflict(t *testing.T) {
	ts := httptest.NewServer(NewPersistentStore("", "secret").Handler())
	defer ts.Close()
	c := Client{BaseURL: ts.URL, Token: "secret"}
	f := File{Path: "WTF/Account/A/SavedVariables/OneWoW.lua", Content: "v1", Hash: hash("v1")}
	if _, _, e := c.Commit("space-a", "device-a", nil, []File{f}); e != nil {
		t.Fatal(e)
	}
	if _, e := c.Download("space-b"); e == nil {
		t.Fatal("space isolation failed")
	}
	v, e := c.Download("space-a")
	if e != nil || len(v.Files) != 1 {
		t.Fatal(e)
	}
	f.Content = "v2"
	f.Hash = hash("v2")
	if _, conf, e := c.Commit("space-a", "device-b", map[string]string{f.Path: hash("old")}, []File{f}); e != nil || len(conf) != 1 {
		t.Fatalf("expected conflict, got %v %v", conf, e)
	}
	unauth := Client{BaseURL: ts.URL}
	if _, _, e := unauth.Commit("space-c", "x", nil, []File{f}); e == nil {
		t.Fatal("unauthenticated request accepted")
	}
}
