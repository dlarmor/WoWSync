package scanner

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/dlarmor/WoWSync/internal/model"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Scan discovers SavedVariables without modifying the WoW installation.
func Scan(root string) (model.Inventory, error) {
	var out model.Inventory
	out.Root = root
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(strings.ToLower(path), ".lua") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		low := strings.ToLower(filepath.ToSlash(rel))
		if !strings.Contains(low, "savedvariables") {
			return nil
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		h := sha256.New()
		n, e := io.Copy(h, f)
		f.Close()
		if e != nil {
			return e
		}
		scope := model.Unknown
		if strings.Contains(low, "/account/") && !strings.Contains(low, "/realm/") {
			scope = model.Account
		}
		if strings.Contains(low, "/realm/") {
			scope = model.Character
		}
		addon := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		out.Files = append(out.Files, model.File{Path: rel, Addon: addon, Scope: scope, Sha256: hex.EncodeToString(h.Sum(nil)), Size: n})
		return nil
	})
	return out, err
}
