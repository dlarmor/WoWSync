package syncserver

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

// RecoveryToken stores a single-use password reset code hash and expiration.
type RecoveryToken struct {
	UserID    string    `json:"userId"`
	CodeHash  string    `json:"codeHash"`
	ExpiresAt time.Time `json:"expiresAt"`
	Used      bool      `json:"used"`
}

// TokenRecord stores issued access and refresh tokens with expiration and revocation state.
type TokenRecord struct {
	User         string    `json:"user"`
	Device       string    `json:"device"`
	RefreshHash  string    `json:"refreshHash,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt"`
	RefreshUntil time.Time `json:"refreshUntil,omitempty"`
	Revoked      bool      `json:"revoked"`
}

// Device represents a registered client device belonging to a user.
type Device struct {
	ID         string     `json:"id"`
	UserID     string     `json:"userId"`
	Name       string     `json:"name"`
	Revoked    bool       `json:"revoked"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastSeenAt time.Time  `json:"lastSeenAt"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

// Invite represents a pending or accepted invitation to a sync space.
type Invite struct {
	ID        string    `json:"id"`
	Space     string    `json:"space"`
	Inviter   string    `json:"inviter"`
	Invitee   string    `json:"invitee"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

type rolePerm string

const (
	permRead   rolePerm = "read"
	permWrite  rolePerm = "write"
	permRoll   rolePerm = "rollback"
	permInvite rolePerm = "invite"
	permAdmin  rolePerm = "admin"
)

var rolePermissions = map[string]map[rolePerm]bool{
	"owner":  {permRead: true, permWrite: true, permRoll: true, permInvite: true, permAdmin: true},
	"admin":  {permRead: true, permWrite: true, permRoll: true, permInvite: true},
	"editor": {permRead: true, permWrite: true},
	"member": {permRead: true, permWrite: true},
	"viewer": {permRead: true},
}

func validRole(role string) bool {
	_, ok := rolePermissions[role]
	return ok
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashPassword(password, salt string) string {
	// Stretch password with salt over 4096 SHA-256 rounds using stdlib only.
	sum := sha256.Sum256([]byte(salt + ":" + password))
	for i := 0; i < 4096; i++ {
		sum = sha256.Sum256(sum[:])
	}
	return hex.EncodeToString(sum[:])
}

func (s *Store) ensureAuthMaps() {
	if s.TokenRecords == nil {
		s.TokenRecords = map[string]TokenRecord{}
	}
	if s.RefreshIndex == nil {
		s.RefreshIndex = map[string]string{}
	}
	if s.Devices == nil {
		s.Devices = map[string]Device{}
	}
	if s.Invites == nil {
		s.Invites = map[string]Invite{}
	}
	if s.RecoveryTokens == nil {
		s.RecoveryTokens = map[string]RecoveryToken{}
	}
}

func deviceKey(userID, deviceID string) string {
	return userID + ":" + deviceID
}

// authenticate checks X-API-Key or Bearer token, returning (authenticated, userID, deviceID).
func (s *Store) authenticate(r *http.Request) (bool, string, string) {
	if s.Token == "" || secureEqual(r.Header.Get("X-API-Key"), s.Token) {
		return true, r.Header.Get("X-User"), ""
	}
	raw := r.Header.Get("Authorization")
	if len(raw) > 7 && strings.EqualFold(raw[:7], "Bearer ") {
		h := hash(raw[7:])
		s.mu.Lock()
		defer s.mu.Unlock()
		if rec, ok := s.TokenRecords[h]; ok {
			if rec.Revoked || (!rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt)) {
				return false, "", ""
			}
			if d, ok := s.Devices[deviceKey(rec.User, rec.Device)]; ok && d.Revoked {
				return false, "", ""
			}
			return true, rec.User, rec.Device
		}
		if legacy, ok := s.Tokens[h]; ok {
			parts := strings.SplitN(legacy, ":", 2)
			user := parts[0]
			dev := ""
			if len(parts) == 2 {
				dev = parts[1]
				if d, ok := s.Devices[deviceKey(user, dev)]; ok && d.Revoked {
					return false, "", ""
				}
			}
			return true, user, dev
		}
	}
	return false, "", ""
}

func (s *Store) authorized(r *http.Request) bool {
	ok, _, _ := s.authenticate(r)
	return ok
}

func (s *Store) issueTokenPairLocked(user, device string) (string, string, error) {
	s.ensureAuthMaps()
	access, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	refresh, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	ah := hash(access)
	rh := hash(refresh)
	now := time.Now().UTC()
	s.Tokens[ah] = user + ":" + device
	s.TokenRecords[ah] = TokenRecord{
		User:         user,
		Device:       device,
		RefreshHash:  rh,
		ExpiresAt:    now.Add(1 * time.Hour),
		RefreshUntil: now.Add(30 * 24 * time.Hour),
	}
	s.RefreshIndex[rh] = ah
	dk := deviceKey(user, device)
	d := s.Devices[dk]
	if d.ID == "" {
		d = Device{ID: device, UserID: user, Name: device, CreatedAt: now}
	}
	d.LastSeenAt = now
	s.Devices[dk] = d
	return access, refresh, nil
}

func (s *Store) register(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Password string `json:"password"`
		Device   string `json:"device"`
	}
	if !decode(w, r, &in) || !validIdentifier(in.ID) || strings.TrimSpace(in.Name) == "" || len(in.Password) < 6 {
		http.Error(w, "valid id, name, and password (>=6 chars) required", http.StatusBadRequest)
		return
	}
	if in.Device == "" {
		in.Device = "default"
	}
	if !validIdentifier(in.Device) {
		http.Error(w, "valid device required", http.StatusBadRequest)
		return
	}
	salt, err := randomToken(16)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.Users[in.ID]; exists {
		http.Error(w, "user already exists", http.StatusConflict)
		return
	}
	u := User{
		ID:           in.ID,
		Name:         in.Name,
		Salt:         salt,
		PasswordHash: hashPassword(in.Password, salt),
		CreatedAt:    time.Now().UTC(),
	}
	s.Users[in.ID] = u
	access, refresh, err := s.issueTokenPairLocked(in.ID, in.Device)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.persist()
	writeJSON(w, map[string]any{
		"user":         User{ID: u.ID, Name: u.Name, CreatedAt: u.CreatedAt},
		"accessToken":  access,
		"refreshToken": refresh,
		"device":       in.Device,
	})
}

func (s *Store) loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		ID       string `json:"id"`
		Password string `json:"password"`
		Device   string `json:"device"`
	}
	if !decode(w, r, &in) || !validIdentifier(in.ID) || in.Password == "" {
		http.Error(w, "id and password required", http.StatusBadRequest)
		return
	}
	if in.Device == "" {
		in.Device = "default"
	}
	if !validIdentifier(in.Device) {
		http.Error(w, "valid device required", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.Users[in.ID]
	if !ok || u.PasswordHash == "" || !secureEqual(hashPassword(in.Password, u.Salt), u.PasswordHash) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	if d, exists := s.Devices[deviceKey(in.ID, in.Device)]; exists && d.Revoked {
		http.Error(w, "device revoked", http.StatusForbidden)
		return
	}
	access, refresh, err := s.issueTokenPairLocked(in.ID, in.Device)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.persist()
	writeJSON(w, map[string]any{
		"user":         User{ID: u.ID, Name: u.Name, CreatedAt: u.CreatedAt},
		"accessToken":  access,
		"refreshToken": refresh,
		"device":       in.Device,
	})
}

func (s *Store) refreshHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !decode(w, r, &in) || in.RefreshToken == "" {
		http.Error(w, "refreshToken required", http.StatusBadRequest)
		return
	}
	rh := hash(in.RefreshToken)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureAuthMaps()
	oldAH, ok := s.RefreshIndex[rh]
	if !ok {
		http.Error(w, "invalid refresh token", http.StatusUnauthorized)
		return
	}
	rec, ok := s.TokenRecords[oldAH]
	if !ok || rec.Revoked || time.Now().UTC().After(rec.RefreshUntil) {
		http.Error(w, "refresh token expired or revoked", http.StatusUnauthorized)
		return
	}
	if d, ok := s.Devices[deviceKey(rec.User, rec.Device)]; ok && d.Revoked {
		http.Error(w, "device revoked", http.StatusForbidden)
		return
	}
	// Rotate: revoke old access + refresh token pair.
	rec.Revoked = true
	s.TokenRecords[oldAH] = rec
	delete(s.Tokens, oldAH)
	delete(s.RefreshIndex, rh)

	access, refresh, err := s.issueTokenPairLocked(rec.User, rec.Device)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.persist()
	writeJSON(w, map[string]any{
		"accessToken":  access,
		"refreshToken": refresh,
		"user":         rec.User,
		"device":       rec.Device,
	})
}

func (s *Store) revokeTokenHandler(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refreshToken"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureAuthMaps()
	revoked := 0
	revokeAccessHash := func(ah string) {
		if ah == "" {
			return
		}
		if rec, ok := s.TokenRecords[ah]; ok {
			rec.Revoked = true
			s.TokenRecords[ah] = rec
			if rec.RefreshHash != "" {
				delete(s.RefreshIndex, rec.RefreshHash)
			}
			revoked++
		}
		if _, ok := s.Tokens[ah]; ok {
			delete(s.Tokens, ah)
			revoked++
		}
	}
	if in.Token != "" {
		revokeAccessHash(hash(in.Token))
	}
	if in.RefreshToken != "" {
		rh := hash(in.RefreshToken)
		if ah, ok := s.RefreshIndex[rh]; ok {
			revokeAccessHash(ah)
		}
	}
	if in.Token == "" && in.RefreshToken == "" {
		raw := r.Header.Get("Authorization")
		if len(raw) > 7 && strings.EqualFold(raw[:7], "Bearer ") {
			revokeAccessHash(hash(raw[7:]))
		}
	}
	s.persist()
	writeJSON(w, map[string]any{"ok": true, "revoked": revoked})
}

func (s *Store) devicesHandler(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok || user == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureAuthMaps()
	switch r.Method {
	case "GET":
		out := []Device{}
		for _, d := range s.Devices {
			if d.UserID == user {
				out = append(out, d)
			}
		}
		writeJSON(w, out)
	case "POST":
		var in struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if !decode(w, r, &in) || !validIdentifier(in.ID) {
			http.Error(w, "valid device id required", http.StatusBadRequest)
			return
		}
		if in.Name == "" {
			in.Name = in.ID
		}
		now := time.Now().UTC()
		dk := deviceKey(user, in.ID)
		d := Device{ID: in.ID, UserID: user, Name: in.Name, CreatedAt: now, LastSeenAt: now}
		s.Devices[dk] = d
		s.persist()
		writeJSON(w, d)
	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}

func (s *Store) revokeDeviceHandler(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok || user == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Device string `json:"device"`
	}
	if !decode(w, r, &in) || in.Device == "" {
		http.Error(w, "device required", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureAuthMaps()
	dk := deviceKey(user, in.Device)
	d, exists := s.Devices[dk]
	if !exists {
		http.Error(w, "device not found", http.StatusNotFound)
		return
	}
	now := time.Now().UTC()
	d.Revoked = true
	d.RevokedAt = &now
	s.Devices[dk] = d

	// Revoke all tokens associated with this user and device.
	for ah, rec := range s.TokenRecords {
		if rec.User == user && rec.Device == in.Device {
			rec.Revoked = true
			s.TokenRecords[ah] = rec
			delete(s.Tokens, ah)
			if rec.RefreshHash != "" {
				delete(s.RefreshIndex, rec.RefreshHash)
			}
		}
	}
	target := user + ":" + in.Device
	for ah, v := range s.Tokens {
		if v == target {
			delete(s.Tokens, ah)
		}
	}
	s.persist()
	writeJSON(w, d)
}

func (s *Store) inviteSpaceHandler(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok || user == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Space string `json:"space"`
		User  string `json:"user"`
		Role  string `json:"role"`
	}
	if !decode(w, r, &in) || !validIdentifier(in.Space) || !validIdentifier(in.User) {
		http.Error(w, "valid space and user required", http.StatusBadRequest)
		return
	}
	if in.Role == "" {
		in.Role = "member"
	}
	if !validRole(in.Role) || in.Role == "owner" {
		http.Error(w, "invalid role", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(in.Space, user, permInvite) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id, err := randomToken(12)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.ensureAuthMaps()
	inv := Invite{
		ID:        id,
		Space:     in.Space,
		Inviter:   user,
		Invitee:   in.User,
		Role:      in.Role,
		Status:    "pending",
		CreatedAt: time.Now().UTC(),
	}
	s.Invites[id] = inv
	s.persist()
	writeJSON(w, inv)
}

func (s *Store) acceptInviteHandler(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok || user == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		InviteID string `json:"inviteId"`
	}
	if !decode(w, r, &in) || in.InviteID == "" {
		http.Error(w, "inviteId required", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureAuthMaps()
	inv, exists := s.Invites[in.InviteID]
	if !exists || inv.Status != "pending" {
		http.Error(w, "invite not found", http.StatusNotFound)
		return
	}
	if inv.Invitee != user {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	sp, ok := s.Spaces[inv.Space]
	if !ok {
		http.Error(w, "space not found", http.StatusNotFound)
		return
	}
	if sp.Members == nil {
		sp.Members = map[string]string{}
	}
	sp.Members[user] = inv.Role
	s.Spaces[inv.Space] = sp
	inv.Status = "accepted"
	s.Invites[inv.ID] = inv
	s.persist()
	writeJSON(w, map[string]any{"invite": inv, "space": sp})
}

func (s *Store) memberRoleHandler(w http.ResponseWriter, r *http.Request) {
	ok, user, _ := s.authenticate(r)
	if !ok || user == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Space string `json:"space"`
		User  string `json:"user"`
		Role  string `json:"role"`
	}
	if !decode(w, r, &in) || !validIdentifier(in.Space) || !validIdentifier(in.User) {
		http.Error(w, "valid space and user required", http.StatusBadRequest)
		return
	}
	if in.Role != "" && (!validRole(in.Role) || in.Role == "owner") {
		http.Error(w, "invalid role", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasPermissionLocked(in.Space, user, permAdmin) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	sp := s.Spaces[in.Space]
	if in.User == sp.Owner {
		http.Error(w, "cannot modify owner role", http.StatusBadRequest)
		return
	}
	if in.Role == "" {
		delete(sp.Members, in.User)
	} else {
		sp.Members[in.User] = in.Role
	}
	s.Spaces[in.Space] = sp
	s.persist()
	writeJSON(w, sp)
}

func (s *Store) hasPermissionLocked(space, user string, perm rolePerm) bool {
	if len(s.Spaces) == 0 {
		return true
	}
	sp, ok := s.Spaces[space]
	if !ok {
		return false
	}
	role := sp.Members[user]
	if role == "" {
		return false
	}
	perms := rolePermissions[role]
	return perms != nil && perms[perm]
}

func (s *Store) requestPasswordResetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		User string `json:"user"`
	}
	if !decode(w, r, &in) || !validIdentifier(in.User) {
		http.Error(w, "valid user required", http.StatusBadRequest)
		return
	}
	code, err := randomToken(18)
	if err != nil {
		http.Error(w, "token generation failed", http.StatusInternalServerError)
		return
	}
	exp := time.Now().UTC().Add(15 * time.Minute)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureAuthMaps()
	if _, ok := s.Users[in.User]; !ok {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	s.RecoveryTokens[in.User] = RecoveryToken{
		UserID:    in.User,
		CodeHash:  hash(code),
		ExpiresAt: exp,
	}
	s.persist()
	writeJSON(w, map[string]any{
		"user":      in.User,
		"resetCode": code,
		"expiresAt": exp,
	})
}

func (s *Store) confirmPasswordResetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		User        string `json:"user"`
		ResetCode   string `json:"resetCode"`
		NewPassword string `json:"newPassword"`
	}
	if !decode(w, r, &in) || !validIdentifier(in.User) || in.ResetCode == "" || len(in.NewPassword) < 8 {
		http.Error(w, "valid user, resetCode, and newPassword (>=8 chars) required", http.StatusBadRequest)
		return
	}
	salt, err := randomToken(16)
	if err != nil {
		http.Error(w, "salt generation failed", http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureAuthMaps()
	u, ok := s.Users[in.User]
	if !ok {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	rec, ok := s.RecoveryTokens[in.User]
	if !ok || rec.Used || time.Now().UTC().After(rec.ExpiresAt) || !secureEqual(hash(in.ResetCode), rec.CodeHash) {
		http.Error(w, "invalid or expired reset code", http.StatusUnauthorized)
		return
	}
	u.Salt = salt
	u.PasswordHash = hashPassword(in.NewPassword, salt)
	s.Users[in.User] = u
	rec.Used = true
	s.RecoveryTokens[in.User] = rec
	// Revoke all active access/refresh tokens for this user after password reset.
	for tokHash, tr := range s.TokenRecords {
		if tr.User == in.User && !tr.Revoked {
			tr.Revoked = true
			s.TokenRecords[tokHash] = tr
		}
	}
	for tokHash, uid := range s.Tokens {
		if uid == in.User {
			delete(s.Tokens, tokHash)
		}
	}
	s.persist()
	writeJSON(w, map[string]string{
		"status": "password_reset",
		"user":   in.User,
	})
}
