package syncserver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/dlarmor/WoWSync/internal/model"
	"net/http"
	"os"
	"sync"
	"time"
)

type File struct {
	Path    string      `json:"path"`
	Scope   model.Scope `json:"scope"`
	Addon   string      `json:"addon"`
	Content string      `json:"content"`
	Hash    string      `json:"hash"`
}
type Version struct {
	ID        string            `json:"id"`
	Space     string            `json:"space"`
	Device    string            `json:"device"`
	Base      map[string]string `json:"base"`
	Files     []File            `json:"files"`
	CreatedAt time.Time         `json:"createdAt"`
}
type Store struct {
	mu       sync.Mutex
	versions map[string][]Version
	latest   map[string]Version
	Path     string
	Token    string
}

func NewStore() *Store { return &Store{versions: map[string][]Version{}, latest: map[string]Version{}} }
func NewPersistentStore(path, token string) *Store {
	s := NewStore()
	s.Path = path
	s.Token = token
	if b, e := os.ReadFile(path); e == nil {
		_ = json.Unmarshal(b, s)
	}
	if s.versions == nil {
		s.versions = map[string][]Version{}
	}
	if s.latest == nil {
		s.latest = map[string]Version{}
	}
	return s
}
func (s *Store) persist() {
	if s.Path == "" {
		return
	}
	b, _ := json.Marshal(s)
	tmp := s.Path + ".tmp"
	if os.WriteFile(tmp, b, 0600) == nil {
		_ = os.Rename(tmp, s.Path)
	}
}
func (s *Store) authorized(r *http.Request) bool {
	return s.Token == "" || r.Header.Get("X-API-Key") == s.Token
}
func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func (s *Store) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); w.Write([]byte("ok")) })
	mux.HandleFunc("/v1/sync/commit", s.commit)
	mux.HandleFunc("/v1/sync/download", s.download)
	mux.HandleFunc("/v1/sync/latest", s.latestVersion)
	return mux
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		http.Error(w, err.Error(), 400)
		return false
	}
	return true
}

type commitRequest struct {
	Space, Device string
	Base          map[string]string
	Files         []File
}

func (s *Store) commit(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", 401)
		return
	}
	var in commitRequest
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.latest[in.Space]
	conflicts := []string{}
	for _, f := range in.Files {
		if h := curHash(cur.Files, f.Path); h != "" && in.Base[f.Path] != "" && h != in.Base[f.Path] && h != f.Hash {
			conflicts = append(conflicts, f.Path)
		}
	}
	if len(conflicts) > 0 {
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "conflicts": conflicts})
		return
	}
	v := Version{ID: time.Now().UTC().Format("20060102T150405.000000000Z"), Space: in.Space, Device: in.Device, Base: in.Base, Files: in.Files, CreatedAt: time.Now().UTC()}
	s.versions[in.Space] = append(s.versions[in.Space], v)
	s.latest[in.Space] = v
	s.persist()
	s.persist()
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": v})
}
func curHash(fs []File, p string) string {
	for _, f := range fs {
		if f.Path == p {
			return f.Hash
		}
	}
	return ""
}
func (s *Store) download(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", 401)
		return
	}
	space := r.URL.Query().Get("space")
	s.mu.Lock()
	defer s.mu.Unlock()
	json.NewEncoder(w).Encode(s.latest[space])
}
func (s *Store) latestVersion(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", 401)
		return
	}
	space := r.URL.Query().Get("space")
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.latest[space]
	json.NewEncoder(w).Encode(map[string]any{"version": v})
}
