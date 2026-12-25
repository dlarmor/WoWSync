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
func Apply(root string, v Version) (string, error) {
	snap, err := snapshotTree(root)
	if err != nil {
		return "", err
	}
	for _, f := range v.Files {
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
	return snap, nil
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
