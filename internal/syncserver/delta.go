package syncserver

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/dlarmor/WoWSync/internal/model"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultChunkSize = 4096

var ErrFileLocked = errors.New("wowsync workspace is locked by another sync process")

// Chunk is a content-addressed block of a file.
type Chunk struct {
	Hash string `json:"hash"`
	Data string `json:"data"` // base64 encoded bytes
}

// DeltaManifest describes a file as an ordered list of chunk hashes.
type DeltaManifest struct {
	Path        string      `json:"path"`
	Scope       model.Scope `json:"scope"`
	Addon       string      `json:"addon"`
	TotalHash   string      `json:"totalHash"`
	ChunkHashes []string    `json:"chunkHashes"`
}

// SplitChunks splits raw bytes into content-addressed chunks of chunkSize.
func SplitChunks(data []byte, chunkSize int) []Chunk {
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	if len(data) == 0 {
		sum := sha256.Sum256(nil)
		return []Chunk{{Hash: hex.EncodeToString(sum[:]), Data: ""}}
	}
	var out []Chunk
	for off := 0; off < len(data); off += chunkSize {
		end := off + chunkSize
		if end > len(data) {
			end = len(data)
		}
		part := data[off:end]
		sum := sha256.Sum256(part)
		out = append(out, Chunk{
			Hash: hex.EncodeToString(sum[:]),
			Data: base64.StdEncoding.EncodeToString(part),
		})
	}
	return out
}

// BuildDeltaManifest converts a File into its DeltaManifest and Chunk list.
func BuildDeltaManifest(f File, chunkSize int) (DeltaManifest, []Chunk) {
	chunks := SplitChunks([]byte(f.Content), chunkSize)
	hashes := make([]string, len(chunks))
	for i, c := range chunks {
		hashes[i] = c.Hash
	}
	total := f.Hash
	if total == "" {
		sum := sha256.Sum256([]byte(f.Content))
		total = hex.EncodeToString(sum[:])
	}
	return DeltaManifest{
		Path:        f.Path,
		Scope:       f.Scope,
		Addon:       f.Addon,
		TotalHash:   total,
		ChunkHashes: hashes,
	}, chunks
}

func (s *Store) ensureChunksMap() {
	if s.Chunks == nil {
		s.Chunks = map[string]string{}
	}
}

func (s *Store) checkChunksHandler(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Hashes []string `json:"hashes"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChunksMap()
	missing := []string{}
	for _, h := range in.Hashes {
		if _, ok := s.Chunks[h]; !ok {
			missing = append(missing, h)
		}
	}
	writeJSON(w, map[string]any{"missing": missing})
}

func (s *Store) uploadChunksHandler(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Chunks []Chunk `json:"chunks"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChunksMap()
	stored := 0
	for _, c := range in.Chunks {
		raw, err := base64.StdEncoding.DecodeString(c.Data)
		if err != nil {
			http.Error(w, "invalid base64 chunk", http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != c.Hash {
			http.Error(w, "chunk hash mismatch", http.StatusBadRequest)
			return
		}
		s.Chunks[c.Hash] = c.Data
		stored++
	}
	writeJSON(w, map[string]any{"ok": true, "stored": stored})
}

func (s *Store) commitDeltaHandler(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Space     string            `json:"space"`
		Device    string            `json:"device"`
		Base      map[string]string `json:"base"`
		Manifests []DeltaManifest   `json:"manifests"`
	}
	if !decode(w, r, &in) || !validIdentifier(in.Space) || !validIdentifier(in.Device) {
		http.Error(w, "valid space and device required", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(in.Space, user, permWrite) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	s.ensureChunksMap()
	files := make([]File, 0, len(in.Manifests))
	for _, m := range in.Manifests {
		var buf bytes.Buffer
		for _, ch := range m.ChunkHashes {
			encoded, exists := s.Chunks[ch]
			if !exists {
				http.Error(w, "missing chunk "+ch, http.StatusBadRequest)
				return
			}
			raw, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				http.Error(w, "corrupt chunk "+ch, http.StatusInternalServerError)
				return
			}
			buf.Write(raw)
		}
		files = append(files, File{
			Path:    m.Path,
			Scope:   m.Scope,
			Addon:   m.Addon,
			Content: buf.String(),
			Hash:    m.TotalHash,
		})
	}
	cur := s.latest[in.Space]
	conflicts := []string{}
	for _, f := range files {
		if h := curHash(cur.Files, f.Path); h != "" && in.Base[f.Path] != "" && h != in.Base[f.Path] && h != f.Hash {
			conflicts = append(conflicts, f.Path)
		}
	}
	if len(conflicts) > 0 {
		writeJSON(w, map[string]any{"ok": false, "conflicts": conflicts})
		return
	}
	v := Version{
		ID:        time.Now().UTC().Format("20060102T150405.000000000Z"),
		Space:     in.Space,
		Device:    in.Device,
		Base:      in.Base,
		Files:     files,
		CreatedAt: time.Now().UTC(),
	}
	s.versions[in.Space] = append(s.versions[in.Space], v)
	s.latest[in.Space] = v
	s.persist()
	writeJSON(w, map[string]any{"ok": true, "version": v})
}

// AcquireFileLock creates an exclusive workspace lockfile at root/.wowsync.lock.
func AcquireFileLock(root string, ttl time.Duration) (func(), error) {
	lockPath := filepath.Join(root, ".wowsync.lock")
	if info, err := os.Stat(lockPath); err == nil && ttl > 0 && time.Since(info.ModTime()) > ttl {
		_ = os.Remove(lockPath)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return nil, ErrFileLocked
	}
	if err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintf(f, "pid=%d\ntime=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
	_ = f.Close()
	return func() { _ = os.Remove(lockPath) }, nil
}

// QueuedSync represents a pending offline sync job with resumable chunk progress.
type QueuedSync struct {
	ID             string            `json:"id"`
	Space          string            `json:"space"`
	Device         string            `json:"device"`
	Base           map[string]string `json:"base,omitempty"`
	Files          []File            `json:"files"`
	UploadedChunks map[string]bool   `json:"uploadedChunks,omitempty"`
	Status         string            `json:"status"` // pending, conflict
	Conflicts      []string          `json:"conflicts,omitempty"`
	LastError      string            `json:"lastError,omitempty"`
	CreatedAt      time.Time         `json:"createdAt"`
}

// OfflineQueue persists pending sync operations under root/.wowsync-queue.json.
type OfflineQueue struct {
	Root      string
	ChunkSize int
}

const MaxOfflineQueueBytes int64 = 64 << 20

func (q OfflineQueue) path() string { return filepath.Join(q.Root, ".wowsync-queue.json") }

func (q OfflineQueue) List() ([]QueuedSync, error) {
	b, err := os.ReadFile(q.path())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []QueuedSync
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (q OfflineQueue) save(items []QueuedSync) error {
	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	if int64(len(b)) > MaxOfflineQueueBytes {
		return fmt.Errorf("offline queue exceeds %d MiB, refusing to save; reduce large plugin data or sync when server is available", MaxOfflineQueueBytes>>20)
	}
	tmp := q.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, q.path())
}

// Enqueue records a sync job locally so it survives offline periods or crashes.
func (q OfflineQueue) Enqueue(space, device string, base map[string]string, files []File) (QueuedSync, error) {
	unlock, err := AcquireFileLock(q.Root, 5*time.Minute)
	if err != nil {
		return QueuedSync{}, err
	}
	defer unlock()

	items, err := q.List()
	if err != nil {
		return QueuedSync{}, err
	}
	job := QueuedSync{
		ID:             time.Now().UTC().Format("20060102T150405.000000000Z"),
		Space:          space,
		Device:         device,
		Base:           base,
		Files:          files,
		UploadedChunks: map[string]bool{},
		Status:         "pending",
		CreatedAt:      time.Now().UTC(),
	}
	items = append(items, job)
	return job, q.save(items)
}

// Flush uploads missing chunks resumably and commits queued jobs in FIFO order.
func (q OfflineQueue) Flush(c Client) (committed []Version, remaining []QueuedSync, err error) {
	unlock, err := AcquireFileLock(q.Root, 5*time.Minute)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()

	items, err := q.List()
	if err != nil {
		return nil, nil, err
	}
	chunkSize := q.ChunkSize
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}

	for i := range items {
		job := &items[i]
		if job.Status == "conflict" {
			remaining = append(remaining, *job)
			continue
		}
		manifests := make([]DeltaManifest, 0, len(job.Files))
		chunkMap := map[string]Chunk{}
		var allHashes []string
		for _, f := range job.Files {
			m, cs := BuildDeltaManifest(f, chunkSize)
			manifests = append(manifests, m)
			for _, ch := range cs {
				if _, seen := chunkMap[ch.Hash]; !seen {
					chunkMap[ch.Hash] = ch
					allHashes = append(allHashes, ch.Hash)
				}
			}
		}

		missing, cerr := c.CheckChunks(allHashes)
		if cerr != nil {
			job.LastError = cerr.Error()
			remaining = append(remaining, items[i:]...)
			_ = q.save(remaining)
			return committed, remaining, cerr
		}
		if len(missing) > 0 {
			toSend := make([]Chunk, 0, len(missing))
			for _, h := range missing {
				if ch, ok := chunkMap[h]; ok {
					toSend = append(toSend, ch)
				}
			}
			// Upload in batches of 16 chunks so partial progress is saved resumably.
			for off := 0; off < len(toSend); off += 16 {
				end := off + 16
				if end > len(toSend) {
					end = len(toSend)
				}
				if uerr := c.UploadChunks(toSend[off:end]); uerr != nil {
					job.LastError = uerr.Error()
					remaining = append(remaining, items[i:]...)
					_ = q.save(remaining)
					return committed, remaining, uerr
				}
				if job.UploadedChunks == nil {
					job.UploadedChunks = map[string]bool{}
				}
				for _, ch := range toSend[off:end] {
					job.UploadedChunks[ch.Hash] = true
				}
				_ = q.save(items[i:])
			}
		}

		v, conf, cerr := c.CommitDelta(job.Space, job.Device, job.Base, manifests)
		if cerr != nil {
			job.LastError = cerr.Error()
			remaining = append(remaining, items[i:]...)
			_ = q.save(remaining)
			return committed, remaining, cerr
		}
		if len(conf) > 0 {
			job.Status = "conflict"
			job.Conflicts = conf
			remaining = append(remaining, *job)
			continue
		}
		committed = append(committed, v)
	}
	if err := q.save(remaining); err != nil {
		return committed, remaining, err
	}
	return committed, remaining, nil
}

// CheckChunks asks the server which chunk hashes are missing.
func (c Client) CheckChunks(hashes []string) ([]string, error) {
	var out struct {
		Missing []string `json:"missing"`
	}
	err := c.doJSON("POST", "/v1/sync/chunks/check", map[string]any{"hashes": hashes}, &out)
	return out.Missing, err
}

// UploadChunks uploads a batch of content-addressed chunks.
func (c Client) UploadChunks(chunks []Chunk) error {
	var out map[string]any
	return c.doJSON("POST", "/v1/sync/chunks/upload", map[string]any{"chunks": chunks}, &out)
}

// CommitDelta commits a version using delta manifests.
func (c Client) CommitDelta(space, device string, base map[string]string, manifests []DeltaManifest) (Version, []string, error) {
	var out struct {
		OK        bool     `json:"ok"`
		Version   Version  `json:"version"`
		Conflicts []string `json:"conflicts"`
	}
	err := c.doJSON("POST", "/v1/sync/commit-delta", map[string]any{
		"space":     space,
		"device":    device,
		"base":      base,
		"manifests": manifests,
	}, &out)
	return out.Version, out.Conflicts, err
}

func (c Client) doJSON(method, path string, reqBody any, dst any) error {
	b, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("X-API-Key", c.Token)
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}
