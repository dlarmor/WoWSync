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
