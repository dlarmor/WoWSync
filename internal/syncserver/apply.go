package syncserver

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/dlarmor/WoWSync/internal/adapter"
	"github.com/dlarmor/WoWSync/internal/model"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DeletePlan summarizes what ApplyWithDeletes would add, modify, or delete.
type DeletePlan struct {
	Add    []string `json:"add"`
	Modify []string `json:"modify"`
	Delete []string `json:"delete"`
}

// AuditEntry records every apply, delete, or restore operation for auditability.
type AuditEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Action    string    `json:"action"`
	VersionID string    `json:"versionId,omitempty"`
	Snapshot  string    `json:"snapshot,omitempty"`
	Deleted   []string  `json:"deleted,omitempty"`
}

// PreviewApply inspects managed files beneath root against v without mutating disk.
func PreviewApply(root string, v Version) (DeletePlan, error) {
	p := DeletePlan{Add: []string{}, Modify: []string{}, Delete: []string{}}
	desired := make(map[string]File, len(v.Files))
	for _, f := range v.Files {
		rel := filepath.ToSlash(filepath.Clean(filepath.FromSlash(f.Path)))
		if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(f.Path) {
			return p, fmt.Errorf("unsafe path %q", f.Path)
		}
		desired[rel] = f
		dst := filepath.Join(root, filepath.FromSlash(rel))
		b, err := os.ReadFile(dst)
		if os.IsNotExist(err) {
			p.Add = append(p.Add, rel)
			continue
		}
		if err != nil {
			return p, err
		}
		sum := sha256.Sum256(b)
		localHash := hex.EncodeToString(sum[:])
		wantHash := f.Hash
		if wantHash == "" {
			wsum := sha256.Sum256([]byte(f.Content))
			wantHash = hex.EncodeToString(wsum[:])
		}
		if localHash != wantHash {
			p.Modify = append(p.Modify, rel)
		}
	}
	err := walkManagedFiles(root, func(rel string) error {
		if _, ok := desired[rel]; !ok {
			p.Delete = append(p.Delete, rel)
		}
		return nil
	})
	sort.Strings(p.Add)
	sort.Strings(p.Modify)
	sort.Strings(p.Delete)
	return p, err
}

func walkManagedFiles(root string, fn func(rel string) error) error {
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
		slash := filepath.ToSlash(filepath.Clean(rel))
		if !strings.HasPrefix(slash, "WTF/") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(slash))
		if ext != ".lua" && ext != ".txt" {
			return nil
		}
		return fn(slash)
	})
}

func isAccountSavedVariablesPath(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, part := range parts {
		if strings.EqualFold(part, "Account") {
			return i+2 < len(parts) && strings.EqualFold(parts[i+2], "SavedVariables")
		}
	}
	return false
}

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
		content, err := resolveApplyContent(dst, f)
		if err != nil {
			return snap, err
		}
		tmp := dst + ".wowsync.tmp"
		if err = os.WriteFile(tmp, []byte(content), 0600); err != nil {
			return snap, err
		}
		if err = os.Rename(tmp, dst); err != nil {
			return snap, err
		}
	}
	// Canonical plugin configurations are projected to every matching local path.
	for _, f := range v.Files {
		if f.SyncKey == "" || strings.HasSuffix(f.SyncKey, ":public") || !strings.Contains(f.SyncKey, ":character:") {
			continue
		}
		var targets []string
		_ = filepath.Walk(root, func(p string, info os.FileInfo, e error) error {
			if e != nil || info == nil || info.IsDir() {
				return e
			}
			rel, _ := filepath.Rel(root, p)
			if !isAccountSavedVariablesPath(rel) || !strings.EqualFold(filepath.Base(p), f.Addon+filepath.Ext(f.Path)) {
				return nil
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			for i, part := range parts {
				if strings.EqualFold(part, "Account") && i+4 < len(parts) && strings.EqualFold(parts[i+4], "SavedVariables") {
					key := "plugin:" + strings.ToLower(f.Addon) + ":character:" + parts[i+2] + ":" + parts[i+3]
					if key == f.SyncKey {
						targets = append(targets, rel)
					}
					break
				}
			}
			return nil
		})
		for _, rel := range targets {
			dst := filepath.Join(root, rel)
			content, e := resolveApplyContent(dst, f)
			if e != nil {
				return snap, e
			}
			tmp := dst + ".wowsync.tmp"
			if e = os.WriteFile(tmp, []byte(content), 0600); e != nil {
				return snap, e
			}
			if e = os.Rename(tmp, dst); e != nil {
				return snap, e
			}
		}
	}
	// Public plugin configuration is projected to every local account copy.
	for _, f := range v.Files {
		if f.SyncKey == "" || !strings.HasSuffix(f.SyncKey, ":public") {
			continue
		}
		var targets []string
		_ = filepath.Walk(root, func(p string, info os.FileInfo, e error) error {
			if e != nil || info == nil || info.IsDir() {
				return e
			}
			rel, _ := filepath.Rel(root, p)
			if isAccountSavedVariablesPath(rel) && strings.EqualFold(filepath.Base(p), f.Addon+filepath.Ext(f.Path)) {
				targets = append(targets, rel)
			}
			return nil
		})
		for _, rel := range targets {
			dst := filepath.Join(root, rel)
			content, e := resolveApplyContent(dst, f)
			if e != nil {
				return snap, e
			}
			tmp := dst + ".wowsync.tmp"
			if e = os.WriteFile(tmp, []byte(content), 0600); e != nil {
				return snap, e
			}
			if e = os.Rename(tmp, dst); e != nil {
				return snap, e
			}
		}
	}
	if deleteMissing {
		deleted, err := deleteManagedMissing(root, desired)
		if err != nil {
			return snap, err
		}
		_ = RecordAudit(root, AuditEntry{
			Timestamp: time.Now().UTC(),
			Action:    "delete",
			VersionID: v.ID,
			Snapshot:  snap,
			Deleted:   deleted,
		})
	} else {
		_ = RecordAudit(root, AuditEntry{
			Timestamp: time.Now().UTC(),
			Action:    "apply",
			VersionID: v.ID,
			Snapshot:  snap,
		})
	}
	return snap, nil
}

// resolveApplyContent performs field-level Lua merging for supported addons when a local file exists.
func resolveApplyContent(dst string, f File) (string, error) {
	if !strings.EqualFold(filepath.Ext(f.Path), ".lua") {
		return f.Content, nil
	}
	localBytes, err := os.ReadFile(dst)
	if err != nil || len(strings.TrimSpace(string(localBytes))) == 0 {
		return f.Content, nil
	}
	addonName := f.Addon
	if rule, ok := adapter.Match(addonName); ok {
		addonName = rule.Addon
	} else if rule, ok := adapter.Match(f.Path); ok {
		addonName = rule.Addon
	}
	if _, ok := adapter.Policies[addonName]; !ok {
		return f.Content, nil
	}
	scope := model.Scope(f.Scope)
	if scope == "" {
		scope = model.Account
	}
	merged, _, merr := adapter.MergeSavedVariables(addonName, scope, string(localBytes), f.Content)
	if merr != nil {
		if errors.Is(merr, adapter.ErrIncompatibleSchema) {
			return "", fmt.Errorf("field-level merge %s: %w", f.Path, merr)
		}
		return f.Content, nil
	}
	if normalized, perr := adapter.ParseSavedVars(string(localBytes)); perr == nil && normalized.Format() == merged {
		return string(localBytes), nil
	}
	return merged, nil
}

func deleteManagedMissing(root string, desired map[string]bool) ([]string, error) {
	var deleted []string
	err := walkManagedFiles(root, func(slash string) error {
		rel := filepath.FromSlash(slash)
		if desired[rel] {
			return nil
		}
		if err := os.Remove(filepath.Join(root, rel)); err != nil {
			return err
		}
		deleted = append(deleted, slash)
		return nil
	})
	sort.Strings(deleted)
	return deleted, err
}

// RecordAudit appends an AuditEntry to .wowsync-snapshots/audit.log.
func RecordAudit(root string, entry AuditEntry) error {
	dir := filepath.Join(root, ".wowsync-snapshots")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "audit.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

// ReadAudit returns all recorded AuditEntry records from .wowsync-snapshots/audit.log.
func ReadAudit(root string) ([]AuditEntry, error) {
	f, err := os.Open(filepath.Join(root, ".wowsync-snapshots", "audit.log"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var entries []AuditEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e AuditEntry
		if err := json.Unmarshal([]byte(line), &e); err == nil {
			entries = append(entries, e)
		}
	}
	return entries, sc.Err()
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
	err := filepath.Walk(snapshot, func(p string, info os.FileInfo, err error) error {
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
	if err == nil {
		_ = RecordAudit(root, AuditEntry{
			Timestamp: time.Now().UTC(),
			Action:    "restore",
			Snapshot:  snapshot,
		})
	}
	return err
}
