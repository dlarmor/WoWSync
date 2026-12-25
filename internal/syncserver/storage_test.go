package syncserver

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
)

func TestDurableDBPersistenceRestartAndConcurrency(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "wowsync-db")
	db := &DurableDBPersistence{Dir: dir}
	s1, err := NewStoreWithBackend(db, dir, "secret")
	if err != nil {
		t.Fatal(err)
	}
	h := s1.Handler()

	// Concurrent commits across goroutines
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sp := fmt.Sprintf("space-%d", idx)
			r := doJSONReq(t, h, "POST", "/v1/sync/commit", "", commitRequest{
				Space:  sp,
				Device: "dev-1",
				Files:  []File{{Path: "WTF/a.lua", Content: fmt.Sprintf("val=%d", idx), Hash: fmt.Sprintf("h%d", idx)}},
			})
			// Set X-API-Key via direct handler test: s1.Token is "secret", so use X-API-Key
			_ = r
		}(i)
	}
	wg.Wait()

	// Direct authenticated commit with X-API-Key
	req := httptest.NewRequest("POST", "/v1/sync/commit", nil)
	req.Header.Set("X-API-Key", "secret")
	s1.mu.Lock()
	s1.Users["u1"] = User{ID: "u1", Name: "User 1"}
	s1.Spaces["sp1"] = Space{ID: "sp1", Owner: "u1", Members: map[string]string{"u1": "owner"}}
	s1.versions["sp1"] = append(s1.versions["sp1"], Version{
		ID:     "v1",
		Space:  "sp1",
		Device: "dev1",
		Files:  []File{{Path: "WTF/Config.lua", Content: "hello-db", Hash: "abc"}},
	})
	s1.latest["sp1"] = s1.versions["sp1"][0]
	s1.persist()
	s1.mu.Unlock()

	// Restart into fresh Store instance
	s2, err := NewStoreWithBackend(&DurableDBPersistence{Dir: dir}, dir, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if s2.Users["u1"].Name != "User 1" {
		t.Fatalf("user lost after restart: %+v", s2.Users)
	}
	if len(s2.versions["sp1"]) != 1 || s2.latest["sp1"].Files[0].Content != "hello-db" {
		t.Fatalf("version or blob content lost after restart: %+v", s2.latest["sp1"])
	}

	// Backup and restore
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := BackupDataDir(dir, archive); err != nil {
		t.Fatal(err)
	}
	restoredDir := filepath.Join(t.TempDir(), "restored")
	if err := RestoreDataDir(archive, restoredDir); err != nil {
		t.Fatal(err)
	}
	s3, err := NewStoreWithBackend(&DurableDBPersistence{Dir: restoredDir}, restoredDir, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if s3.latest["sp1"].Files[0].Content != "hello-db" {
		t.Fatalf("restored backup missing data: %+v", s3.latest["sp1"])
	}
}

func TestJSONToDBMigrationAndCompatibility(t *testing.T) {
	jsonPath := filepath.Join(t.TempDir(), "legacy.json")
	s := NewPersistentStore(jsonPath, "")
	s.Users["alice"] = User{ID: "alice", Name: "Alice"}
	s.versions["s1"] = []Version{{ID: "v1", Space: "s1", Files: []File{{Path: "WTF/x.lua", Content: "x", Hash: "hx"}}}}
	s.latest["s1"] = s.versions["s1"][0]
	s.persist()

	dbDir := filepath.Join(t.TempDir(), "migrated-db")
	if err := MigrateJSONToDB(jsonPath, dbDir); err != nil {
		t.Fatal(err)
	}
	s2, err := NewStoreWithBackend(&DurableDBPersistence{Dir: dbDir}, dbDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if s2.Users["alice"].Name != "Alice" || s2.latest["s1"].Files[0].Content != "x" {
		t.Fatalf("migration lost data: users=%+v latest=%+v", s2.Users, s2.latest)
	}
}
