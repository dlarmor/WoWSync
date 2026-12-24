package plan

import "github.com/dlarmor/WoWSync/internal/model"

type ConflictRecord struct {
	Path, Base, Local, Remote string
	Scope                     model.Scope
}

func Conflicts(base, local, remote model.Inventory) []ConflictRecord {
	bm, lm, rm := index(base), index(local), index(remote)
	var out []ConflictRecord
	for p, b := range bm {
		l, lo := lm[p]
		r, ro := rm[p]
		if lo && ro && l.Sha256 != b.Sha256 && r.Sha256 != b.Sha256 && l.Sha256 != r.Sha256 {
			out = append(out, ConflictRecord{p, b.Sha256, l.Sha256, r.Sha256, l.Scope})
		}
	}
	return out
}
func index(i model.Inventory) map[string]model.File {
	m := map[string]model.File{}
	for _, f := range i.Files {
		m[f.Path] = f
	}
	return m
}
