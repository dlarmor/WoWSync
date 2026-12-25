package syncserver

import (
	"os"
	"path/filepath"
	"strings"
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
	_, e = ApplyWithDeletes(root, Version{ID: "v2", Files: []File{{Path: "WTF/Account/A/SavedVariables/New.lua", Content: "new"}}}, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(old); !os.IsNotExist(e) {
		t.Fatal("confirmed delete did not remove old file")
	}
	entries, e := ReadAudit(root)
	if e != nil || len(entries) < 2 {
		t.Fatalf("expected audit entries, got %d err=%v", len(entries), e)
	}
	last := entries[len(entries)-1]
	if last.Action != "delete" || len(last.Deleted) != 1 || last.Deleted[0] != "WTF/Account/A/SavedVariables/Old.lua" {
		t.Fatalf("unexpected audit entry: %+v", last)
	}
	if e := RestoreSnapshot(root, last.Snapshot); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(old); e != nil {
		t.Fatalf("restore did not recover deleted file: %v", e)
	}
}

func TestPreviewApply(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "WTF", "Account", "A", "SavedVariables", "Old.lua")
	keep := filepath.Join(root, "WTF", "Account", "A", "SavedVariables", "Keep.lua")
	if e := os.MkdirAll(filepath.Dir(old), 0700); e != nil {
		t.Fatal(e)
	}
	_ = os.WriteFile(old, []byte("old"), 0600)
	_ = os.WriteFile(keep, []byte("v1"), 0600)

	plan, e := PreviewApply(root, Version{Files: []File{
		{Path: "WTF/Account/A/SavedVariables/Keep.lua", Content: "v2"},
		{Path: "WTF/Account/A/SavedVariables/New.lua", Content: "new"},
	}})
	if e != nil {
		t.Fatal(e)
	}
	if len(plan.Add) != 1 || plan.Add[0] != "WTF/Account/A/SavedVariables/New.lua" {
		t.Fatalf("unexpected add: %+v", plan.Add)
	}
	if len(plan.Modify) != 1 || plan.Modify[0] != "WTF/Account/A/SavedVariables/Keep.lua" {
		t.Fatalf("unexpected modify: %+v", plan.Modify)
	}
	if len(plan.Delete) != 1 || plan.Delete[0] != "WTF/Account/A/SavedVariables/Old.lua" {
		t.Fatalf("unexpected delete: %+v", plan.Delete)
	}
	if _, e := os.Stat(old); e != nil {
		t.Fatalf("preview mutated disk: %v", e)
	}
}

func TestApplyMergesOneWoWFieldLevel(t *testing.T) {
	root := t.TempDir()
	svPath := filepath.Join(root, "WTF", "Account", "A", "SavedVariables", "OneWoW.lua")
	if e := os.MkdirAll(filepath.Dir(svPath), 0700); e != nil {
		t.Fatal(e)
	}
	localLua := `OneWoWDB = {
	["profiles"] = { ["Default"] = { ["scale"] = 1 } },
	["deviceCache"] = { ["host"] = "mac-local" },
}`
	remoteLua := `OneWoWDB = {
	["profiles"] = { ["Default"] = { ["scale"] = 2 } },
	["deviceCache"] = { ["host"] = "win-remote" },
}`
	if e := os.WriteFile(svPath, []byte(localLua), 0600); e != nil {
		t.Fatal(e)
	}
	_, e := Apply(root, Version{ID: "v-merge", Files: []File{{
		Path:    "WTF/Account/A/SavedVariables/OneWoW.lua",
		Addon:   "OneWoW",
		Scope:   "account",
		Content: remoteLua,
	}}})
	if e != nil {
		t.Fatal(e)
	}
	got, e := os.ReadFile(svPath)
	if e != nil {
		t.Fatal(e)
	}
	s := string(got)
	if !strings.Contains(s, "mac-local") {
		t.Fatalf("expected protected local deviceCache to be preserved, got:\n%s", s)
	}
	if !strings.Contains(s, "2") {
		t.Fatalf("expected whitelisted remote profile scale=2 to be applied, got:\n%s", s)
	}
}
