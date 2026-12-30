package macro

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Scope string

const (
	Account   Scope = "account"
	Character Scope = "character"
)

type File struct {
	Path  string `json:"path"`
	Scope Scope  `json:"scope"`
	Hash  string `json:"hash"`
	Size  int64  `json:"size"`
}
type Inventory struct {
	Root  string `json:"root"`
	Files []File `json:"files"`
}

// Scan discovers WoW macro cache files without modifying the installation.
func Scan(root string) (Inventory, error) {
	out := Inventory{Root: root}
	err := filepath.Walk(root, func(path string, info os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if info.IsDir() {
			if info.Name() == ".wowsync-snapshots" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.ToLower(filepath.Base(path)) != "macros-cache.txt" {
			return nil
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		low := strings.ToLower(filepath.ToSlash(rel))
		scope := Account
		if strings.Contains(low, "/realm/") {
			scope = Character
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		h := sha256.Sum256(b)
		out.Files = append(out.Files, File{Path: rel, Scope: scope, Hash: hex.EncodeToString(h[:]), Size: int64(len(b))})
		return nil
	})
	return out, err
}
func Read(root string, f File) ([]byte, error) {
	rel := filepath.Clean(filepath.FromSlash(f.Path))
	if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return nil, fmt.Errorf("unsafe macro path")
	}
	return os.ReadFile(filepath.Join(root, rel))
}

// Write safely replaces a macro file after validating its relative path.
func Write(root string, f File, data []byte) error {
	rel := filepath.Clean(filepath.FromSlash(f.Path))
	if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe macro path")
	}
	dst := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	tmp := dst + ".wowsync.tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
