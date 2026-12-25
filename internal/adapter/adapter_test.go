package adapter

import (
	"github.com/dlarmor/WoWSync/internal/model"
	"testing"
)

func TestResolveSupportedAddons(t *testing.T) {
	r, ok := Resolve("WTF/Account/A/SavedVariables/SavedInstances.lua", "SavedInstances")
	if !ok || r.Scope != model.Account || !r.Shareable {
		t.Fatalf("%+v", r)
	}
	r, ok = Resolve("WTF/Account/A/Realm/Char/SavedVariables/OneWoW.lua", "OneWoWCore")
	if !ok || r.Scope != model.Character {
		t.Fatalf("%+v", r)
	}
}
func TestUnknownAddon(t *testing.T) {
	if _, ok := Resolve("x.lua", "Other"); ok {
		t.Fatal("unexpected match")
	}
}
