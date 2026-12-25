package syncserver

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApplyCreatesSnapshotAndWrites(t *testing.T) {
	root := t.TempDir()
	v := Version{Files: []File{{Path: "WTF/Account/A/SavedVariables/X.lua", Content: "ok"}}}
	snap, e := Apply(root, v)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(root, "WTF/Account/A/SavedVariables/X.lua"))
	if e != nil || string(b) != "ok" {
		t.Fatal(string(b), e)
	}
	if _, e = os.Stat(snap); e != nil {
		t.Fatal(e)
	}
}
func TestApplyRejectsTraversal(t *testing.T) {
	_, e := Apply(t.TempDir(), Version{Files: []File{{Path: "../../bad", Content: "x"}}})
	if e == nil {
		t.Fatal("expected rejection")
	}
}

func TestApplyWithDeletesRequiresExplicitFlag(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "WTF", "Account", "A", "SavedVariables", "Old.lua")
	if e := os.MkdirAll(filepath.Dir(old), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(old, []byte("old"), 0600); e != nil {
		t.Fatal(e)
	}
	_, e := ApplyWithDeletes(root, Version{Files: []File{{Path: "WTF/Account/A/SavedVariables/New.lua", Content: "new"}}}, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(old); e != nil {
		t.Fatal("implicit apply deleted a file")
	}
	_, e = ApplyWithDeletes(root, Version{Files: []File{{Path: "WTF/Account/A/SavedVariables/New.lua", Content: "new"}}}, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(old); !os.IsNotExist(e) {
		t.Fatal("confirmed delete did not remove old file")
	}
}
