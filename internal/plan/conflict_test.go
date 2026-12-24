package plan

import (
	"github.com/dlarmor/WoWSync/internal/model"
	"testing"
)

func TestConflicts(t *testing.T) {
	f := func(h string) model.Inventory { return model.Inventory{Files: []model.File{{Path: "x", Sha256: h}}} }
	if len(Conflicts(f("a"), f("b"), f("c"))) != 1 {
		t.Fatal("expected conflict")
	}
	if len(Conflicts(f("a"), f("b"), f("b"))) != 0 {
		t.Fatal("unexpected conflict")
	}
}
