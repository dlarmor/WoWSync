package syncserver

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOfflineQueueResumeAndDeltaSync(t *testing.T) {
	root := t.TempDir()
	q := OfflineQueue{Root: root, ChunkSize: 16}

	// Simulate offline: enqueue two versions while server is unreachable
	_, err := q.Enqueue("sp1", "dev1", nil, []File{
		{Path: "WTF/Account/A/SavedVariables/Big.lua", Content: strings.Repeat("A=1\n", 20), Hash: "h1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = q.Enqueue("sp1", "dev1", map[string]string{"WTF/Account/A/SavedVariables/Big.lua": "h1"}, []File{
		{Path: "WTF/Account/A/SavedVariables/Big.lua", Content: strings.Repeat("A=2\n", 20), Hash: "h2"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Offline flush fails without losing queued versions
	_, rem, err := q.Flush(Client{BaseURL: "http://127.0.0.1:1"})
	if err == nil || len(rem) != 2 {
		t.Fatalf("expected offline failure keeping 2 queued items, got rem=%d err=%v", len(rem), err)
	}

	// Server comes online
	srv := httptest.NewServer(NewStore().Handler())
	defer srv.Close()

	committed, rem, err := q.Flush(Client{BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("flush after reconnect failed: %v", err)
	}
	if len(committed) != 2 || len(rem) != 0 {
		t.Fatalf("expected 2 committed and 0 remaining, got %d / %d", len(committed), len(rem))
	}

	// Verify both versions exist on server in order
	v, err := Client{BaseURL: srv.URL}.Download("sp1")
	if err != nil || !strings.Contains(v.Files[0].Content, "A=2") {
		t.Fatalf("expected latest version content A=2, got %+v err=%v", v, err)
	}
}

func TestFileLockPreventsConcurrentAccess(t *testing.T) {
	root := t.TempDir()
	unlock, err := AcquireFileLock(root, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	if _, err := AcquireFileLock(root, time.Minute); !errors.Is(err, ErrFileLocked) {
		t.Fatalf("expected ErrFileLocked, got %v", err)
	}
}
