// grant_test.go
package hookserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/authzed/spicebox/internal/translator"
)

func TestSignAndVerifyGrant(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "docs/**", Access: "read"},
		},
	}

	token, err := signGrant(key, ps)
	if err != nil {
		t.Fatalf("signGrant: %v", err)
	}

	got, err := verifyGrant(key, token, 15*60)
	if err != nil {
		t.Fatalf("verifyGrant: %v", err)
	}

	if len(got.FilePermissions) != 1 || got.FilePermissions[0].Path != "docs/**" {
		t.Errorf("round-trip mismatch: got %+v", got)
	}
}

func TestVerifyGrant_TamperedToken(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	ps := &translator.PermissionSet{}
	token, _ := signGrant(key, ps)

	tampered := "X" + token[1:]
	_, err := verifyGrant(key, tampered, 15*60)
	if err == nil {
		t.Fatal("expected error for tampered token")
	}
}

func TestVerifyGrant_Expired(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	ps := &translator.PermissionSet{}
	token, _ := signGrant(key, ps)

	time.Sleep(10 * time.Millisecond)
	_, err := verifyGrant(key, token, 0)
	if err == nil {
		t.Fatal("expected error for expired token")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("expected 'expired' in error, got: %v", err)
	}
}

func TestVerifyGrant_WrongKey(t *testing.T) {
	key1 := make([]byte, 32)
	key2 := make([]byte, 32)
	rand.Read(key1)
	rand.Read(key2)

	ps := &translator.PermissionSet{}
	token, _ := signGrant(key1, ps)

	_, err := verifyGrant(key2, token, 15*60)
	if err == nil {
		t.Fatal("expected error for wrong key")
	}
}

func TestPendingSet_AddAndConsume(t *testing.T) {
	ps := newPendingSet()

	if err := ps.Add("token-hash-1"); err != nil {
		t.Fatal(err)
	}
	if !ps.Consume("token-hash-1") {
		t.Error("expected Consume to return true for added hash")
	}
	if ps.Consume("token-hash-1") {
		t.Error("expected Consume to return false on second call")
	}
}

func TestPendingSet_UnknownHash(t *testing.T) {
	ps := newPendingSet()
	if ps.Consume("never-added") {
		t.Error("expected Consume to return false for unknown hash")
	}
}

func TestPendingSet_Expiry(t *testing.T) {
	ps := newPendingSet()
	ps.addWithTime("old-hash", time.Now().Add(-20*time.Minute))
	if err := ps.Add("fresh-hash"); err != nil {
		t.Fatal(err)
	}

	ps.cleanup(15 * time.Minute)

	if ps.Consume("old-hash") {
		t.Error("expected expired entry to be cleaned up")
	}
	if !ps.Consume("fresh-hash") {
		t.Error("expected fresh entry to survive cleanup")
	}
}

func TestPendingSet_CapacityLimit(t *testing.T) {
	ps := newPendingSet()

	// Fill to capacity.
	for i := 0; i < maxPendingGrants; i++ {
		if err := ps.Add(fmt.Sprintf("hash-%d", i)); err != nil {
			t.Fatalf("Add(%d): unexpected error: %v", i, err)
		}
	}

	// Next add should fail.
	err := ps.Add("one-too-many")
	if err == nil {
		t.Fatal("expected error when pending set is full")
	}
	if !strings.Contains(err.Error(), "too many pending grants") {
		t.Errorf("unexpected error message: %v", err)
	}

	// Consuming one should free a slot.
	ps.Consume("hash-0")
	if err := ps.Add("replacement"); err != nil {
		t.Fatalf("Add after Consume: unexpected error: %v", err)
	}
}

func TestPendingSet_CapacityEvictsExpired(t *testing.T) {
	ps := newPendingSet()

	// Fill with expired entries.
	for i := 0; i < maxPendingGrants; i++ {
		ps.addWithTime(fmt.Sprintf("expired-%d", i), time.Now().Add(-time.Duration(grantMaxAgeSec+1)*time.Second))
	}

	// Add should succeed because expired entries get evicted first.
	if err := ps.Add("fresh"); err != nil {
		t.Fatalf("Add should succeed after evicting expired entries: %v", err)
	}
}

func TestGrantHandler_PrepareAndConfirm(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "docs/**", Access: "read"},
				},
			},
		}, nil
	}

	gh := &GrantHandler{
		signingKey:   key,
		sessionToken: "test-token",
		pending:      newPendingSet(),
		translateFn:  mockTranslate,
		writeRelsFn: func(ctx context.Context, ps *translator.PermissionSet) error {
			return nil
		},
	}

	// Phase 1: Prepare.
	prepBody := `{"token": "test-token", "prompt": "allow read docs/"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(prepBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("prepare: got status %d, body: %s", w.Code, w.Body.String())
	}

	var prepResp grantPrepareResponse
	if err := json.NewDecoder(w.Body).Decode(&prepResp); err != nil {
		t.Fatalf("prepare: decode response: %v", err)
	}
	if len(prepResp.Summary) == 0 {
		t.Error("prepare: expected non-empty summary")
	}
	if prepResp.SignedGrant == "" {
		t.Error("prepare: expected non-empty signed_grant")
	}

	// Phase 2: Bless via pending set (simulates what the hook does).
	if err := gh.pending.Add(hashToken(prepResp.SignedGrant)); err != nil {
		t.Fatal(err)
	}

	// Phase 2: Confirm.
	confBody := fmt.Sprintf(`{"signed_grant": %q}`, prepResp.SignedGrant)
	req2 := httptest.NewRequest(http.MethodPost, "/grant/confirm", bytes.NewBufferString(confBody))
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	gh.HandleConfirm(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("confirm: got status %d, body: %s", w2.Code, w2.Body.String())
	}

	var confResp grantConfirmResponse
	if err := json.NewDecoder(w2.Body).Decode(&confResp); err != nil {
		t.Fatalf("confirm: decode response: %v", err)
	}
	if len(confResp.Granted) == 0 {
		t.Error("confirm: expected non-empty granted list")
	}
}

func TestGrantHandler_Prepare_BadToken(t *testing.T) {
	gh := &GrantHandler{
		sessionToken: "correct-token",
		signingKey:   make([]byte, 32),
	}

	body := `{"token": "wrong-token", "prompt": "test"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestGrantHandler_Prepare_EmptyPrompt(t *testing.T) {
	gh := &GrantHandler{
		sessionToken: "token",
		signingKey:   make([]byte, 32),
	}

	body := `{"token": "token", "prompt": ""}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestGrantHandler_Prepare_TranslatorReturnsNilPermissions(t *testing.T) {
	gh := &GrantHandler{
		sessionToken: "token",
		signingKey:   make([]byte, 32),
		translateFn: func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
			return &translator.TranslateResult{
				Clarification: "What kind of files do you mean?",
			}, nil
		},
	}

	body := `{"token": "token", "prompt": "allow stuff"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "What kind of files") {
		t.Errorf("expected clarification in error, got: %s", w.Body.String())
	}
}

func TestGrantHandler_Confirm_NotInPendingSet(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	ps := &translator.PermissionSet{}
	token, _ := signGrant(key, ps)

	gh := &GrantHandler{
		signingKey: key,
		pending:    newPendingSet(),
	}

	body := fmt.Sprintf(`{"signed_grant": %q}`, token)
	req := httptest.NewRequest(http.MethodPost, "/grant/confirm", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandleConfirm(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", w.Code)
	}
}

func TestGrant_SnapshotExistingAppliedAtGrantTime(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: dir, Access: "write", SnapshotExisting: true},
				},
			},
		}, nil
	}

	var captured *translator.PermissionSet
	gh := &GrantHandler{
		signingKey:   key,
		sessionToken: "test-token",
		cwd:          dir,
		pending:      newPendingSet(),
		translateFn:  mockTranslate,
		writeRelsFn: func(ctx context.Context, ps *translator.PermissionSet) error {
			captured = ps
			return nil
		},
	}

	prepBody := `{"token": "test-token", "prompt": "write newly created files only"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(prepBody))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("prepare: got status %d, body: %s", w.Code, w.Body.String())
	}

	var prepResp grantPrepareResponse
	json.NewDecoder(w.Body).Decode(&prepResp)
	if err := gh.pending.Add(hashToken(prepResp.SignedGrant)); err != nil {
		t.Fatal(err)
	}

	// Create a NEW file after grant was prepared, before confirm. This file
	// should NOT be in the snapshot.
	if err := os.WriteFile(filepath.Join(dir, "new.go"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}

	confBody := fmt.Sprintf(`{"signed_grant": %q}`, prepResp.SignedGrant)
	req2 := httptest.NewRequest(http.MethodPost, "/grant/confirm", bytes.NewBufferString(confBody))
	w2 := httptest.NewRecorder()
	gh.HandleConfirm(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("confirm: got status %d, body: %s", w2.Code, w2.Body.String())
	}

	if captured == nil {
		t.Fatal("writeRelsFn not invoked")
	}
	if len(captured.FilePermissions) != 1 {
		t.Fatalf("want 1 file permission, got %d", len(captured.FilePermissions))
	}
	fp := captured.FilePermissions[0]
	if fp.SnapshotExisting {
		t.Error("SnapshotExisting should be cleared after materialize at grant time")
	}
	if len(fp.Exclusions) != 1 || fp.Exclusions[0].Kind != "paths" {
		t.Fatalf("expected 1 paths-kind exclusion, got %+v", fp.Exclusions)
	}
	paths := fp.Exclusions[0].Paths
	// new.go (created after confirm was initiated) should be in the snapshot because
	// Materialize runs at confirm time, after new.go exists.
	if len(paths) != 3 {
		t.Errorf("expected 3 files in snapshot, got %d: %v", len(paths), paths)
	}
}

func TestGrantHandler_Prepare_RejectsExplicitExclusions(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				BashPermissions: []translator.BashPermission{{
					Prefix:     "npm",
					Exclusions: []translator.BashExclusion{{Prefix: "npm publish"}},
				}},
			},
		}, nil
	}

	gh := &GrantHandler{
		signingKey:   key,
		sessionToken: "test-token",
		pending:      newPendingSet(),
		translateFn:  mockTranslate,
		writeRelsFn: func(ctx context.Context, ps *translator.PermissionSet) error {
			t.Fatal("writeRelsFn should not be called when exclusions are present")
			return nil
		},
	}

	body := `{"token": "test-token", "prompt": "allow npm except npm publish"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("expected 409 Conflict, got %d: %s", w.Code, w.Body.String())
	}

	var resp grantErrorResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if !strings.Contains(resp.Error, "exclusion rules") {
		t.Errorf("expected error about exclusion rules, got: %s", resp.Error)
	}
	if !strings.Contains(resp.Error, "npm publish") {
		t.Errorf("expected mention of npm publish in error, got: %s", resp.Error)
	}
}

func TestGrantHandler_Prepare_RejectsExclusionConflicts(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/project/.env", Access: "write"},
				},
			},
		}, nil
	}

	exclusionCheck := func(ps *translator.PermissionSet) []string {
		return []string{`write access to "/project/.env" is blocked by an exclusion rule`}
	}

	gh := &GrantHandler{
		signingKey:       key,
		sessionToken:     "test-token",
		pending:          newPendingSet(),
		translateFn:      mockTranslate,
		exclusionCheckFn: exclusionCheck,
		writeRelsFn: func(ctx context.Context, ps *translator.PermissionSet) error {
			t.Fatal("writeRelsFn should not be called when conflicts exist")
			return nil
		},
	}

	body := `{"token": "test-token", "prompt": "allow writing .env files"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("expected 409 Conflict, got %d: %s", w.Code, w.Body.String())
	}

	var resp grantErrorResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if !strings.Contains(resp.Error, "exclusion rules") {
		t.Errorf("expected error about exclusion rules, got: %s", resp.Error)
	}
	if !strings.Contains(resp.Error, ".env") {
		t.Errorf("expected mention of .env in error, got: %s", resp.Error)
	}
}

func TestGrantHandler_Prepare_AllowsNonConflictingGrant(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/project/src", Access: "write"},
				},
			},
		}, nil
	}

	exclusionCheck := func(ps *translator.PermissionSet) []string {
		return nil // no conflicts
	}

	gh := &GrantHandler{
		signingKey:       key,
		sessionToken:     "test-token",
		pending:          newPendingSet(),
		translateFn:      mockTranslate,
		exclusionCheckFn: exclusionCheck,
		writeRelsFn: func(ctx context.Context, ps *translator.PermissionSet) error {
			return nil
		},
	}

	body := `{"token": "test-token", "prompt": "allow writing src files"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGrantHandler_Prepare_RejectsFileExclusions(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{{
					Path: "/project", Access: "write",
					Exclusions: []translator.FileExclusion{
						{Kind: "pattern", BasenamePrefix: ".env"},
					},
				}},
			},
		}, nil
	}

	gh := &GrantHandler{
		signingKey:   key,
		sessionToken: "test-token",
		pending:      newPendingSet(),
		translateFn:  mockTranslate,
	}

	body := `{"token": "test-token", "prompt": "allow write except .env"}`
	req := httptest.NewRequest(http.MethodPost, "/grant/prepare", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	gh.HandlePrepare(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
}
