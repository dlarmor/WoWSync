package macro

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanScopesAndSafeWrite(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "WTF", "Account", "A", "SavedVariables")
	_ = os.MkdirAll(p, 0700)
	account := filepath.Join(root, "WTF", "Account", "A", "macros-cache.txt")
	if e := os.MkdirAll(filepath.Dir(account), 0700); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(account, []byte("ACCOUNT"), 0600)
	char := filepath.Join(root, "WTF", "Account", "A", "Realm", "Char", "macros-cache.txt")
	os.MkdirAll(filepath.Dir(char), 0700)
	os.WriteFile(char, []byte("CHAR"), 0600)
	inv, e := Scan(root)
	if e != nil || len(inv.Files) != 2 {
		t.Fatal(e, len(inv.Files))
	}
	if inv.Files[0].Scope == inv.Files[1].Scope {
		t.Fatal("scopes not separated")
	}
	if e = Write(root, inv.Files[0], []byte("NEW")); e != nil {
		t.Fatal(e)
	}
	if _, e = Read(root, File{Path: "../../bad"}); e == nil {
		t.Fatal("unsafe path accepted")
	}
}
