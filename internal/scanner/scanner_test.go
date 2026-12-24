package scanner

import (
	"github.com/dlarmor/WoWSync/internal/model"
	"os"
	"path/filepath"
	"testing"
)

func TestScanClassifiesSavedVariables(t *testing.T) {
	root := t.TempDir()
	paths := []string{"WTF/Account/A/SavedVariables/OneWoW.lua", "WTF/Account/A/Realm/Char/SavedVariables/SavedInstances.lua", "Interface/AddOns/OneWoW/config.lua"}
	for _, p := range paths {
		f := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(f), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	inv, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Files) != 2 {
		t.Fatalf("got %d files", len(inv.Files))
	}
	got := map[string]model.Scope{}
	for _, f := range inv.Files {
		got[f.Addon] = f.Scope
	}
	if got["OneWoW"] != model.Account || got["SavedInstances"] != model.Character {
		t.Fatalf("bad scopes: %#v", got)
	}
}
