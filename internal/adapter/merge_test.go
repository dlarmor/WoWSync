package adapter

import (
	"errors"
	"github.com/dlarmor/WoWSync/internal/model"
	"strings"
	"testing"
)

func TestMergeOneWoWAccountAndMigration(t *testing.T) {
	localLua := `OneWoWDB = {
	["schemaVersion"] = 2,
	["deviceCache"] = { ["gpu"] = "M3" },
	["profiles"] = { ["Default"] = { ["scale"] = 1 } },
	["char"] = { ["Illidan-Thrall"] = { ["bagSlot"] = 16 } },
}`
	remoteLua := `OneWoWDB = {
	["schemaVersion"] = 1,
	["deviceCache"] = { ["gpu"] = "RTX4090" },
	["global"] = { ["autoRepair"] = true },
	["profiles"] = { ["Default"] = { ["scale"] = 1.15 } },
	["char"] = { ["Stormrage-Jaina"] = { ["bagSlot"] = 32 } },
}`
	merged, rep, err := MergeSavedVariables("OneWoW", model.Account, localLua, remoteLua)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(merged, `["gpu"] = "M3"`) {
		t.Fatalf("protected deviceCache overwritten:\n%s", merged)
	}
	if !strings.Contains(merged, `["autoRepair"] = true`) {
		t.Fatalf("legacy global->settings migration missing:\n%s", merged)
	}
	if !strings.Contains(merged, `["scale"] = 1.15`) {
		t.Fatalf("whitelisted profile not merged:\n%s", merged)
	}
	if strings.Contains(merged, "Stormrage-Jaina") {
		t.Fatalf("character-scoped field leaked into account merge:\n%s", merged)
	}
	if len(rep.MigratedFields) != 1 || rep.MigratedFields[0] != "global->settings" {
		t.Fatalf("unexpected migrated fields: %+v", rep.MigratedFields)
	}
}

func TestMergeSavedInstancesProtectsToonsAndChecksSchema(t *testing.T) {
	localLua := `SavedInstancesDB = {
	["DBVersion"] = 12,
	["Toons"] = { ["Thrall - Illidan"] = { ["Level"] = 80 } },
	["Indicators"] = { ["D1"] = { ["Text"] = "old" } },
}`
	remoteLua := `SavedInstancesDB = {
	["DBVersion"] = 12,
	["Toons"] = { ["Other - Realm"] = { ["Level"] = 70 } },
	["ShowHints"] = true,
	["Indicators"] = { ["D1"] = { ["Text"] = "new" } },
}`
	merged, _, err := MergeSavedVariables("SavedInstances", model.Account, localLua, remoteLua)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(merged, `["Thrall - Illidan"]`) || strings.Contains(merged, `["Other - Realm"]`) {
		t.Fatalf("Toons boundary violated:\n%s", merged)
	}
	if !strings.Contains(merged, `["Text"] = "new"`) || !strings.Contains(merged, `["ShowHints"] = true`) {
		t.Fatalf("whitelisted/migrated fields missing:\n%s", merged)
	}

	futureLua := `SavedInstancesDB = { ["DBVersion"] = 999 }`
	_, _, err = MergeSavedVariables("SavedInstances", model.Account, localLua, futureLua)
	if !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("expected ErrIncompatibleSchema, got %v", err)
	}
}
