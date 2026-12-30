package adapter

import (
	"errors"
	"fmt"
	"github.com/dlarmor/WoWSync/internal/model"
	"sort"
)

var ErrIncompatibleSchema = errors.New("remote SavedVariables schema version is newer than supported")

// MergePolicy defines field-level whitelists, protected fields, character-scoped fields, and schema bounds.
type MergePolicy struct {
	Addon              string
	MaxSupportedSchema int64
	AccountWhitelist   map[string]bool
	CharacterWhitelist map[string]bool
	ProtectedFields    map[string]bool
	SchemaField        string
}

// MergeReport summarizes field-level merge decisions for auditing and UI display.
type MergeReport struct {
	Addon           string   `json:"addon"`
	AppliedFields   []string `json:"appliedFields"`
	PreservedFields []string `json:"preservedFields"`
	MigratedFields  []string `json:"migratedFields"`
	SkippedFields   []string `json:"skippedFields"`
}

var Policies = map[string]MergePolicy{
	"OneWoW": {
		Addon:              "OneWoW",
		MaxSupportedSchema: 2,
		SchemaField:        "schemaVersion",
		AccountWhitelist: map[string]bool{
			"profiles": true,
			"settings": true,
			"global":   true,
			"classes":  true,
			"specs":    true,
			"presets":  true,
			"chars":    true,
			"realms":   true,
			"ui":       true,
			"modules":  true,
			"filters":  true,
			"layout":   true,
		},
		CharacterWhitelist: map[string]bool{
			"char":        true,
			"characters":  true,
			"profileKeys": true,
		},
		ProtectedFields: map[string]bool{
			"version":       true,
			"schema":        true,
			"schemaVersion": true,
			"deviceCache":   true,
			"lastLogin":     true,
		},
	},
	"SavedInstances": {
		Addon:              "SavedInstances",
		MaxSupportedSchema: 12,
		SchemaField:        "DBVersion",
		AccountWhitelist: map[string]bool{
			"Indicators":  true,
			"Tooltip":     true,
			"Quest":       true,
			"MinimapIcon": true,
			"Progress":    true,
			"Categories":  true,
			"Custom":      true,
		},
		CharacterWhitelist: map[string]bool{
			"char": true,
		},
		ProtectedFields: map[string]bool{
			"Toons":           true,
			"realm":           true,
			"DBVersion":       true,
			"History":         true,
			"DailyResetTime":  true,
			"WeeklyResetTime": true,
		},
	},
}

// MergeSavedVariables performs field-level merging between local and remote Lua SavedVariables,
// respecting field whitelists, account/character boundaries, protected fields, and schema migrations.
func MergeSavedVariables(addon string, scope model.Scope, localLua, remoteLua string) (string, MergeReport, error) {
	r, ok := Match(addon)
	if !ok {
		return "", MergeReport{}, fmt.Errorf("unsupported addon %q", addon)
	}
	policy, ok := Policies[r.Addon]
	if !ok {
		return "", MergeReport{}, fmt.Errorf("no merge policy for %q", r.Addon)
	}
	localSV, err := ParseSavedVars(localLua)
	if err != nil {
		return "", MergeReport{}, fmt.Errorf("parse local lua: %w", err)
	}
	remoteSV, err := ParseSavedVars(remoteLua)
	if err != nil {
		return "", MergeReport{}, fmt.Errorf("parse remote lua: %w", err)
	}

	report := MergeReport{Addon: r.Addon}
	for _, varName := range remoteSV.Order {
		remTable, isTable := remoteSV.Vars[varName].(*LuaTable)
		if !isTable {
			continue
		}
		migrateLegacyFields(r.Addon, remTable, &report)

		if sv, hasSchema := remTable.Get(policy.SchemaField); hasSchema {
			if n, ok := asInt64(sv); ok && policy.MaxSupportedSchema > 0 && n > policy.MaxSupportedSchema {
				return "", report, fmt.Errorf("%w: %s=%d > %d", ErrIncompatibleSchema, policy.SchemaField, n, policy.MaxSupportedSchema)
			}
		}

		locVal, exists := localSV.Vars[varName]
		var locTable *LuaTable
		if exists {
			if lt, ok := locVal.(*LuaTable); ok {
				locTable = lt.Clone()
			}
		}
		if locTable == nil {
			locTable = &LuaTable{}
			localSV.Order = append(localSV.Order, varName)
		}

		for _, entry := range remTable.Entries {
			key, ok := entry.Key.(string)
			if !ok {
				continue
			}
			if policy.ProtectedFields[key] {
				report.PreservedFields = append(report.PreservedFields, varName+"."+key)
				continue
			}
			allowed := policy.AccountWhitelist[key]
			if scope == model.Character && policy.CharacterWhitelist[key] {
				allowed = true
			}
			if !allowed {
				report.SkippedFields = append(report.SkippedFields, varName+"."+key)
				continue
			}
			if lv, exists := locTable.Get(key); exists {
				if lt, ok := lv.(*LuaTable); ok {
					if rt, ok := entry.Value.(*LuaTable); ok {
						locTable.Set(key, mergeLuaTables(lt, rt))
						report.AppliedFields = append(report.AppliedFields, varName+"."+key)
						continue
					}
				}
			}
			locTable.Set(key, cloneLuaValue(entry.Value))
			report.AppliedFields = append(report.AppliedFields, varName+"."+key)
		}
		localSV.Vars[varName] = locTable
	}

	sort.Strings(report.AppliedFields)
	sort.Strings(report.PreservedFields)
	sort.Strings(report.MigratedFields)
	sort.Strings(report.SkippedFields)
	return localSV.Format(), report, nil
}

func mergeLuaTables(local, remote *LuaTable) *LuaTable {
	out := local.Clone()
	for _, e := range remote.Entries {
		k, ok := e.Key.(string)
		if !ok {
			continue
		}
		if lv, exists := out.Get(k); exists {
			if lt, ok := lv.(*LuaTable); ok {
				if rt, ok := e.Value.(*LuaTable); ok {
					out.Set(k, mergeLuaTables(lt, rt))
					continue
				}
			}
		}
		out.Set(k, cloneLuaValue(e.Value))
	}
	return out
}

func migrateLegacyFields(addon string, t *LuaTable, report *MergeReport) {
	switch addon {
	case "SavedInstances":
		if hints, ok := t.Get("ShowHints"); ok {
			var tt *LuaTable
			if existing, hasTT := t.Get("Tooltip"); hasTT {
				if existingT, ok := existing.(*LuaTable); ok {
					tt = existingT
				}
			}
			if tt == nil {
				tt = &LuaTable{}
			}
			if _, has := tt.Get("ShowHints"); !has {
				tt.Set("ShowHints", cloneLuaValue(hints))
				t.Set("Tooltip", tt)
				report.MigratedFields = append(report.MigratedFields, "ShowHints->Tooltip.ShowHints")
			}
			t.Delete("ShowHints")
		}
	}
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case float64:
		return int64(x), true
	default:
		return 0, false
	}
}
