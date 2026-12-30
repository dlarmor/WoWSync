package syncserver

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"github.com/dlarmor/WoWSync/internal/model"
	"github.com/dlarmor/WoWSync/internal/plan"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type File struct {
	Path     string      `json:"path"`
	Scope    model.Scope `json:"scope"`
	Addon    string      `json:"addon"`
	Content  string      `json:"content"`
	Hash     string      `json:"hash"`
	BlobHash string      `json:"blobHash,omitempty"`
	SyncKey  string      `json:"syncKey,omitempty"`
}
type Version struct {
	ID        string            `json:"id"`
	Space     string            `json:"space"`
	Device    string            `json:"device"`
	Base      map[string]string `json:"base"`
	Files     []File            `json:"files"`
	CreatedAt time.Time         `json:"createdAt"`
}
type User struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Salt         string    `json:"salt,omitempty"`
	PasswordHash string    `json:"passwordHash,omitempty"`
	CreatedAt    time.Time `json:"createdAt,omitempty"`
}
type Space struct {
	ID      string            `json:"id"`
	Owner   string            `json:"owner"`
	Members map[string]string `json:"members"`
}
type Store struct {
	mu             sync.Mutex
	versions       map[string][]Version
	latest         map[string]Version
	Path           string
	Token          string
	Users          map[string]User          `json:"users"`
	Spaces         map[string]Space         `json:"spaces"`
	Tokens         map[string]string        `json:"tokens"`
	TokenRecords   map[string]TokenRecord   `json:"tokenRecords,omitempty"`
	RefreshIndex   map[string]string        `json:"refreshIndex,omitempty"`
	Devices        map[string]Device        `json:"devices,omitempty"`
	Invites        map[string]Invite        `json:"invites,omitempty"`
	RecoveryTokens map[string]RecoveryToken `json:"recoveryTokens,omitempty"`
	Chunks         map[string]string        `json:"chunks,omitempty"`
	reqCount       atomic.Int64             `json:"-"`
	errCount       atomic.Int64             `json:"-"`
	sem            chan struct{}            `json:"-"`
	backend        Persistence              `json:"-"`
}

func NewStore() *Store {
	return &Store{
		versions:       map[string][]Version{},
		latest:         map[string]Version{},
		Users:          map[string]User{},
		Spaces:         map[string]Space{},
		Tokens:         map[string]string{},
		TokenRecords:   map[string]TokenRecord{},
		RefreshIndex:   map[string]string{},
		Devices:        map[string]Device{},
		Invites:        map[string]Invite{},
		RecoveryTokens: map[string]RecoveryToken{},
		Chunks:         map[string]string{},
		sem:            make(chan struct{}, 64),
		backend:        MemoryPersistence{},
	}
}
func NewPersistentStore(path, token string) *Store {
	s := NewStore()
	s.Path = path
	s.Token = token
	s.backend = JSONPersistence{Path: path}
	_ = s.backend.Load(s)
	if s.versions == nil {
		s.versions = map[string][]Version{}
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
	if s.latest == nil {
		s.latest = map[string]Version{}
	}
	s.ensureAuthMaps()
	s.sem = make(chan struct{}, 64)
	return s
}
func (s *Store) persist() {
	if s.Path == "" {
		return
	}
	if s.backend != nil {
		_ = s.backend.Save(s)
	}
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Store) issueToken(w http.ResponseWriter, r *http.Request) {
	if s.Token != "" && !secureEqual(r.Header.Get("X-API-Key"), s.Token) {
		http.Error(w, "unauthorized", 401)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", 405)
		return
	}
	var in struct{ User, Device string }
	if !decode(w, r, &in) || in.User == "" || in.Device == "" {
		http.Error(w, "user and device required", 400)
		return
	}
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		http.Error(w, e.Error(), 500)
		return
	}
	raw := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	s.Tokens[hash(raw)] = in.User + ":" + in.Device
	s.persist()
	s.mu.Unlock()
	writeJSON(w, map[string]string{"token": raw, "user": in.User, "device": in.Device})
}
func secureEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func (s *Store) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); w.Write([]byte("ok")) })
	mux.HandleFunc("/metrics", s.metricsHandler)
	mux.HandleFunc("/ui", s.ui)
	mux.HandleFunc("/v1/auth/register", s.register)
	mux.HandleFunc("/v1/auth/login", s.loginHandler)
	mux.HandleFunc("/v1/auth/refresh", s.refreshHandler)
	mux.HandleFunc("/v1/auth/logout", s.revokeTokenHandler)
	mux.HandleFunc("/v1/auth/reset-request", s.requestPasswordResetHandler)
	mux.HandleFunc("/v1/auth/reset-confirm", s.confirmPasswordResetHandler)
	mux.HandleFunc("/v1/users", s.users)
	mux.HandleFunc("/v1/tokens", s.issueToken)
	mux.HandleFunc("/v1/tokens/revoke", s.revokeTokenHandler)
	mux.HandleFunc("/v1/devices", s.devicesHandler)
	mux.HandleFunc("/v1/devices/revoke", s.revokeDeviceHandler)
	mux.HandleFunc("/v1/spaces", s.spaces)
	mux.HandleFunc("/v1/spaces/invite", s.inviteSpaceHandler)
	mux.HandleFunc("/v1/spaces/accept", s.acceptInviteHandler)
	mux.HandleFunc("/v1/spaces/members/role", s.memberRoleHandler)
	mux.HandleFunc("/v1/sync/preview", s.preview)
	mux.HandleFunc("/v1/sync/chunks/check", s.checkChunksHandler)
	mux.HandleFunc("/v1/sync/chunks/upload", s.uploadChunksHandler)
	mux.HandleFunc("/v1/sync/commit-delta", s.commitDeltaHandler)
	mux.HandleFunc("/v1/sync/commit", s.commit)
	mux.HandleFunc("/v1/sync/download", s.download)
	mux.HandleFunc("/v1/sync/latest", s.latestVersion)
	mux.HandleFunc("/v1/sync/history", s.history)
	mux.HandleFunc("/v1/sync/version", s.version)
	mux.HandleFunc("/v1/sync/rollback", s.rollback)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		select {
		case s.sem <- struct{}{}:
			defer func() { <-s.sem }()
		case <-r.Context().Done():
			http.Error(rw, "request canceled", http.StatusRequestTimeout)
			return
		}
		http.TimeoutHandler(mux, 30*time.Second, "request timeout").ServeHTTP(rw, r)
		s.reqCount.Add(1)
		if rw.status >= 500 {
			s.errCount.Add(1)
		}
		log.Printf(`{"method":%q,"path":%q,"status":%d,"duration_ms":%s}`, r.Method, r.URL.Path, rw.status, strconv.FormatInt(time.Since(start).Milliseconds(), 10))
	})
}

func (s *Store) metricsHandler(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	spaces := len(s.Spaces)
	versions := 0
	for _, vs := range s.versions {
		versions += len(vs)
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(
		"# TYPE wowsync_requests_total counter\n" +
			"wowsync_requests_total " + strconv.FormatInt(s.reqCount.Load(), 10) + "\n" +
			"# TYPE wowsync_errors_total counter\n" +
			"wowsync_errors_total " + strconv.FormatInt(s.errCount.Load(), 10) + "\n" +
			"# TYPE wowsync_spaces_total gauge\n" +
			"wowsync_spaces_total " + strconv.Itoa(spaces) + "\n" +
			"# TYPE wowsync_versions_total gauge\n" +
			"wowsync_versions_total " + strconv.Itoa(versions) + "\n",
	))
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int)        { w.status = code; w.ResponseWriter.WriteHeader(code) }
func (w *statusWriter) Write(b []byte) (int, error) { return w.ResponseWriter.Write(b) }
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	// SavedVariables can be large on established WoW installations. Keep a
	// bounded request body while allowing normal multi-addon sync commits.
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		http.Error(w, err.Error(), 400)
		return false
	}
	return true
}

var validID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

func validIdentifier(v string) bool { return validID.MatchString(v) }

type commitRequest struct {
	Space, Device string
	Base          map[string]string
	Files         []File
}

func (s *Store) users(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", 401)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", 405)
		return
	}
	var in User
	if !decode(w, r, &in) {
		return
	}
	if !validIdentifier(in.ID) || in.Name == "" {
		http.Error(w, "id and name required", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Users[in.ID] = in
	s.persist()
	json.NewEncoder(w).Encode(in)
}
func (s *Store) spaces(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	if r.Method == "POST" {
		var in Space
		if !decode(w, r, &in) {
			return
		}
		if !validIdentifier(in.ID) || user == "" {
			http.Error(w, "id and authenticated user required", 400)
			return
		}
		in.Owner = user
		if in.Members == nil {
			in.Members = map[string]string{}
		}
		in.Members[user] = "owner"
		s.mu.Lock()
		if existing, exists := s.Spaces[in.ID]; exists && existing.Owner != user {
			s.mu.Unlock()
			http.Error(w, "space already exists", 409)
			return
		}
		s.Spaces[in.ID] = in
		s.persist()
		s.mu.Unlock()
		writeJSON(w, in)
		return
	}
	id := r.URL.Query().Get("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(id, user, permRead) {
		http.Error(w, "forbidden", 403)
		return
	}
	writeJSON(w, s.Spaces[id])
}
func (s *Store) canAccess(space, user string) bool {
	return s.hasPermissionLocked(space, user, permRead)
}
func (s *Store) commit(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	var in commitRequest
	if !decode(w, r, &in) {
		return
	}
	if !validIdentifier(in.Space) || !validIdentifier(in.Device) {
		http.Error(w, "valid space and device required", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(in.Space, user, permWrite) {
		http.Error(w, "forbidden", 403)
		return
	}
	cur := s.latest[in.Space]
	conflicts := []string{}
	for _, f := range in.Files {
		if h := curHash(cur.Files, fileKey(f)); h != "" && in.Base[fileKey(f)] != "" && h != in.Base[fileKey(f)] && h != f.Hash {
			conflicts = append(conflicts, fileKey(f))
		}
	}
	if len(conflicts) > 0 {
		writeJSON(w, map[string]any{"ok": false, "conflicts": conflicts})
		return
	}
	dedup := make([]File, 0, len(in.Files))
	seen := map[string]bool{}
	for _, f := range in.Files {
		k := fileKey(f)
		if seen[k] {
			continue
		}
		seen[k] = true
		dedup = append(dedup, f)
	}
	v := Version{ID: time.Now().UTC().Format("20060102T150405.000000000Z"), Space: in.Space, Device: in.Device, Base: in.Base, Files: dedup, CreatedAt: time.Now().UTC()}
	s.versions[in.Space] = append(s.versions[in.Space], v)
	s.latest[in.Space] = v
	s.persist()
	writeJSON(w, map[string]any{"ok": true, "version": v})
}
func fileKey(f File) string {
	if f.SyncKey != "" {
		return f.SyncKey
	}
	return f.Path
}

func curHash(fs []File, p string) string {
	for _, f := range fs {
		if fileKey(f) == p {
			return f.Hash
		}
	}
	return ""
}
func (s *Store) download(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	space := r.URL.Query().Get("space")
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(space, user, permRead) {
		http.Error(w, "forbidden", 403)
		return
	}
	writeJSON(w, s.latest[space])
}
func (s *Store) latestVersion(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	space := r.URL.Query().Get("space")
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(space, user, permRead) {
		http.Error(w, "forbidden", 403)
		return
	}
	v := s.latest[space]
	writeJSON(w, map[string]any{"version": v})
}

func (s *Store) history(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	space := r.URL.Query().Get("space")
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(space, user, permRead) {
		http.Error(w, "forbidden", 403)
		return
	}
	out := s.versions[space]
	if out == nil {
		out = []Version{}
	}
	writeJSON(w, out)
}
func (s *Store) version(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	space, id := r.URL.Query().Get("space"), r.URL.Query().Get("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(space, user, permRead) {
		http.Error(w, "forbidden", 403)
		return
	}
	for _, v := range s.versions[space] {
		if v.ID == id {
			writeJSON(w, v)
			return
		}
	}
	http.Error(w, "not found", 404)
}

type rollbackRequest struct{ Space, Version, Device string }

func (s *Store) rollback(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	var in rollbackRequest
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(in.Space, user, permRoll) {
		http.Error(w, "forbidden", 403)
		return
	}
	var target *Version
	for i := range s.versions[in.Space] {
		if s.versions[in.Space][i].ID == in.Version {
			target = &s.versions[in.Space][i]
			break
		}
	}
	if target == nil {
		http.Error(w, "version not found", 404)
		return
	}
	v := Version{ID: time.Now().UTC().Format("20060102T150405.000000000Z"), Space: in.Space, Device: in.Device, Base: map[string]string{}, Files: target.Files, CreatedAt: time.Now().UTC()}
	for _, f := range target.Files {
		v.Base[f.Path] = f.Hash
	}
	s.versions[in.Space] = append(s.versions[in.Space], v)
	s.latest[in.Space] = v
	s.persist()
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": v})
}

// previewRequest describes local and remote inventories without writing data.
type previewRequest struct {
	Before model.Inventory `json:"before"`
	After  model.Inventory `json:"after"`
}

func (s *Store) preview(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", 401)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", 405)
		return
	}
	var in previewRequest
	if !decode(w, r, &in) {
		return
	}
	json.NewEncoder(w).Encode(plan.Build(in.Before, in.After))
}
