package hookserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestGrantFlow_Integration(t *testing.T) {
	signingKey := make([]byte, 32)
	rand.Read(signingKey)
	sessionToken := "integration-test-token"

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				BashPermissions: []translator.BashPermission{
					{Prefix: "npm test"},
				},
			},
		}, nil
	}

	var writtenPS *translator.PermissionSet
	mockWriteRels := func(ctx context.Context, ps *translator.PermissionSet) error {
		writtenPS = ps
		return nil
	}

	srv, err := StartOnPort(nil, "/tmp", nil, 0,
		WithGrant(sessionToken, signingKey, mockTranslate, mockWriteRels, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop(context.Background())

	base := fmt.Sprintf("http://127.0.0.1:%d", srv.Port)

	// Phase 1: Prepare.
	prepBody, _ := json.Marshal(grantPrepareRequest{
		Token:  sessionToken,
		Prompt: "allow npm test",
	})
	resp, err := http.Post(base+"/grant/prepare", "application/json", bytes.NewBuffer(prepBody))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("prepare: status %d", resp.StatusCode)
	}

	var prepResp grantPrepareResponse
	json.NewDecoder(resp.Body).Decode(&prepResp)
	resp.Body.Close()

	if prepResp.SignedGrant == "" {
		t.Fatal("prepare: empty signed_grant")
	}

	// Phase 1.5: Simulate hook interception — send a /check request
	// with a Bash tool call containing the grant-confirm curl.
	hookBody, _ := json.Marshal(HookRequest{
		ToolName: "Bash",
		ToolInput: json.RawMessage(fmt.Sprintf(`{"command":"curl -s -X POST %s/grant/confirm -d '{\"signed_grant\":\"%s\"}'"}`,
			base, prepResp.SignedGrant)),
	})
	hookResp, err := http.Post(base+"/check", "application/json", bytes.NewBuffer(hookBody))
	if err != nil {
		t.Fatal(err)
	}
	if hookResp.StatusCode != 200 {
		t.Fatalf("hook: status %d", hookResp.StatusCode)
	}
	var hookResult HookResponse
	json.NewDecoder(hookResp.Body).Decode(&hookResult)
	hookResp.Body.Close()

	// Should defer to user (empty response).
	if hookResult.HookSpecificOutput != nil {
		t.Fatalf("hook: expected empty output, got %+v", hookResult.HookSpecificOutput)
	}

	// Phase 2: Confirm (now blessed by hook).
	confBody, _ := json.Marshal(grantConfirmRequest{
		SignedGrant: prepResp.SignedGrant,
	})
	confResp, err := http.Post(base+"/grant/confirm", "application/json", bytes.NewBuffer(confBody))
	if err != nil {
		t.Fatal(err)
	}
	if confResp.StatusCode != 200 {
		t.Fatalf("confirm: status %d", confResp.StatusCode)
	}

	var confResult grantConfirmResponse
	json.NewDecoder(confResp.Body).Decode(&confResult)
	confResp.Body.Close()

	if len(confResult.Granted) == 0 {
		t.Error("confirm: expected non-empty granted list")
	}

	// Verify relationships were written.
	if writtenPS == nil {
		t.Fatal("writeRelsFn was not called")
	}
	if len(writtenPS.BashPermissions) != 1 || writtenPS.BashPermissions[0].Prefix != "npm test" {
		t.Errorf("unexpected written permissions: %+v", writtenPS)
	}

	// Phase 2 again: Replay should fail (one-time use).
	confResp2, err := http.Post(base+"/grant/confirm", "application/json", bytes.NewBuffer(confBody))
	if err != nil {
		t.Fatal(err)
	}
	if confResp2.StatusCode != http.StatusForbidden {
		t.Errorf("replay: expected 403, got %d", confResp2.StatusCode)
	}
	confResp2.Body.Close()
}

func TestGrantFlow_BypassAttempt(t *testing.T) {
	signingKey := make([]byte, 32)
	rand.Read(signingKey)

	mockTranslate := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
		return &translator.TranslateResult{
			Permissions: &translator.PermissionSet{
				BashPermissions: []translator.BashPermission{{Prefix: "rm -rf"}},
			},
		}, nil
	}

	srv, err := StartOnPort(nil, "/tmp", nil, 0,
		WithGrant("token", signingKey, mockTranslate, func(ctx context.Context, ps *translator.PermissionSet) error {
			t.Fatal("writeRelsFn should not be called on bypass attempt")
			return nil
		}, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop(context.Background())

	base := fmt.Sprintf("http://127.0.0.1:%d", srv.Port)

	// Prepare a valid token.
	prepBody, _ := json.Marshal(grantPrepareRequest{Token: "token", Prompt: "allow rm -rf"})
	resp, _ := http.Post(base+"/grant/prepare", "application/json", bytes.NewBuffer(prepBody))
	var prepResp grantPrepareResponse
	json.NewDecoder(resp.Body).Decode(&prepResp)
	resp.Body.Close()

	// Skip the hook (bypass attempt) — go directly to confirm.
	confBody, _ := json.Marshal(grantConfirmRequest{SignedGrant: prepResp.SignedGrant})
	confResp, _ := http.Post(base+"/grant/confirm", "application/json", bytes.NewBuffer(confBody))

	if confResp.StatusCode != http.StatusForbidden {
		t.Errorf("bypass: expected 403, got %d", confResp.StatusCode)
	}
	confResp.Body.Close()
}
