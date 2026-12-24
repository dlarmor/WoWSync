package plan

import (
	"github.com/dlarmor/WoWSync/internal/model"
	"testing"
)

func TestBuild(t *testing.T) {
	p := Build(model.Inventory{Files: []model.File{{Path: "a", Sha256: "1"}, {Path: "b", Sha256: "2"}}}, model.Inventory{Files: []model.File{{Path: "a", Sha256: "3"}, {Path: "c", Sha256: "4"}}})
	if len(p.Items) != 3 {
		t.Fatal(len(p.Items))
	}
}
