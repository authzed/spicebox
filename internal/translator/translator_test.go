package translator_test

import (
	"context"
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/toolmap"
	"github.com/authzed/spicebox/internal/translator"
)

func TestFixServerInToolName(t *testing.T) {
	tests := []struct {
		name        string
		toolName    string
		serverNames []string
		want        string
	}{
		{
			name:        "already correct",
			toolName:    "mcp__linear-server__get_issue",
			serverNames: []string{"linear-server"},
			want:        "mcp__linear-server__get_issue",
		},
		{
			name:        "short name maps to full server name",
			toolName:    "mcp__linear__get_issue",
			serverNames: []string{"linear-server"},
			want:        "mcp__linear-server__get_issue",
		},
		{
			name:        "prefix only",
			toolName:    "mcp__linear__",
			serverNames: []string{"linear-server"},
			want:        "mcp__linear-server__",
		},
		{
			name:        "no match leaves unchanged",
			toolName:    "mcp__github__create_pr",
			serverNames: []string{"linear-server"},
			want:        "mcp__github__create_pr",
		},
		{
			name:        "case insensitive match",
			toolName:    "mcp__Linear__get_issue",
			serverNames: []string{"linear-server"},
			want:        "mcp__linear-server__get_issue",
		},
		{
			name:        "not an mcp name",
			toolName:    "Bash",
			serverNames: []string{"linear-server"},
			want:        "Bash",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ps := &translator.PermissionSet{
				MCPPermissions: []translator.MCPPermission{
					{ToolName: tt.toolName},
				},
			}
			info := &translator.MCPInfo{ServerNames: tt.serverNames}
			translator.FixMCPServerNames(ps, info)
			got := ps.MCPPermissions[0].ToolName
			if got != tt.want {
				t.Errorf("FixMCPServerNames(%q) = %q, want %q", tt.toolName, got, tt.want)
			}
		})
	}
}

func TestFixServerInToolPrefix(t *testing.T) {
	ps := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{
			{ToolPrefix: "mcp__linear__"},
		},
	}
	info := &translator.MCPInfo{ServerNames: []string{"linear-server"}}
	translator.FixMCPServerNames(ps, info)
	got := ps.MCPPermissions[0].ToolPrefix
	if got != "mcp__linear-server__" {
		t.Errorf("FixMCPServerNames prefix = %q, want %q", got, "mcp__linear-server__")
	}
}

func TestFileApprovalCarveOut(t *testing.T) {
	ctx := context.Background()

	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	// Simulate: "Write to /project (requires approval except for .txt files)"
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{
				Path:             "/project/",
				Suffix:           ".txt",
				Access:           "write",
				RequiresApproval: boolPtr(false), // carve-out: .txt files don't need approval
			},
			{
				Path:             "/project/",
				Access:           "write",
				RequiresApproval: boolPtr(true), // broad rule: approval needed
			},
		},
	}

	rels := translator.PermissionSetToRelationships(ps)
	if err := spicedb.WriteRelationships(ctx, srv.Client, rels); err != nil {
		t.Fatalf("write relationships: %v", err)
	}

	// Case 1: .txt file under /project/ — should be allowed WITHOUT approval.
	txtCaveat := map[string]string{"requested_path": "/project/numbers.txt"}

	writeResult, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write", txtCaveat)
	if err != nil {
		t.Fatalf("write check: %v", err)
	}
	if !writeResult.Allowed {
		t.Fatal("expected write to /project/numbers.txt to be ALLOWED")
	}

	approvalResult, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write_needs_approval", txtCaveat)
	if err != nil {
		t.Fatalf("approval check: %v", err)
	}
	if approvalResult.Allowed {
		t.Fatal("expected /project/numbers.txt to NOT need approval (.txt carve-out)")
	}

	// Case 2: Non-.txt file under /project/ — should need approval.
	goCaveat := map[string]string{"requested_path": "/project/main.go"}

	writeResult2, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write", goCaveat)
	if err != nil {
		t.Fatalf("write check: %v", err)
	}
	if !writeResult2.Allowed {
		t.Fatal("expected write to /project/main.go to be ALLOWED")
	}

	approvalResult2, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write_needs_approval", goCaveat)
	if err != nil {
		t.Fatalf("approval check: %v", err)
	}
	if !approvalResult2.Allowed {
		t.Fatal("expected /project/main.go to NEED approval")
	}

	// Case 3: .txt file in a subdirectory — should also be exempt.
	subTxtCaveat := map[string]string{"requested_path": "/project/sub/notes.txt"}

	writeResult3, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write", subTxtCaveat)
	if err != nil {
		t.Fatalf("write check: %v", err)
	}
	if !writeResult3.Allowed {
		t.Fatal("expected write to /project/sub/notes.txt to be ALLOWED")
	}

	approvalResult3, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write_needs_approval", subTxtCaveat)
	if err != nil {
		t.Fatalf("approval check: %v", err)
	}
	if approvalResult3.Allowed {
		t.Fatal("expected /project/sub/notes.txt to NOT need approval (.txt carve-out)")
	}
}

func boolPtr(b bool) *bool { return &b }

func TestMCPParamPrefixEndToEnd(t *testing.T) {
	ctx := context.Background()

	// Start embedded SpiceDB.
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	// Build a PermissionSet with a param-prefix constraint.
	// Simulate what Claude would produce (wrong server name) and fix it.
	ps := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{
			{
				ToolName:       "mcp__linear__get_issue",
				ParameterName:  "id",
				ParameterValue: "DATA-",
			},
		},
	}

	info := &translator.MCPInfo{ServerNames: []string{"linear-server"}}
	translator.FixMCPServerNames(ps, info)

	// Verify the name was fixed.
	if ps.MCPPermissions[0].ToolName != "mcp__linear-server__get_issue" {
		t.Fatalf("expected tool name fix: got %q", ps.MCPPermissions[0].ToolName)
	}

	// Convert to relationships and write to SpiceDB.
	rels := translator.PermissionSetToRelationships(ps)
	if err := spicedb.WriteRelationships(ctx, srv.Client, rels); err != nil {
		t.Fatalf("write relationships: %v", err)
	}

	// Simulate the hook server check for an MCP tool call.
	// The tool name is the REAL name (linear-server), and input has id=DATA-416.
	params, err := toolmap.MapToolCall(
		"mcp__linear-server__get_issue",
		[]byte(`{"id":"DATA-416"}`),
		"/tmp",
	)
	if err != nil {
		t.Fatalf("map tool call: %v", err)
	}

	// Step 1: blanket check (should fail — no blanket MCP permission).
	blanketResult, err := spicedb.CheckPermission(ctx, srv.Client, "tool_category", "mcp", "use", nil)
	if err != nil {
		t.Fatalf("blanket check: %v", err)
	}
	if blanketResult.Allowed {
		t.Fatal("blanket MCP should not be allowed")
	}

	// Step 2: exact tool check (should fail — relationship is on tool/id, not tool).
	exactResult, err := spicedb.CheckPermission(ctx, srv.Client,
		params.ResourceType, params.ResourceID, params.Permission, params.CaveatContext)
	if err != nil {
		t.Fatalf("exact check: %v", err)
	}
	if exactResult.Allowed {
		t.Fatal("exact tool check should not pass (relationship is on tool/id)")
	}

	// Step 3: fallback checks — one of them should match.
	allowed := false
	for _, fb := range params.FallbackChecks {
		fbResult, fbErr := spicedb.CheckPermission(ctx, srv.Client,
			fb.ResourceType, fb.ResourceID, fb.Permission, fb.CaveatContext)
		if fbErr != nil {
			t.Logf("fallback %s:%s error: %v", fb.ResourceType, fb.ResourceID, fbErr)
			continue
		}
		t.Logf("fallback %s:%s caveat=%v → allowed=%v reason=%s",
			fb.ResourceType, fb.ResourceID, fb.CaveatContext, fbResult.Allowed, fbResult.Reason)
		if fbResult.Allowed {
			allowed = true
			break
		}
	}
	if !allowed {
		t.Fatal("expected fallback param-prefix check to ALLOW mcp__linear-server__get_issue with id=DATA-416")
	}

	// Step 4: verify a non-matching prefix is denied.
	paramsOther, _ := toolmap.MapToolCall(
		"mcp__linear-server__get_issue",
		[]byte(`{"id":"OTHER-123"}`),
		"/tmp",
	)
	denied := true
	for _, fb := range paramsOther.FallbackChecks {
		fbResult, fbErr := spicedb.CheckPermission(ctx, srv.Client,
			fb.ResourceType, fb.ResourceID, fb.Permission, fb.CaveatContext)
		if fbErr != nil {
			continue
		}
		if fbResult.Allowed {
			denied = false
			break
		}
	}
	if !denied {
		t.Fatal("expected OTHER-123 to be DENIED (doesn't start with DATA-)")
	}
}

func TestBuildPromptWithToolkits(t *testing.T) {
	prompt := translator.BuildPrompt(nil, []translator.ToolkitContext{
		{Name: "kubectl", Body: "## Prerequisites\n\nNeeds ~/.kube/config."},
	})
	if !strings.Contains(prompt, "Toolkit context") {
		t.Error("prompt should contain toolkit section header")
	}
	if !strings.Contains(prompt, "--- toolkit: kubectl ---") {
		t.Error("prompt should contain toolkit delimiter")
	}
	if !strings.Contains(prompt, "~/.kube/config") {
		t.Error("prompt should contain toolkit body")
	}
}

func TestBuildPromptWithoutToolkits(t *testing.T) {
	prompt := translator.BuildPrompt(nil, nil)
	if strings.Contains(prompt, "Toolkit context") {
		t.Error("prompt should not contain toolkit section when nil")
	}
}

func TestPermissionSetToRelationshipsWithPrefix(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "docs/**", Access: "read"},
		},
		BashPermissions: []translator.BashPermission{
			{Prefix: "npm test"},
		},
	}

	rels := translator.PermissionSetToRelationshipsWithPrefix(ps, "g-abc123")

	for _, rel := range rels {
		if strings.HasPrefix(rel.ResourceID, "fr_") || strings.HasPrefix(rel.ResourceID, "br_") {
			t.Errorf("expected prefixed rule ID, got %q", rel.ResourceID)
		}
	}

	var hasFileRule, hasBashRule bool
	for _, rel := range rels {
		if rel.ResourceType == "file_rule" && strings.HasPrefix(rel.ResourceID, "g-abc123-") {
			hasFileRule = true
		}
		if rel.ResourceType == "bash_rule" && strings.HasPrefix(rel.ResourceID, "g-abc123-") {
			hasBashRule = true
		}
	}
	if !hasFileRule {
		t.Error("expected file rule with prefix g-abc123-")
	}
	if !hasBashRule {
		t.Error("expected bash rule with prefix g-abc123-")
	}
}

func TestPermissionSetToRelationships_OriginalUnchanged(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "src/**", Access: "read"},
		},
	}
	rels := translator.PermissionSetToRelationships(ps)

	var found bool
	for _, rel := range rels {
		if rel.ResourceType == "file_rule" && rel.ResourceID == "fr_0" {
			found = true
		}
	}
	if !found {
		t.Error("expected original function to still use sequential IDs (fr_0)")
	}
}

func TestRelationships_BasenamePrefixInclusion(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/project/", BasenamePrefix: ".env", Access: "read"},
		},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}
	res, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "read",
		map[string]string{"requested_path": "/project/.env.local"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !res.Allowed {
		t.Fatal("expected /project/.env.local to be allowed via basename-prefix inclusion")
	}
	res2, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "read",
		map[string]string{"requested_path": "/project/main.go"})
	if res2.Allowed {
		t.Fatal("expected /project/main.go NOT to be allowed (doesn't match basename-prefix)")
	}
}

func TestRelationships_BareSessionBlanketFile(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "", Access: "read"},
		},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}
	res, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "read",
		map[string]string{"requested_path": "/anywhere/at/all"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !res.Allowed {
		t.Fatal("expected bare-session blanket read to allow /anywhere/at/all")
	}
}

func TestRelationships_FilePatternExclusion(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "read",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", Path: "/project/", BasenamePrefix: ".env"},
			},
		}},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}

	cases := []struct {
		path string
		want bool
	}{
		{"/project/main.go", true},
		{"/project/.env", false},
		{"/project/.env.local", false},
		{"/project/sub/.env.production", false},
	}
	for _, c := range cases {
		res, err := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "read",
			map[string]string{"requested_path": c.path})
		if err != nil {
			t.Fatalf("check %s: %v", c.path, err)
		}
		if res.Allowed != c.want {
			t.Errorf("path=%q allowed=%v want=%v", c.path, res.Allowed, c.want)
		}
	}
}

func TestRelationships_FileWritePatternExclusion(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", Path: "/project/", Suffix: ".lock"},
			},
		}},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}

	res, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write",
		map[string]string{"requested_path": "/project/go.sum"})
	if !res.Allowed {
		t.Fatal("expected /project/go.sum to be writable")
	}
	res2, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write",
		map[string]string{"requested_path": "/project/package-lock.lock"})
	if res2.Allowed {
		t.Fatal("expected /project/package-lock.lock to be DENIED (suffix exclusion)")
	}
}

func TestRelationships_FilePathsExclusion(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "write",
			Exclusions: []translator.FileExclusion{{
				Kind:  "paths",
				Paths: []string{"/project/main.go", "/project/lib.go"},
			}},
		}},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, p := range []string{"/project/main.go", "/project/lib.go"} {
		res, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write",
			map[string]string{"requested_path": p})
		if res.Allowed {
			t.Errorf("expected %s to be DENIED (excluded snapshot path)", p)
		}
	}
	res, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write",
		map[string]string{"requested_path": "/project/new.go"})
	if !res.Allowed {
		t.Fatal("expected /project/new.go to be writable")
	}
}

func TestRelationships_BashExclusion(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		BashPermissions: []translator.BashPermission{{
			Prefix: "npm",
			Exclusions: []translator.BashExclusion{
				{Prefix: "npm publish"},
			},
		}},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}
	ok, _ := spicedb.CheckPermission(ctx, srv.Client, "bash_resource", "commands", "execute",
		map[string]string{"requested_command": "npm test"})
	if !ok.Allowed {
		t.Fatal("expected npm test allowed")
	}
	no, _ := spicedb.CheckPermission(ctx, srv.Client, "bash_resource", "commands", "execute",
		map[string]string{"requested_command": "npm publish --tag next"})
	if no.Allowed {
		t.Fatal("expected npm publish denied")
	}
}

func TestRelationships_WebExclusion(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		WebPermissions: []translator.WebPermission{{
			Domain: "github.com",
			Exclusions: []translator.WebExclusion{
				{Contains: "github.com/evil-org"},
			},
		}},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}
	ok, _ := spicedb.CheckPermission(ctx, srv.Client, "web_resource", "web", "fetch",
		map[string]string{"requested_url": "https://github.com/authzed"})
	if !ok.Allowed {
		t.Fatal("expected github.com allowed")
	}
	no, _ := spicedb.CheckPermission(ctx, srv.Client, "web_resource", "web", "fetch",
		map[string]string{"requested_url": "https://github.com/evil-org/pkg"})
	if no.Allowed {
		t.Fatal("expected github.com/evil-org denied")
	}
}

func TestRelationships_MCPExclusion(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{{
			ToolPrefix: "mcp__linear__",
			Exclusions: []translator.MCPExclusion{
				{ToolPrefix: "mcp__linear__delete_"},
			},
		}},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}
	ok, _ := spicedb.CheckPermission(ctx, srv.Client, "mcp_tool", "_prefix", "invoke",
		map[string]string{"requested_tool": "mcp__linear__create_issue"})
	if !ok.Allowed {
		t.Fatal("expected linear create allowed")
	}
	no, _ := spicedb.CheckPermission(ctx, srv.Client, "mcp_tool", "_prefix", "invoke",
		map[string]string{"requested_tool": "mcp__linear__delete_issue"})
	if no.Allowed {
		t.Fatal("expected linear delete denied")
	}
}

func TestRelationships_BlanketFileReadNoRewrite(t *testing.T) {
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{{Category: "file_read"}},
	}
	rels := translator.PermissionSetToRelationships(ps)
	var found bool
	for _, r := range rels {
		if r.ResourceType == "tool_category" && r.ResourceID == "file_read" && r.Relation == "allowed" {
			found = true
		}
	}
	if !found {
		t.Error("blanket file_read should still write tool_category relationship")
	}
}

func TestRelationships_BlanketFileReadWritesResourceGrant(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{{Category: "file_read"}},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps)); err != nil {
		t.Fatalf("write: %v", err)
	}
	res, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "read",
		map[string]string{"requested_path": "/anywhere"})
	if !res.Allowed {
		t.Fatal("expected blanket file_read to allow any path via resource check")
	}
}

func TestBuildPrompt_MentionsExclusions(t *testing.T) {
	p := translator.BuildPrompt(nil, nil)
	for _, want := range []string{
		"exclusions",
		"basename_prefix",
		"snapshot_existing",
		"except",
		"newly created",
	} {
		if !strings.Contains(strings.ToLower(p), strings.ToLower(want)) {
			t.Errorf("prompt missing %q", want)
		}
	}
}
