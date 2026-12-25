package syncserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func doJSONReq(t *testing.T, h http.Handler, method, path, bearer string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthRegisterLoginRefreshRevoke(t *testing.T) {
	s := NewStore()
	s.Token = "master-secret"
	h := s.Handler()

	// Register user
	r := doJSONReq(t, h, "POST", "/v1/auth/register", "", map[string]string{
		"id": "alice", "name": "Alice", "password": "secret-password", "device": "mac-1",
	})
	if r.Code != 200 {
		t.Fatalf("register failed: %d %s", r.Code, r.Body.String())
	}

	// Wrong password rejected
	r = doJSONReq(t, h, "POST", "/v1/auth/login", "", map[string]string{
		"id": "alice", "password": "wrong", "device": "mac-1",
	})
	if r.Code != 401 {
		t.Fatalf("expected 401 for bad password, got %d", r.Code)
	}

	// Valid login
	r = doJSONReq(t, h, "POST", "/v1/auth/login", "", map[string]string{
		"id": "alice", "password": "secret-password", "device": "mac-2",
	})
	if r.Code != 200 {
		t.Fatalf("login failed: %d %s", r.Code, r.Body.String())
	}
	var loginResp struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &loginResp)
	if loginResp.AccessToken == "" || loginResp.RefreshToken == "" {
		t.Fatal("missing tokens")
	}

	// Refresh rotates tokens
	r = doJSONReq(t, h, "POST", "/v1/auth/refresh", "", map[string]string{
		"refreshToken": loginResp.RefreshToken,
	})
	if r.Code != 200 {
		t.Fatalf("refresh failed: %d %s", r.Code, r.Body.String())
	}
	var refResp struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &refResp)

	// Old refresh token cannot be reused
	r = doJSONReq(t, h, "POST", "/v1/auth/refresh", "", map[string]string{
		"refreshToken": loginResp.RefreshToken,
	})
	if r.Code != 401 {
		t.Fatalf("expected 401 for reused refresh token, got %d", r.Code)
	}

	// Revoke new token
	r = doJSONReq(t, h, "POST", "/v1/tokens/revoke", refResp.AccessToken, map[string]string{})
	if r.Code != 200 {
		t.Fatalf("revoke failed: %d %s", r.Code, r.Body.String())
	}
	r = doJSONReq(t, h, "GET", "/v1/devices", refResp.AccessToken, nil)
	if r.Code != 401 {
		t.Fatalf("expected 401 after token revoke, got %d", r.Code)
	}
}

func TestDeviceRevocationAndSpaceIsolation(t *testing.T) {
	s := NewStore()
	s.Token = "master-secret"
	h := s.Handler()

	// Register alice and bob
	ra := doJSONReq(t, h, "POST", "/v1/auth/register", "", map[string]string{
		"id": "alice", "name": "Alice", "password": "password123", "device": "pc-a",
	})
	var aliceAuth struct{ AccessToken string `json:"accessToken"` }
	_ = json.Unmarshal(ra.Body.Bytes(), &aliceAuth)

	rb := doJSONReq(t, h, "POST", "/v1/auth/register", "", map[string]string{
		"id": "bob", "name": "Bob", "password": "password123", "device": "pc-b",
	})
	var bobAuth struct{ AccessToken string `json:"accessToken"` }
	_ = json.Unmarshal(rb.Body.Bytes(), &bobAuth)

	// Alice creates space "sp-alice"
	r := doJSONReq(t, h, "POST", "/v1/spaces", aliceAuth.AccessToken, map[string]string{"id": "sp-alice"})
	if r.Code != 200 {
		t.Fatalf("create space failed: %d %s", r.Code, r.Body.String())
	}

	// Bob is isolated from sp-alice
	if r = doJSONReq(t, h, "GET", "/v1/sync/download?space=sp-alice", bobAuth.AccessToken, nil); r.Code != 403 {
		t.Fatalf("expected 403 for bob download, got %d", r.Code)
	}
	if r = doJSONReq(t, h, "POST", "/v1/sync/commit", bobAuth.AccessToken, commitRequest{
		Space: "sp-alice", Device: "pc-b", Files: []File{{Path: "WTF/a.lua", Content: "x", Hash: "h1"}},
	}); r.Code != 403 {
		t.Fatalf("expected 403 for bob commit, got %d", r.Code)
	}

	// Alice invites Bob as viewer
	r = doJSONReq(t, h, "POST", "/v1/spaces/invite", aliceAuth.AccessToken, map[string]string{
		"space": "sp-alice", "user": "bob", "role": "viewer",
	})
	if r.Code != 200 {
		t.Fatalf("invite failed: %d %s", r.Code, r.Body.String())
	}
	var inv Invite
	_ = json.Unmarshal(r.Body.Bytes(), &inv)

	// Bob accepts
	r = doJSONReq(t, h, "POST", "/v1/spaces/accept", bobAuth.AccessToken, map[string]string{"inviteId": inv.ID})
	if r.Code != 200 {
		t.Fatalf("accept failed: %d %s", r.Code, r.Body.String())
	}

	// Bob (viewer) can read, cannot commit
	if r = doJSONReq(t, h, "GET", "/v1/sync/download?space=sp-alice", bobAuth.AccessToken, nil); r.Code != 200 {
		t.Fatalf("expected 200 for viewer download, got %d", r.Code)
	}
	if r = doJSONReq(t, h, "POST", "/v1/sync/commit", bobAuth.AccessToken, commitRequest{
		Space: "sp-alice", Device: "pc-b", Files: []File{{Path: "WTF/a.lua", Content: "x", Hash: "h1"}},
	}); r.Code != 403 {
		t.Fatalf("expected 403 for viewer commit, got %d", r.Code)
	}

	// Alice promotes Bob to editor -> can commit, cannot rollback
	r = doJSONReq(t, h, "POST", "/v1/spaces/members/role", aliceAuth.AccessToken, map[string]string{
		"space": "sp-alice", "user": "bob", "role": "editor",
	})
	if r.Code != 200 {
		t.Fatalf("role update failed: %d %s", r.Code, r.Body.String())
	}
	r = doJSONReq(t, h, "POST", "/v1/sync/commit", bobAuth.AccessToken, commitRequest{
		Space: "sp-alice", Device: "pc-b", Files: []File{{Path: "WTF/a.lua", Content: "x", Hash: "h1"}},
	})
	if r.Code != 200 {
		t.Fatalf("expected 200 for editor commit, got %d %s", r.Code, r.Body.String())
	}
	var cr struct {
		Version Version `json:"version"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &cr)

	if r = doJSONReq(t, h, "POST", "/v1/sync/rollback", bobAuth.AccessToken, rollbackRequest{
		Space: "sp-alice", Version: cr.Version.ID, Device: "pc-b",
	}); r.Code != 403 {
		t.Fatalf("expected 403 for editor rollback, got %d", r.Code)
	}

	// Revoking Bob's device blocks Bob's access token immediately
	r = doJSONReq(t, h, "POST", "/v1/devices/revoke", bobAuth.AccessToken, map[string]string{"device": "pc-b"})
	if r.Code != 200 {
		t.Fatalf("device revoke failed: %d %s", r.Code, r.Body.String())
	}
	if r = doJSONReq(t, h, "GET", "/v1/sync/download?space=sp-alice", bobAuth.AccessToken, nil); r.Code != 401 {
		t.Fatalf("expected 401 after device revoke, got %d", r.Code)
	}
}

func TestPasswordResetAndSessionInvalidation(t *testing.T) {
	st := NewStore()
	h := st.Handler()

	r := doJSONReq(t, h, "POST", "/v1/auth/register", "", map[string]string{
		"id": "carol", "name": "Carol", "password": "initial-password-1", "device": "pc-c",
	})
	if r.Code != 200 {
		t.Fatalf("register failed: %d %s", r.Code, r.Body.String())
	}
	var reg struct {
		AccessToken string `json:"accessToken"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &reg)

	// Request reset code
	r = doJSONReq(t, h, "POST", "/v1/auth/reset-request", "", map[string]string{"user": "carol"})
	if r.Code != 200 {
		t.Fatalf("reset-request failed: %d %s", r.Code, r.Body.String())
	}
	var reqResp struct {
		ResetCode string `json:"resetCode"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &reqResp)
	if reqResp.ResetCode == "" {
		t.Fatal("expected non-empty resetCode")
	}

	// Confirm reset
	r = doJSONReq(t, h, "POST", "/v1/auth/reset-confirm", "", map[string]string{
		"user":        "carol",
		"resetCode":   reqResp.ResetCode,
		"newPassword": "updated-password-2",
	})
	if r.Code != 200 {
		t.Fatalf("reset-confirm failed: %d %s", r.Code, r.Body.String())
	}

	// Old token must be invalidated
	if r = doJSONReq(t, h, "GET", "/v1/devices", reg.AccessToken, nil); r.Code != 401 {
		t.Fatalf("expected 401 for old token after reset, got %d", r.Code)
	}

	// Code cannot be reused
	if r = doJSONReq(t, h, "POST", "/v1/auth/reset-confirm", "", map[string]string{
		"user":        "carol",
		"resetCode":   reqResp.ResetCode,
		"newPassword": "another-password-3",
	}); r.Code != 401 {
		t.Fatalf("expected 401 for reused reset code, got %d", r.Code)
	}

	// Login with new password succeeds
	r = doJSONReq(t, h, "POST", "/v1/auth/login", "", map[string]string{
		"id": "carol", "password": "updated-password-2", "device": "pc-c",
	})
	if r.Code != 200 {
		t.Fatalf("login with new password failed: %d %s", r.Code, r.Body.String())
	}
}
