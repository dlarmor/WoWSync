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
	"OneWoW":         {Addon: "OneWoW", Names: []string{"onewow", "onewowcore", "onewow_core"}, SharedScopes: []model.Scope{model.Account, model.Character}, Protected: []string{"version", "schema"}},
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
	return Rule{}, false
}

// Resolve identifies a supported addon and its account/character ownership from a WoW path.
func Resolve(path, addon string) (MatchResult, bool) {
	r, ok := Match(addon)
	if !ok {
		return MatchResult{}, false
	}
	low := strings.ToLower(filepath.ToSlash(path))
	scope := model.Unknown
	if strings.Contains(low, "/account/") && !strings.Contains(low, "/realm/") {
		scope = model.Account
	}
	if strings.Contains(low, "/realm/") || strings.Contains(low, "/character/") {
		scope = model.Character
	}
	module := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if i := strings.Index(strings.ToLower(module), strings.ToLower(r.Addon)); i >= 0 {
		module = module[i:]
	}
	share := scope == model.Account || scope == model.Character
	return MatchResult{Rule: r, Module: module, Scope: scope, Shareable: share}, true
}
