package macro

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacroParseEditPreviewAndMerge(t *testing.T) {
	base := `VER 3 0000000000000001 "Heal" "Spell_Holy_Heal"
/cast Flash Heal
END
`
	local := `VER 3 0000000000000001 "Heal" "Spell_Holy_Heal"
/cast [@mouseover] Flash Heal
END
`
	remote := `VER 3 0000000000000001 "Heal" "Spell_Holy_Heal"
/cast [@focus] Flash Heal
END
VER 3 0000000000000002 "Mount" "Ability_Mount_Charger"
/use Invincible
END
`
	diff, err := PreviewMacros(local, remote)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Added) != 1 || diff.Added[0] != "Mount" {
		t.Fatalf("expected Mount added, got %+v", diff)
	}
	if len(diff.Modified) != 1 || diff.Modified[0] != "Heal" {
		t.Fatalf("expected Heal modified, got %+v", diff)
	}

	merged, conflicts, err := MergeMacros(base, local, remote, "keep-both")
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0] != "Heal" {
		t.Fatalf("expected Heal conflict, got %+v", conflicts)
	}
	if !strings.Contains(merged, `"Heal_remote"`) || !strings.Contains(merged, `"Mount"`) {
		t.Fatalf("unexpected merged macros:\n%s", merged)
	}

	edited, err := UpsertMacro(local, MacroEntry{Name: "Burst", Icon: "Spell_Fire_Fireball", Body: "/use 13\n/cast Combustion"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(edited, `"Burst"`) || !strings.Contains(edited, "/cast Combustion") {
		t.Fatalf("upsert failed:\n%s", edited)
	}
}

func TestMacroProfileIsolation(t *testing.T) {
	root := t.TempDir()
	accPath := filepath.Join(root, "WTF", "Account", "ACC1", "macros-cache.txt")
	charPath := filepath.Join(root, "WTF", "Account", "ACC1", "Realm", "Hero", "macros-cache.txt")
	_ = os.MkdirAll(filepath.Dir(accPath), 0700)
	_ = os.MkdirAll(filepath.Dir(charPath), 0700)
	_ = os.WriteFile(accPath, []byte("VER 3 0000000000000001 \"Acc\" \"Icon\"\n/say acc\nEND\n"), 0600)
	_ = os.WriteFile(charPath, []byte("VER 3 0000000000000002 \"Char\" \"Icon\"\n/say char\nEND\n"), 0600)

	accFile := File{Path: "WTF/Account/ACC1/macros-cache.txt", Scope: Account}
	charFile := File{Path: "WTF/Account/ACC1/Realm/Hero/macros-cache.txt", Scope: Character}

	if err := SaveProfile(root, accFile, "raid-acc"); err != nil {
		t.Fatal(err)
	}
	// Switching an account-only profile onto a character file must fail with ErrScopeMismatch.
	err := SwitchProfile(root, charFile, "raid-acc")
	if !errors.Is(err, ErrScopeMismatch) {
		t.Fatalf("expected ErrScopeMismatch, got %v", err)
	}

	// Updating account macro and switching back to saved account profile works.
	_ = os.WriteFile(accPath, []byte("VER 3 0000000000000001 \"Other\" \"Icon\"\n/say other\nEND\n"), 0600)
	if err := SwitchProfile(root, accFile, "raid-acc"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(accPath)
	if !strings.Contains(string(b), `"Acc"`) {
		t.Fatalf("switch profile did not restore account macro:\n%s", string(b))
	}
}
