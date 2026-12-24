package adapter

import (
	"github.com/dlarmor/WoWSync/internal/model"
	"strings"
)

type Rule struct {
	Addon        string
	Names        []string
	SharedScopes []model.Scope
	Protected    []string
}

var Builtins = map[string]Rule{
	"OneWoW":         {Addon: "OneWoW", Names: []string{"onewow", "onewowcore"}, SharedScopes: []model.Scope{model.Account, model.Character}},
	"SavedInstances": {Addon: "SavedInstances", Names: []string{"savedinstances"}, SharedScopes: []model.Scope{model.Account, model.Character}},
}

func Match(addon string) (Rule, bool) {
	low := strings.ToLower(addon)
	for _, r := range Builtins {
		for _, n := range r.Names {
			if low == n {
				return r, true
			}
		}
	}
	return Rule{}, false
}
