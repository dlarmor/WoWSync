package syncserver

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Apply writes a downloaded version below root after creating a recoverable snapshot.
func Apply(root string, v Version) (string, error) { return ApplyWithDeletes(root, v, false) }

// ApplyWithDeletes applies a version and, when confirmed, removes only managed WoW files absent from it.
func ApplyWithDeletes(root string, v Version, deleteMissing bool) (string, error) {
	snap, err := snapshotTree(root)
	if err != nil {
		return "", err
	}
	desired := make(map[string]bool, len(v.Files))
	for _, f := range v.Files {
		desired[filepath.Clean(filepath.FromSlash(f.Path))] = true
		rel := filepath.Clean(filepath.FromSlash(f.Path))
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			return snap, fmt.Errorf("unsafe path %q", f.Path)
		}
		dst := filepath.Join(root, rel)
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return snap, err
		}
		tmp := dst + ".wowsync.tmp"
		if err = os.WriteFile(tmp, []byte(f.Content), 0600); err != nil {
			return snap, err
		}
		if err = os.Rename(tmp, dst); err != nil {
			return snap, err
		}
	}
	if deleteMissing {
		if err := deleteManagedMissing(root, desired); err != nil {
			return snap, err
		}
	}
	return snap, nil
}

func deleteManagedMissing(root string, desired map[string]bool) error {
	return filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if p == filepath.Join(root, ".wowsync-snapshots") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return e
		}
		rel = filepath.Clean(rel)
		if !strings.HasPrefix(filepath.ToSlash(rel), "WTF/") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(rel))
		if ext != ".lua" && ext != ".txt" {
			return nil
		}
		if desired[rel] {
			return nil
		}
		return os.Remove(p)
	})
}

func snapshotTree(root string) (string, error) {
	dir := filepath.Join(root, ".wowsync-snapshots", time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	err := filepath.Walk(root, func(p string, info os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if info.IsDir() || strings.Contains(p, filepath.Join(root, ".wowsync-snapshots")) {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		dst := filepath.Join(dir, rel)
		if e = os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
			return e
		}
		in, e := os.Open(p)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.Create(dst)
		if e != nil {
			return e
		}
		_, e = io.Copy(out, in)
		out.Close()
		return e
	})
	return dir, err
}

// RestoreSnapshot restores every file captured in snapshot beneath root.
func RestoreSnapshot(root, snapshot string) error {
	return filepath.Walk(snapshot, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(snapshot, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(root, rel)
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		tmp := dst + ".wowsync.tmp"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if _, err = io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		if err = out.Close(); err != nil {
			return err
		}
		return os.Rename(tmp, dst)
	})
}
