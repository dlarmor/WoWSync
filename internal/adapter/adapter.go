package adapter

import (
	"github.com/dlarmor/WoWSync/internal/model"
	"path/filepath"
	"strings"
)

type Rule struct {
	Addon        string
	Names        []string
	SharedScopes []model.Scope
	Protected    []string
}
type MatchResult struct {
	Rule      Rule
	Module    string
	Scope     model.Scope
	Shareable bool
}

var Builtins = map[string]Rule{
	"OneWoW":         {Addon: "OneWoW", Names: []string{"onewow", "onewowcore", "onewow_core", "onewow_db", "onewow_directdeposit", "onewow_trackers", "onewow_characters"}, SharedScopes: []model.Scope{model.Account, model.Character}, Protected: []string{"version", "schema"}},
	"SavedInstances": {Addon: "SavedInstances", Names: []string{"savedinstances", "savedinstancesdb"}, SharedScopes: []model.Scope{model.Account, model.Character}, Protected: []string{"char", "realm"}},
}

func Match(addon string) (Rule, bool) {
	low := strings.ToLower(strings.TrimSpace(addon))
	for _, r := range Builtins {
		for _, n := range r.Names {
			if low == n {
				return r, true
			}
		}
	}
	// OneWoW publishes modules as OneWoW_<Module>.lua. Treat every
	// module with that namespace as part of the supported OneWoW family.
	if strings.HasPrefix(low, "onewow_") {
		return Builtins["OneWoW"], true
	}
	return Rule{}, false
}

// Resolve identifies a supported addon and its account/character ownership from a WoW path.
func Resolve(path, addon string) (MatchResult, bool) {
	r, ok := Match(addon)
	if !ok {
		return MatchResult{}, false
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	scope := model.Unknown
	for i, part := range parts {
		if strings.EqualFold(part, "Account") && i+2 < len(parts) {
			for j := i + 2; j < len(parts); j++ {
				if strings.EqualFold(parts[j], "SavedVariables") {
					if j >= i+4 {
						scope = model.Character
					} else if j == i+2 {
						scope = model.Account
					}
					break
				}
				if j > i+4 {
					break
				}
			}
			break
		}
	}
	module := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	share := scope == model.Account || scope == model.Character
	return MatchResult{Rule: r, Module: module, Scope: scope, Shareable: share}, true
}
