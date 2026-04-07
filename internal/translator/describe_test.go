package translator

import (
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/spicedb"
)

// ---------------------------------------------------------------------------
// Describe()
// ---------------------------------------------------------------------------

func TestDescribe(t *testing.T) {
	tests := []struct {
		name         string
		ps           *PermissionSet
		wantLen      int
		checkIdx     int
		wantLabel    string
		wantDesc     string
		wantKind     string
		wantIndex    int
		wantApproval bool
	}{
		{
			name: "blanket file_read",
			ps: &PermissionSet{
				BlanketPermissions: []BlanketPermission{
					{Category: "file_read", RequiresApproval: boolPtr(false)},
				},
			},
			wantLen:      1,
			checkIdx:     0,
			wantLabel:    "blanket:file_read",
			wantDesc:     "Read any file",
			wantKind:     "blanket",
			wantIndex:    0,
			wantApproval: false,
		},
		{
			name: "blanket bash with approval",
			ps: &PermissionSet{
				BlanketPermissions: []BlanketPermission{
					{Category: "bash", RequiresApproval: boolPtr(true)},
				},
			},
			wantLen:      1,
			checkIdx:     0,
			wantLabel:    "blanket:bash",
			wantDesc:     "Run any bash command",
			wantKind:     "blanket",
			wantIndex:    0,
			wantApproval: true,
		},
		{
			name: "file read permission",
			ps: &PermissionSet{
				FilePermissions: []FilePermission{
					{Path: "/src", Access: "read"},
				},
			},
			wantLen:      1,
			checkIdx:     0,
			wantLabel:    "file:read:/src",
			wantDesc:     "Read files under /src",
			wantKind:     "file",
			wantIndex:    0,
			wantApproval: false,
		},
		{
			name: "file write permission",
			ps: &PermissionSet{
				FilePermissions: []FilePermission{
					{Path: "/project", Access: "write", RequiresApproval: boolPtr(true)},
				},
			},
			wantLen:      1,
			checkIdx:     0,
			wantLabel:    "file:write:/project",
			wantDesc:     "Read & write files under /project",
			wantKind:     "file",
			wantIndex:    0,
			wantApproval: true,
		},
		{
			name: "file with suffix",
			ps: &PermissionSet{
				FilePermissions: []FilePermission{
					{Path: "/src", Suffix: ".go", Access: "read"},
				},
			},
			wantLen:  1,
			checkIdx: 0,
			wantDesc: "Read .go files under /src",
			wantKind: "file",
		},
		{
			name: "bash permission",
			ps: &PermissionSet{
				BashPermissions: []BashPermission{
					{Prefix: "go test", RequiresApproval: boolPtr(false)},
				},
			},
			wantLen:      1,
			checkIdx:     0,
			wantLabel:    "bash:go test",
			wantDesc:     `Run commands starting with "go test"`,
			wantKind:     "bash",
			wantIndex:    0,
			wantApproval: false,
		},
		{
			name: "web permission",
			ps: &PermissionSet{
				WebPermissions: []WebPermission{
					{Domain: "github.com"},
				},
			},
			wantLen:   1,
			checkIdx:  0,
			wantLabel: "web:github.com",
			wantDesc:  `Fetch URLs containing "github.com"`,
			wantKind:  "web",
		},
		{
			name: "mcp exact tool",
			ps: &PermissionSet{
				MCPPermissions: []MCPPermission{
					{ToolName: "mcp__server__tool"},
				},
			},
			wantLen:   1,
			checkIdx:  0,
			wantLabel: "mcp:mcp__server__tool",
			wantDesc:  "Invoke MCP tool mcp__server__tool",
			wantKind:  "mcp",
		},
		{
			name: "mcp prefix",
			ps: &PermissionSet{
				MCPPermissions: []MCPPermission{
					{ToolPrefix: "mcp__server__"},
				},
			},
			wantLen:   1,
			checkIdx:  0,
			wantLabel: "mcp_prefix:mcp__server__",
			wantDesc:  `Invoke MCP tools starting with "mcp__server__"`,
			wantKind:  "mcp",
		},
		{
			name: "mcp with parameter constraint",
			ps: &PermissionSet{
				MCPPermissions: []MCPPermission{
					{ToolName: "mcp__srv__action", ParameterName: "id", ParameterValue: "PRJ-"},
				},
			},
			wantLen:  1,
			checkIdx: 0,
			wantDesc: `Invoke MCP tool mcp__srv__action (only when id starts with "PRJ-")`,
			wantKind: "mcp",
		},
		{
			name: "requires_approval nil defaults to false",
			ps: &PermissionSet{
				BlanketPermissions: []BlanketPermission{
					{Category: "file_read"}, // RequiresApproval nil
				},
			},
			wantLen:      1,
			checkIdx:     0,
			wantApproval: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			descs := Describe(tt.ps)
			if len(descs) != tt.wantLen {
				t.Fatalf("got %d descriptions, want %d", len(descs), tt.wantLen)
			}
			d := descs[tt.checkIdx]
			if tt.wantLabel != "" && d.Label != tt.wantLabel {
				t.Errorf("label = %q, want %q", d.Label, tt.wantLabel)
			}
			if tt.wantDesc != "" && d.Description != tt.wantDesc {
				t.Errorf("description = %q, want %q", d.Description, tt.wantDesc)
			}
			if tt.wantKind != "" && d.Kind != tt.wantKind {
				t.Errorf("kind = %q, want %q", d.Kind, tt.wantKind)
			}
			if d.Index != tt.wantIndex {
				t.Errorf("index = %d, want %d", d.Index, tt.wantIndex)
			}
			if d.RequiresApproval != tt.wantApproval {
				t.Errorf("requiresApproval = %v, want %v", d.RequiresApproval, tt.wantApproval)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// FilterPermissions()
// ---------------------------------------------------------------------------

func TestFilterPermissions(t *testing.T) {
	ps := &PermissionSet{
		BlanketPermissions: []BlanketPermission{
			{Category: "file_read"},
			{Category: "bash"},
		},
		FilePermissions: []FilePermission{
			{Path: "/a", Access: "read"},
			{Path: "/b", Access: "write"},
		},
		BashPermissions: []BashPermission{
			{Prefix: "go test"},
		},
	}

	// Pick blanket[1], file[0], bash[0]
	selected := []PermissionDescription{
		{Kind: "blanket", Index: 1},
		{Kind: "file", Index: 0},
		{Kind: "bash", Index: 0},
	}

	result := FilterPermissions(ps, selected)

	if len(result.BlanketPermissions) != 1 || result.BlanketPermissions[0].Category != "bash" {
		t.Errorf("blanket: got %+v, want [{bash}]", result.BlanketPermissions)
	}
	if len(result.FilePermissions) != 1 || result.FilePermissions[0].Path != "/a" {
		t.Errorf("file: got %+v, want [{/a read}]", result.FilePermissions)
	}
	if len(result.BashPermissions) != 1 || result.BashPermissions[0].Prefix != "go test" {
		t.Errorf("bash: got %+v, want [{go test}]", result.BashPermissions)
	}
	if len(result.WebPermissions) != 0 {
		t.Errorf("web: got %d, want 0", len(result.WebPermissions))
	}
	if len(result.MCPPermissions) != 0 {
		t.Errorf("mcp: got %d, want 0", len(result.MCPPermissions))
	}
}

// ---------------------------------------------------------------------------
// SummarizePermissions()
// ---------------------------------------------------------------------------

func TestSummarizePermissions(t *testing.T) {
	t.Run("empty permissions", func(t *testing.T) {
		out := SummarizePermissions(&PermissionSet{}, "/tmp", nil)
		if !strings.Contains(out, "no granted permissions") {
			t.Errorf("expected 'no granted permissions' in output, got: %s", out)
		}
	})

	t.Run("contains descriptions and cwd", func(t *testing.T) {
		ps := &PermissionSet{
			BlanketPermissions: []BlanketPermission{
				{Category: "file_read", RequiresApproval: boolPtr(false)},
			},
			BashPermissions: []BashPermission{
				{Prefix: "make", RequiresApproval: boolPtr(true)},
			},
		}
		out := SummarizePermissions(ps, "/workspace", nil)
		if !strings.Contains(out, "Read any file") {
			t.Error("missing 'Read any file'")
		}
		if !strings.Contains(out, `"make"`) {
			t.Error("missing bash prefix description")
		}
		if !strings.Contains(out, "(auto-approved)") {
			t.Error("missing '(auto-approved)'")
		}
		if !strings.Contains(out, "(requires approval)") {
			t.Error("missing '(requires approval)'")
		}
		if !strings.Contains(out, "/workspace") {
			t.Error("missing cwd in output")
		}
	})
}

// ---------------------------------------------------------------------------
// stripCodeFences()
// ---------------------------------------------------------------------------

func TestStripCodeFences(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "no fences passthrough",
			input: `{"key":"value"}`,
			want:  `{"key":"value"}`,
		},
		{
			name:  "json fences",
			input: "```json\n{}\n```",
			want:  "{}",
		},
		{
			name:  "plain fences",
			input: "```\nhello\n```",
			want:  "hello",
		},
		{
			name:  "already clean",
			input: "plain text",
			want:  "plain text",
		},
		{
			name:  "with surrounding whitespace",
			input: "  ```json\n{\"a\":1}\n```  ",
			want:  `{"a":1}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripCodeFences(tt.input)
			if got != tt.want {
				t.Errorf("stripCodeFences(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// applyApprovalDefaults()
// ---------------------------------------------------------------------------

func TestApplyApprovalDefaults(t *testing.T) {
	t.Run("blanket defaults", func(t *testing.T) {
		ps := &PermissionSet{
			BlanketPermissions: []BlanketPermission{
				{Category: "file_read"},  // nil -> false
				{Category: "bash"},       // nil -> true
				{Category: "file_write"}, // nil -> true
				{Category: "web_fetch"},  // nil -> false
				{Category: "web_search"}, // nil -> false
				{Category: "agent"},      // nil -> true
				{Category: "mcp"},        // nil -> true
			},
		}
		applyApprovalDefaults(ps)

		expected := []bool{false, true, true, false, false, true, true}
		for i, bp := range ps.BlanketPermissions {
			if bp.RequiresApproval == nil {
				t.Fatalf("blanket[%d] (%s): RequiresApproval is nil", i, bp.Category)
			}
			if *bp.RequiresApproval != expected[i] {
				t.Errorf("blanket %s: got %v, want %v", bp.Category, *bp.RequiresApproval, expected[i])
			}
		}
	})

	t.Run("file read vs write", func(t *testing.T) {
		ps := &PermissionSet{
			FilePermissions: []FilePermission{
				{Path: "/a", Access: "read"},  // nil -> false
				{Path: "/b", Access: "write"}, // nil -> true
			},
		}
		applyApprovalDefaults(ps)

		if *ps.FilePermissions[0].RequiresApproval != false {
			t.Error("file read should default to false")
		}
		if *ps.FilePermissions[1].RequiresApproval != true {
			t.Error("file write should default to true")
		}
	})

	t.Run("bash defaults to true", func(t *testing.T) {
		ps := &PermissionSet{
			BashPermissions: []BashPermission{{Prefix: "ls"}},
		}
		applyApprovalDefaults(ps)
		if *ps.BashPermissions[0].RequiresApproval != true {
			t.Error("bash should default to true")
		}
	})

	t.Run("web defaults to false", func(t *testing.T) {
		ps := &PermissionSet{
			WebPermissions: []WebPermission{{Domain: "example.com"}},
		}
		applyApprovalDefaults(ps)
		if *ps.WebPermissions[0].RequiresApproval != false {
			t.Error("web should default to false")
		}
	})

	t.Run("mcp defaults to true", func(t *testing.T) {
		ps := &PermissionSet{
			MCPPermissions: []MCPPermission{{ToolName: "mcp__s__t"}},
		}
		applyApprovalDefaults(ps)
		if *ps.MCPPermissions[0].RequiresApproval != true {
			t.Error("mcp should default to true")
		}
	})

	t.Run("already set values preserved", func(t *testing.T) {
		ps := &PermissionSet{
			BlanketPermissions: []BlanketPermission{
				{Category: "file_read", RequiresApproval: boolPtr(true)}, // override default
				{Category: "bash", RequiresApproval: boolPtr(false)},     // override default
			},
		}
		applyApprovalDefaults(ps)
		if *ps.BlanketPermissions[0].RequiresApproval != true {
			t.Error("file_read explicit true should be preserved")
		}
		if *ps.BlanketPermissions[1].RequiresApproval != false {
			t.Error("bash explicit false should be preserved")
		}
	})
}

// ---------------------------------------------------------------------------
// filterEnv()
// ---------------------------------------------------------------------------

func TestFilterEnv(t *testing.T) {
	env := []string{
		"HOME=/home/user",
		"ANTHROPIC_API_KEY=secret",
		"PATH=/usr/bin",
		"CLAUDECODE=something",
		"ANTHROPIC_BASE_URL=http://localhost",
	}

	filtered := filterEnv(env, "ANTHROPIC_API_KEY", "CLAUDECODE")

	for _, e := range filtered {
		if strings.HasPrefix(e, "ANTHROPIC_API_KEY=") {
			t.Error("ANTHROPIC_API_KEY should be removed")
		}
		if strings.HasPrefix(e, "CLAUDECODE=") {
			t.Error("CLAUDECODE should be removed")
		}
	}

	// HOME, PATH, ANTHROPIC_BASE_URL should remain.
	if len(filtered) != 3 {
		t.Errorf("expected 3 remaining vars, got %d: %v", len(filtered), filtered)
	}
}

func TestFilterEnvNoRemovals(t *testing.T) {
	env := []string{"A=1", "B=2"}
	filtered := filterEnv(env, "X", "Y")
	if len(filtered) != 2 {
		t.Errorf("expected 2, got %d", len(filtered))
	}
}

// ---------------------------------------------------------------------------
// PermissionSetToRelationships()
// ---------------------------------------------------------------------------

func TestPermissionSetToRelationships(t *testing.T) {
	t.Run("blanket without approval", func(t *testing.T) {
		ps := &PermissionSet{
			BlanketPermissions: []BlanketPermission{
				{Category: "file_read", RequiresApproval: boolPtr(false)},
			},
		}
		rels := PermissionSetToRelationships(ps)
		assertHasRel(t, rels, spicedb.Relationship{
			ResourceType: "tool_category",
			ResourceID:   "file_read",
			Relation:     "allowed",
		})
		// Should NOT have approval_required
		for _, r := range rels {
			if r.Relation == "approval_required" {
				t.Error("should not have approval_required for RequiresApproval=false")
			}
		}
	})

	t.Run("blanket with approval", func(t *testing.T) {
		ps := &PermissionSet{
			BlanketPermissions: []BlanketPermission{
				{Category: "bash", RequiresApproval: boolPtr(true)},
			},
		}
		rels := PermissionSetToRelationships(ps)
		assertHasRel(t, rels, spicedb.Relationship{
			ResourceType: "tool_category",
			ResourceID:   "bash",
			Relation:     "allowed",
		})
		assertHasRel(t, rels, spicedb.Relationship{
			ResourceType: "tool_category",
			ResourceID:   "bash",
			Relation:     "approval_required",
		})
	})

	t.Run("file read permission", func(t *testing.T) {
		ps := &PermissionSet{
			FilePermissions: []FilePermission{
				{Path: "/src", Access: "read", RequiresApproval: boolPtr(false)},
			},
		}
		rels := PermissionSetToRelationships(ps)

		// Should have file_rule granted + file_resource reader + approval_exempt
		found := findRelsByType(rels, "file_rule")
		if len(found) < 1 {
			t.Fatal("expected at least one file_rule relationship")
		}
		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "file_rule" && r.Relation == "granted" &&
				r.CaveatName == "file_path_match" &&
				r.CaveatContext["allowed_path"] == "/src"
		}, "file_rule granted with path caveat")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "file_resource" && r.Relation == "reader" &&
				r.SubjectType == "file_rule"
		}, "file_resource reader pointing to file_rule")

		// approval_exempt because RequiresApproval=false
		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "file_rule" && r.Relation == "approval_exempt"
		}, "file_rule approval_exempt")
	})

	t.Run("file write with suffix and approval", func(t *testing.T) {
		ps := &PermissionSet{
			FilePermissions: []FilePermission{
				{Path: "/project", Suffix: ".go", Access: "write", RequiresApproval: boolPtr(true)},
			},
		}
		rels := PermissionSetToRelationships(ps)

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "file_rule" && r.Relation == "granted" &&
				r.CaveatName == "file_path_and_suffix_match" &&
				r.CaveatContext["allowed_path"] == "/project" &&
				r.CaveatContext["allowed_suffix"] == ".go"
		}, "file_rule with suffix caveat")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "file_resource" && r.Relation == "writer"
		}, "file_resource writer")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "file_rule" && r.Relation == "approval_required"
		}, "file_rule approval_required")
	})

	t.Run("bash permission", func(t *testing.T) {
		ps := &PermissionSet{
			BashPermissions: []BashPermission{
				{Prefix: "go test", RequiresApproval: boolPtr(true)},
			},
		}
		rels := PermissionSetToRelationships(ps)

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "bash_rule" && r.Relation == "granted" &&
				r.CaveatName == "bash_command_match" &&
				r.CaveatContext["allowed_prefix"] == "go test"
		}, "bash_rule granted")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "bash_resource" && r.Relation == "executor" &&
				r.SubjectType == "bash_rule"
		}, "bash_resource executor")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "bash_rule" && r.Relation == "approval_required"
		}, "bash_rule approval_required")
	})

	t.Run("web permission", func(t *testing.T) {
		ps := &PermissionSet{
			WebPermissions: []WebPermission{
				{Domain: "github.com", RequiresApproval: boolPtr(false)},
			},
		}
		rels := PermissionSetToRelationships(ps)

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "url_rule" && r.Relation == "granted" &&
				r.CaveatName == "url_domain_match" &&
				r.CaveatContext["allowed_domain"] == "github.com"
		}, "url_rule granted")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "web_resource" && r.Relation == "fetcher" &&
				r.SubjectType == "url_rule"
		}, "web_resource fetcher")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "url_rule" && r.Relation == "approval_exempt"
		}, "url_rule approval_exempt")
	})

	t.Run("mcp exact tool", func(t *testing.T) {
		ps := &PermissionSet{
			MCPPermissions: []MCPPermission{
				{ToolName: "mcp__server__tool", RequiresApproval: boolPtr(false)},
			},
		}
		rels := PermissionSetToRelationships(ps)

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_rule" && r.Relation == "granted" &&
				r.CaveatName == ""
		}, "mcp_rule granted (no caveat)")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_tool" && r.ResourceID == "mcp__server__tool" &&
				r.Relation == "invoker" && r.SubjectType == "mcp_rule"
		}, "mcp_tool exact invoker")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_rule" && r.Relation == "approval_exempt"
		}, "mcp_rule approval_exempt")
	})

	t.Run("mcp prefix", func(t *testing.T) {
		ps := &PermissionSet{
			MCPPermissions: []MCPPermission{
				{ToolPrefix: "mcp__server__", RequiresApproval: boolPtr(true)},
			},
		}
		rels := PermissionSetToRelationships(ps)

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_rule" && r.Relation == "granted" &&
				r.CaveatName == "mcp_tool_name_match" &&
				r.CaveatContext["allowed_prefix"] == "mcp__server__"
		}, "mcp_rule granted with prefix caveat")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_tool" && r.ResourceID == "_prefix" &&
				r.Relation == "invoker"
		}, "mcp_tool _prefix invoker")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_rule" && r.Relation == "approval_required"
		}, "mcp_rule approval_required")
	})

	t.Run("mcp parameter constraint", func(t *testing.T) {
		ps := &PermissionSet{
			MCPPermissions: []MCPPermission{
				{
					ToolName:         "mcp__srv__action",
					ParameterName:    "id",
					ParameterValue:   "PRJ-",
					RequiresApproval: boolPtr(true),
				},
			},
		}
		rels := PermissionSetToRelationships(ps)

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_rule" && r.Relation == "granted" &&
				r.CaveatName == "mcp_param_prefix_match" &&
				r.CaveatContext["allowed_prefix"] == "PRJ-"
		}, "mcp_rule granted with param caveat")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_tool" && r.ResourceID == "mcp__srv__action/id" &&
				r.Relation == "invoker"
		}, "mcp_tool with param resource ID")

		assertHasRelMatch(t, rels, func(r spicedb.Relationship) bool {
			return r.ResourceType == "mcp_rule" && r.Relation == "approval_required" &&
				r.CaveatName == "mcp_param_prefix_match"
		}, "mcp_rule approval_required with param caveat")
	})
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func assertHasRel(t *testing.T, rels []spicedb.Relationship, want spicedb.Relationship) {
	t.Helper()
	for _, r := range rels {
		if r.ResourceType == want.ResourceType && r.ResourceID == want.ResourceID && r.Relation == want.Relation {
			return
		}
	}
	t.Errorf("missing relationship: %+v", want)
}

func assertHasRelMatch(t *testing.T, rels []spicedb.Relationship, match func(spicedb.Relationship) bool, desc string) {
	t.Helper()
	for _, r := range rels {
		if match(r) {
			return
		}
	}
	t.Errorf("no relationship matched: %s\n  have: %+v", desc, rels)
}

func findRelsByType(rels []spicedb.Relationship, resourceType string) []spicedb.Relationship {
	var out []spicedb.Relationship
	for _, r := range rels {
		if r.ResourceType == resourceType {
			out = append(out, r)
		}
	}
	return out
}
