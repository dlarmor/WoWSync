package plan

import "github.com/dlarmor/WoWSync/internal/model"

type Action string

const (
	Add      Action = "add"
	Modify   Action = "modify"
	Delete   Action = "delete"
	Conflict Action = "conflict"
)

type Item struct {
	Path          string
	Action        Action
	Before, After string
	Scope         model.Scope
}
type Plan struct{ Items []Item }

func Build(before, after model.Inventory) Plan {
	b := map[string]model.File{}
	a := map[string]model.File{}
	for _, f := range before.Files {
		b[f.Path] = f
	}
	for _, f := range after.Files {
		a[f.Path] = f
	}
	p := Plan{}
	for path, f := range a {
		old, ok := b[path]
		if !ok {
			p.Items = append(p.Items, Item{path, Add, "", f.Sha256, f.Scope})
		} else if old.Sha256 != f.Sha256 {
			p.Items = append(p.Items, Item{path, Modify, old.Sha256, f.Sha256, f.Scope})
		}
	}
	for path, f := range b {
		if _, ok := a[path]; !ok {
			p.Items = append(p.Items, Item{path, Delete, f.Sha256, "", f.Scope})
		}
	}
	return p
}
