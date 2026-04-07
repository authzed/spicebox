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
