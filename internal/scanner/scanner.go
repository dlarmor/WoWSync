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
		if info.IsDir() {
			if info.Name() == ".wowsync-snapshots" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(path), ".lua") {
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
		parts := strings.Split(filepath.ToSlash(rel), "/")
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
		addon := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		out.Files = append(out.Files, model.File{Path: rel, Addon: addon, Scope: scope, Sha256: hex.EncodeToString(h.Sum(nil)), Size: n})
		return nil
	})
	return out, err
}
