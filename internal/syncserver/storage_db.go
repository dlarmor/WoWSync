package syncserver

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const CurrentSchemaVersion = 3

// Migration describes a versioned schema migration for SQL deployments.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// SQLSchemaMigrations returns idempotent DDL statements for PostgreSQL/SQLite compatible deployments.
func SQLSchemaMigrations() []Migration {
	return []Migration{
		{
			Version: 1,
			Name:    "create_core_tables",
			SQL: `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS users (id TEXT PRIMARY KEY, name TEXT NOT NULL, salt TEXT, password_hash TEXT, created_at TEXT);
CREATE TABLE IF NOT EXISTS spaces (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS space_members (space_id TEXT NOT NULL, user_id TEXT NOT NULL, role TEXT NOT NULL, PRIMARY KEY (space_id, user_id));`,
		},
		{
			Version: 2,
			Name:    "create_auth_and_devices",
			SQL: `CREATE TABLE IF NOT EXISTS devices (user_id TEXT NOT NULL, device_id TEXT NOT NULL, name TEXT NOT NULL, revoked INTEGER NOT NULL DEFAULT 0, created_at TEXT, last_seen_at TEXT, revoked_at TEXT, PRIMARY KEY (user_id, device_id));
CREATE TABLE IF NOT EXISTS tokens (token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, device_id TEXT NOT NULL, refresh_hash TEXT, expires_at TEXT, refresh_until TEXT, revoked INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS invites (id TEXT PRIMARY KEY, space_id TEXT NOT NULL, inviter_id TEXT NOT NULL, invitee_id TEXT NOT NULL, role TEXT NOT NULL, status TEXT NOT NULL, created_at TEXT);`,
		},
		{
			Version: 3,
			Name:    "create_versions_and_blobs",
			SQL: `CREATE TABLE IF NOT EXISTS versions (id TEXT PRIMARY KEY, space_id TEXT NOT NULL, device_id TEXT NOT NULL, base_json TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS version_files (version_id TEXT NOT NULL, path TEXT NOT NULL, scope TEXT NOT NULL, addon TEXT NOT NULL, blob_hash TEXT NOT NULL, PRIMARY KEY (version_id, path));
CREATE TABLE IF NOT EXISTS blobs (hash TEXT PRIMARY KEY, content BLOB NOT NULL);`,
		},
	}
}

// MigrateDB applies all pending SQLSchemaMigrations to an open database/sql connection.
func MigrateDB(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	for _, m := range SQLSchemaMigrations() {
		var count int
		if err := db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.Version).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := db.Exec(m.SQL); err != nil {
			return fmt.Errorf("migration %d (%s): %w", m.Version, m.Name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, m.Version, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return nil
}

// DurableDBPersistence implements Persistence using an fsynced WAL, snapshot checkpoint,
// and content-addressed blob store under Dir. Safe across restarts and concurrent requests.
type DurableDBPersistence struct {
	Dir string
	mu  sync.Mutex
}

func (p *DurableDBPersistence) schemaPath() string   { return filepath.Join(p.Dir, "schema_version") }
func (p *DurableDBPersistence) walPath() string      { return filepath.Join(p.Dir, "wal.log") }
func (p *DurableDBPersistence) snapshotPath() string { return filepath.Join(p.Dir, "snapshot.json") }
func (p *DurableDBPersistence) blobsDir() string     { return filepath.Join(p.Dir, "blobs") }

func (p *DurableDBPersistence) ensureLayout() error {
	if err := os.MkdirAll(p.blobsDir(), 0700); err != nil {
		return err
	}
	if _, err := os.Stat(p.schemaPath()); os.IsNotExist(err) {
		return os.WriteFile(p.schemaPath(), []byte(fmt.Sprintf("%d\n", CurrentSchemaVersion)), 0600)
	}
	return nil
}

func (p *DurableDBPersistence) Load(s *Store) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.ensureLayout(); err != nil {
		return err
	}
	if b, err := os.ReadFile(p.snapshotPath()); err == nil {
		var snap storeSnapshot
		if err := json.Unmarshal(b, &snap); err != nil {
			return err
		}
		if err := p.hydrateBlobs(&snap); err != nil {
			return err
		}
		applySnapshotToStore(s, snap)
	} else if !os.IsNotExist(err) {
		return err
	}

	// Replay any WAL records written after the last checkpoint.
	f, err := os.Open(p.walPath())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 32*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var snap storeSnapshot
		if err := json.Unmarshal([]byte(line), &snap); err != nil {
			return err
		}
		if err := p.hydrateBlobs(&snap); err != nil {
			return err
		}
		applySnapshotToStore(s, snap)
	}
	return sc.Err()
}

func (p *DurableDBPersistence) Save(s *Store) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.ensureLayout(); err != nil {
		return err
	}
	snap := snapshotFromStore(s)
	if err := p.externalizeBlobs(&snap); err != nil {
		return err
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return err
	}

	// Append to fsynced WAL first, then atomically update snapshot checkpoint.
	wf, err := os.OpenFile(p.walPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := wf.Write(append(b, '\n')); err != nil {
		wf.Close()
		return err
	}
	if err := wf.Sync(); err != nil {
		wf.Close()
		return err
	}
	if err := wf.Close(); err != nil {
		return err
	}

	tmp := p.snapshotPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.snapshotPath()); err != nil {
		return err
	}
	// Truncate WAL after successful checkpoint.
	return os.WriteFile(p.walPath(), nil, 0600)
}

func (p *DurableDBPersistence) externalizeBlobs(snap *storeSnapshot) error {
	storeFile := func(f *File) error {
		if f.Content == "" {
			return nil
		}
		sum := sha256.Sum256([]byte(f.Content))
		h := hex.EncodeToString(sum[:])
		if f.Hash == "" {
			f.Hash = h
		}
		f.BlobHash = h
		blobPath := filepath.Join(p.blobsDir(), h)
		if _, err := os.Stat(blobPath); os.IsNotExist(err) {
			tmp := blobPath + ".tmp"
			if err := os.WriteFile(tmp, []byte(f.Content), 0600); err != nil {
				return err
			}
			if err := os.Rename(tmp, blobPath); err != nil {
				return err
			}
		}
		f.Content = ""
		return nil
	}
	for sp, vs := range snap.Versions {
		for vi := range vs {
			for fi := range vs[vi].Files {
				if err := storeFile(&vs[vi].Files[fi]); err != nil {
					return err
				}
			}
		}
		snap.Versions[sp] = vs
	}
	for sp, v := range snap.Latest {
		for fi := range v.Files {
			if err := storeFile(&v.Files[fi]); err != nil {
				return err
			}
		}
		snap.Latest[sp] = v
	}
	return nil
}

func (p *DurableDBPersistence) hydrateBlobs(snap *storeSnapshot) error {
	loadFile := func(f *File) error {
		key := f.BlobHash
		if key == "" {
			key = f.Hash
		}
		if f.Content != "" || key == "" {
			return nil
		}
		b, err := os.ReadFile(filepath.Join(p.blobsDir(), key))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		f.Content = string(b)
		return nil
	}
	for sp, vs := range snap.Versions {
		for vi := range vs {
			for fi := range vs[vi].Files {
				if err := loadFile(&vs[vi].Files[fi]); err != nil {
					return err
				}
			}
		}
		snap.Versions[sp] = vs
	}
	for sp, v := range snap.Latest {
		for fi := range v.Files {
			if err := loadFile(&v.Files[fi]); err != nil {
				return err
			}
		}
		snap.Latest[sp] = v
	}
	return nil
}

// NewStoreWithBackend creates a Store backed by any Persistence implementation.
func NewStoreWithBackend(backend Persistence, path, token string) (*Store, error) {
	s := NewStore()
	s.Path = path
	s.Token = token
	s.backend = backend
	if err := backend.Load(s); err != nil {
		return nil, err
	}
	if s.versions == nil {
		s.versions = map[string][]Version{}
	}
	if s.latest == nil {
		s.latest = map[string]Version{}
	}
	if s.Users == nil {
		s.Users = map[string]User{}
	}
	if s.Spaces == nil {
		s.Spaces = map[string]Space{}
	}
	if s.Tokens == nil {
		s.Tokens = map[string]string{}
	}
	s.ensureAuthMaps()
	return s, nil
}

// MigrateJSONToDB migrates an existing JSONPersistence file into a DurableDBPersistence directory.
func MigrateJSONToDB(jsonPath, dbDir string) error {
	s := NewPersistentStore(jsonPath, "")
	db := &DurableDBPersistence{Dir: dbDir}
	return db.Save(s)
}

// BackupDataDir creates a gzipped tar archive of a JSON file or DurableDB directory.
func BackupDataDir(srcPath, archivePath string) error {
	if err := os.MkdirAll(filepath.Dir(archivePath), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(archivePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	gw := gzip.NewWriter(out)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	base := srcPath
	if !info.IsDir() {
		base = filepath.Dir(srcPath)
	}
	return filepath.Walk(srcPath, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		hdr, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if fi.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}

// RestoreDataDir extracts a backup archive created by BackupDataDir into dstDir.
func RestoreDataDir(archivePath, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0700); err != nil {
		return err
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		rel := filepath.Clean(filepath.FromSlash(hdr.Name))
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			return fmt.Errorf("unsafe archive path %q", hdr.Name)
		}
		target := filepath.Join(dstDir, rel)
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
	}
	return nil
}
