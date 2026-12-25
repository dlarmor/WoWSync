package syncserver

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTwoDeviceUploadDownloadApply(t *testing.T) {
	ts := httptest.NewServer(NewStore().Handler())
	defer ts.Close()
	a := t.TempDir()
	b := t.TempDir()
	rel := filepath.Join("WTF", "Account", "A", "SavedVariables", "OneWoW.lua")
	src := filepath.Join(a, rel)
	if err := os.MkdirAll(filepath.Dir(src), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("version-a"), 0600); err != nil {
		t.Fatal(err)
	}
	inv, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	f := File{Path: filepath.ToSlash(rel), Content: string(inv), Hash: hash(string(inv))}
	c := Client{BaseURL: ts.URL}
	if _, conf, err := c.Commit("s", "device-a", nil, []File{f}); err != nil || len(conf) != 0 {
		t.Fatal(err, conf)
	}
	v, err := c.Download("s")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Apply(b, v); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(b, rel))
	if err != nil || string(got) != "version-a" {
		t.Fatalf("applied content %q: %v", got, err)
	}
	// A second device changes the same path from a stale base and receives a conflict.
	f.Content = "version-b"
	f.Hash = hash(f.Content)
	if _, conf, err := c.Commit("s", "device-b", map[string]string{f.Path: hash("stale")}, []File{f}); err != nil || len(conf) != 1 {
		t.Fatalf("expected conflict, got %v %v", conf, err)
	}
}
