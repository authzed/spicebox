package translator_test

import (
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestHasExplicitExclusions_Empty(t *testing.T) {
	ps := &translator.PermissionSet{}
	if got := translator.HasExplicitExclusions(ps); len(got) != 0 {
		t.Errorf("expected no exclusions, got %v", got)
	}
}

func TestHasExplicitExclusions_Nil(t *testing.T) {
	if got := translator.HasExplicitExclusions(nil); len(got) != 0 {
		t.Errorf("expected no exclusions for nil, got %v", got)
	}
}

func TestHasExplicitExclusions_FileExclusion(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path: "/project", Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", BasenamePrefix: ".env"},
			},
		}},
	}
	got := translator.HasExplicitExclusions(ps)
	if len(got) != 1 {
		t.Fatalf("expected 1 exclusion, got %d: %v", len(got), got)
	}
	if !strings.Contains(got[0], ".env") {
		t.Errorf("expected mention of .env, got %q", got[0])
	}
}

func TestHasExplicitExclusions_BashExclusion(t *testing.T) {
	ps := &translator.PermissionSet{
		BashPermissions: []translator.BashPermission{{
			Prefix:     "npm",
			Exclusions: []translator.BashExclusion{{Prefix: "npm publish"}},
		}},
	}
	got := translator.HasExplicitExclusions(ps)
	if len(got) != 1 {
		t.Fatalf("expected 1 exclusion, got %d", len(got))
	}
	if !strings.Contains(got[0], "npm publish") {
		t.Errorf("expected mention of npm publish, got %q", got[0])
	}
}

func TestHasExplicitExclusions_WebExclusion(t *testing.T) {
	ps := &translator.PermissionSet{
		WebPermissions: []translator.WebPermission{{
			Domain:     "github.com",
			Exclusions: []translator.WebExclusion{{Contains: "evil-org"}},
		}},
	}
	got := translator.HasExplicitExclusions(ps)
	if len(got) != 1 {
		t.Fatalf("expected 1 exclusion, got %d", len(got))
	}
	if !strings.Contains(got[0], "evil-org") {
		t.Errorf("expected mention of evil-org, got %q", got[0])
	}
}

func TestHasExplicitExclusions_MCPExclusion(t *testing.T) {
	ps := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{{
			ToolPrefix: "mcp__linear__",
			Exclusions: []translator.MCPExclusion{{ToolPrefix: "mcp__linear__delete_"}},
		}},
	}
	got := translator.HasExplicitExclusions(ps)
	if len(got) != 1 {
		t.Fatalf("expected 1 exclusion, got %d", len(got))
	}
	if !strings.Contains(got[0], "delete") {
		t.Errorf("expected mention of delete, got %q", got[0])
	}
}

func TestHasExplicitExclusions_NoExclusions(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{Path: "/project", Access: "write"}},
		BashPermissions: []translator.BashPermission{{Prefix: "npm"}},
		WebPermissions:  []translator.WebPermission{{Domain: "github.com"}},
		MCPPermissions:  []translator.MCPPermission{{ToolName: "mcp__linear__get_issue"}},
	}
	if got := translator.HasExplicitExclusions(ps); len(got) != 0 {
		t.Errorf("expected no exclusions, got %v", got)
	}
}

func TestCheckExclusionConflicts_Nil(t *testing.T) {
	if got := translator.CheckExclusionConflicts(nil, nil); len(got) != 0 {
		t.Errorf("expected no conflicts for nil, got %v", got)
	}
}

func TestCheckExclusionConflicts_FileBasenamePrefix(t *testing.T) {
	initial := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path: "/project/", Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", BasenamePrefix: ".env"},
			},
		}},
	}

	tests := []struct {
		name    string
		grant   *translator.PermissionSet
		wantHit bool
	}{
		{
			name: "exact excluded file",
			grant: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/project/.env", Access: "write"},
				},
			},
			wantHit: true,
		},
		{
			name: "excluded file in subdirectory",
			grant: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/project/sub/.env.production", Access: "write"},
				},
			},
			wantHit: true,
		},
		{
			name: "non-excluded file",
			grant: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/project/main.go", Access: "write"},
				},
			},
			wantHit: false,
		},
		{
			name: "directory grant covering excluded files",
			grant: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/project/", Access: "write"},
				},
			},
			wantHit: true,
		},
		{
			name: "outside project",
			grant: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/other/.env", Access: "write"},
				},
			},
			wantHit: false,
		},
		{
			name: "read access not affected by write exclusion",
			grant: &translator.PermissionSet{
				FilePermissions: []translator.FilePermission{
					{Path: "/project/.env", Access: "read"},
				},
			},
			wantHit: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conflicts := translator.CheckExclusionConflicts(initial, tt.grant)
			if tt.wantHit && len(conflicts) == 0 {
				t.Error("expected conflict but got none")
			}
			if !tt.wantHit && len(conflicts) > 0 {
				t.Errorf("expected no conflict but got: %v", conflicts)
			}
		})
	}
}

func TestCheckExclusionConflicts_FileSuffix(t *testing.T) {
	initial := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path: "/project/", Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", Suffix: ".json"},
			},
		}},
	}

	grant := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/project/secrets.json", Access: "write"},
		},
	}
	conflicts := translator.CheckExclusionConflicts(initial, grant)
	if len(conflicts) == 0 {
		t.Error("expected conflict for .json file")
	}

	grantOK := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/project/main.go", Access: "write"},
		},
	}
	conflicts = translator.CheckExclusionConflicts(initial, grantOK)
	if len(conflicts) > 0 {
		t.Errorf("expected no conflict for .go file, got: %v", conflicts)
	}
}

func TestCheckExclusionConflicts_FilePaths(t *testing.T) {
	initial := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path: "/project/", Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "paths", Paths: []string{"/project/secret.txt", "/project/config.yaml"}},
			},
		}},
	}

	grant := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/project/secret.txt", Access: "write"},
		},
	}
	conflicts := translator.CheckExclusionConflicts(initial, grant)
	if len(conflicts) == 0 {
		t.Error("expected conflict for excluded exact path")
	}

	grantDir := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/project/", Access: "write"},
		},
	}
	conflicts = translator.CheckExclusionConflicts(initial, grantDir)
	if len(conflicts) == 0 {
		t.Error("expected conflict for directory covering excluded paths")
	}
}

func TestCheckExclusionConflicts_Bash(t *testing.T) {
	initial := &translator.PermissionSet{
		BashPermissions: []translator.BashPermission{{
			Prefix:     "npm",
			Exclusions: []translator.BashExclusion{{Prefix: "npm publish"}},
		}},
	}

	tests := []struct {
		name    string
		prefix  string
		wantHit bool
	}{
		{"exact excluded prefix", "npm publish", true},
		{"more specific than excluded", "npm publish --tag", true},
		{"broader than excluded", "npm", true},
		{"non-overlapping", "yarn", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			grant := &translator.PermissionSet{
				BashPermissions: []translator.BashPermission{{Prefix: tt.prefix}},
			}
			conflicts := translator.CheckExclusionConflicts(initial, grant)
			if tt.wantHit && len(conflicts) == 0 {
				t.Error("expected conflict but got none")
			}
			if !tt.wantHit && len(conflicts) > 0 {
				t.Errorf("expected no conflict but got: %v", conflicts)
			}
		})
	}
}

func TestCheckExclusionConflicts_Web(t *testing.T) {
	initial := &translator.PermissionSet{
		WebPermissions: []translator.WebPermission{{
			Domain:     "github.com",
			Exclusions: []translator.WebExclusion{{Contains: "github.com/evil-org"}},
		}},
	}

	grant := &translator.PermissionSet{
		WebPermissions: []translator.WebPermission{{Domain: "github.com/evil-org"}},
	}
	conflicts := translator.CheckExclusionConflicts(initial, grant)
	if len(conflicts) == 0 {
		t.Error("expected conflict for excluded domain")
	}

	grantOK := &translator.PermissionSet{
		WebPermissions: []translator.WebPermission{{Domain: "google.com"}},
	}
	conflicts = translator.CheckExclusionConflicts(initial, grantOK)
	if len(conflicts) > 0 {
		t.Errorf("expected no conflict, got: %v", conflicts)
	}
}

func TestCheckExclusionConflicts_MCPToolPrefix(t *testing.T) {
	initial := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{{
			ToolPrefix: "mcp__linear__",
			Exclusions: []translator.MCPExclusion{{ToolPrefix: "mcp__linear__delete_"}},
		}},
	}

	tests := []struct {
		name    string
		grant   translator.MCPPermission
		wantHit bool
	}{
		{"exact excluded tool", translator.MCPPermission{ToolName: "mcp__linear__delete_issue"}, true},
		{"excluded prefix match", translator.MCPPermission{ToolPrefix: "mcp__linear__delete_"}, true},
		{"non-excluded tool", translator.MCPPermission{ToolName: "mcp__linear__create_issue"}, false},
		{"broader prefix", translator.MCPPermission{ToolPrefix: "mcp__linear__"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			grant := &translator.PermissionSet{
				MCPPermissions: []translator.MCPPermission{tt.grant},
			}
			conflicts := translator.CheckExclusionConflicts(initial, grant)
			if tt.wantHit && len(conflicts) == 0 {
				t.Error("expected conflict but got none")
			}
			if !tt.wantHit && len(conflicts) > 0 {
				t.Errorf("expected no conflict but got: %v", conflicts)
			}
		})
	}
}

func TestCheckExclusionConflicts_MCPExactTool(t *testing.T) {
	initial := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{{
			ToolPrefix: "mcp__slack__",
			Exclusions: []translator.MCPExclusion{{ToolName: "mcp__slack__send_message"}},
		}},
	}

	grant := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{
			{ToolName: "mcp__slack__send_message"},
		},
	}
	conflicts := translator.CheckExclusionConflicts(initial, grant)
	if len(conflicts) == 0 {
		t.Error("expected conflict for excluded exact tool")
	}

	grantOK := &translator.PermissionSet{
		MCPPermissions: []translator.MCPPermission{
			{ToolName: "mcp__slack__read_channel"},
		},
	}
	conflicts = translator.CheckExclusionConflicts(initial, grantOK)
	if len(conflicts) > 0 {
		t.Errorf("expected no conflict, got: %v", conflicts)
	}
}

func TestCheckExclusionConflicts_MultipleTypes(t *testing.T) {
	initial := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path: "/project/", Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", BasenamePrefix: ".env"},
			},
		}},
		BashPermissions: []translator.BashPermission{{
			Prefix:     "git",
			Exclusions: []translator.BashExclusion{{Prefix: "git push --force"}},
		}},
	}

	grant := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/project/.env", Access: "write"},
		},
		BashPermissions: []translator.BashPermission{
			{Prefix: "git push --force"},
		},
	}
	conflicts := translator.CheckExclusionConflicts(initial, grant)
	if len(conflicts) < 2 {
		t.Errorf("expected at least 2 conflicts (file + bash), got %d: %v", len(conflicts), conflicts)
	}
}
