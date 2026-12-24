package adapter

import "github.com/dlarmor/WoWSync/internal/model"

type Rule struct {
	Addon        string
	SharedScopes []model.Scope
	Protected    []string
}

var Builtins = map[string]Rule{
	"OneWoW":         {Addon: "OneWoW", SharedScopes: []model.Scope{model.Account, model.Character}},
	"SavedInstances": {Addon: "SavedInstances", SharedScopes: []model.Scope{model.Account, model.Character}},
}
