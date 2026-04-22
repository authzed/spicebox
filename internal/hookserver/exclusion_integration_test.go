package hookserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/authzed/spicebox/internal/hookserver"
	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/translator"
)

type exclusionTestEnv struct {
	handler *hookserver.Handler
	srv     *spicedb.Server
	cwd     string
}

func newExclusionTestEnv(t *testing.T, ps *translator.PermissionSet, cwd string) *exclusionTestEnv {
	t.Helper()
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Stop() })
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write rels: %v", err)
	}
	return &exclusionTestEnv{
		handler: hookserver.NewHandler(srv.Client, cwd, nil, nil, ""),
		srv:     srv,
		cwd:     cwd,
	}
}

func (e *exclusionTestEnv) call(t *testing.T, toolName, toolInput string) hookserver.HookResponse {
	t.Helper()
	body, _ := json.Marshal(hookserver.HookRequest{
		ToolName:  toolName,
		ToolInput: json.RawMessage(toolInput),
	})
	req := httptest.NewRequest(http.MethodPost, "/check", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	e.handler.ServeHTTP(w, req)
	var resp hookserver.HookResponse
	json.NewDecoder(w.Body).Decode(&resp)
	return resp
}

// allowed returns true if the response permits the tool call. A missing
// hookSpecificOutput is treated as "no opinion", which Claude Code treats as
// defer-to-user; for these tests we treat that as allow since hard-deny sets
// permissionDecision="deny" explicitly.
func allowed(resp hookserver.HookResponse) bool {
	if resp.HookSpecificOutput == nil {
		return true
	}
	return resp.HookSpecificOutput.PermissionDecision != "deny"
}

func mustAllow(t *testing.T, env *exclusionTestEnv, tool, input string) {
	t.Helper()
	resp := env.call(t, tool, input)
	if !allowed(resp) {
		t.Errorf("expected ALLOW for %s %s; got deny (reason=%q)", tool, input,
			resp.HookSpecificOutput.PermissionDecisionReason)
	}
}

func mustDeny(t *testing.T, env *exclusionTestEnv, tool, input string) {
	t.Helper()
	resp := env.call(t, tool, input)
	if allowed(resp) {
		t.Errorf("expected DENY for %s %s; got allow", tool, input)
	}
}

func TestExclusion_FileBasenamePrefix(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path: "/project/", Access: "write",
			Exclusions: []translator.FileExclusion{{Kind: "pattern", BasenamePrefix: ".env"}},
		}},
	}
	env := newExclusionTestEnv(t, ps, "/project")
	mustAllow(t, env, "Edit", `{"file_path":"/project/main.go"}`)
	mustDeny(t, env, "Edit", `{"file_path":"/project/.env"}`)
	mustDeny(t, env, "Edit", `{"file_path":"/project/sub/.env.production"}`)
}

func TestExclusion_FileSnapshotExisting(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.go")
	if err := os.WriteFile(existing, []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: dir, Access: "read"},
			{Path: dir, Access: "write", SnapshotExisting: true},
		},
	}
	out, _, err := translator.Materialize(context.Background(), ps, dir, translator.MaterializeOptions{MaxFiles: 100})
	if err != nil {
		t.Fatal(err)
	}
	env := newExclusionTestEnv(t, out, dir)

	mustAllow(t, env, "Read", `{"file_path":"`+existing+`"}`)
	mustDeny(t, env, "Edit", `{"file_path":"`+existing+`"}`)
	mustAllow(t, env, "Write", `{"file_path":"`+filepath.Join(dir, "new.go")+`"}`)
}

func TestExclusion_BashPrefix(t *testing.T) {
	ps := &translator.PermissionSet{
		BashPermissions: []translator.BashPermission{{
			Prefix: "npm",
			Exclusions: []translator.BashExclusion{
				{Prefix: "npm publish"},
			},
		}},
	}
	env := newExclusionTestEnv(t, ps, "/tmp")
	mustAllow(t, env, "Bash", `{"command":"npm test"}`)
	mustDeny(t, env, "Bash", `{"command":"npm publish --tag next"}`)
}

func TestExclusion_WebContains(t *testing.T) {
	ps := &translator.PermissionSet{
		WebPermissions: []translator.WebPermission{{
			Domain: "github.com",
			Exclusions: []translator.WebExclusion{
				{Contains: "github.com/evil-org"},
			},
		}},
	}
	env := newExclusionTestEnv(t, ps, "/tmp")
	mustAllow(t, env, "WebFetch", `{"url":"https://github.com/authzed/spicedb"}`)
	mustDeny(t, env, "WebFetch", `{"url":"https://github.com/evil-org/pkg"}`)
}

func TestExclusion_MCPToolPrefix(t *testing.T) {
	ps := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{{
			ToolPrefix: "mcp__linear__",
			Exclusions: []translator.MCPExclusion{
				{ToolPrefix: "mcp__linear__delete_"},
			},
		}},
	}
	env := newExclusionTestEnv(t, ps, "/tmp")
	mustAllow(t, env, "mcp__linear__create_issue", `{}`)
	mustDeny(t, env, "mcp__linear__delete_issue", `{}`)
}
