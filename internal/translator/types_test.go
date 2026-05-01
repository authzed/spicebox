package translator_test

import (
	"encoding/json"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestUnmarshal_FullExclusionShape(t *testing.T) {
	raw := `{
	  "blanket_permissions": [],
	  "file_permissions": [{
	    "path": "/project/",
	    "access": "write",
	    "basename_prefix": "src_",
	    "snapshot_existing": true,
	    "exclusions": [
	      {"kind": "pattern", "basename_prefix": ".env"},
	      {"kind": "paths", "paths": ["/project/main.go", "/project/lib.go"], "reason": "snapshot"}
	    ]
	  }],
	  "bash_permissions": [{
	    "prefix": "npm",
	    "exclusions": [{"prefix": "npm publish"}]
	  }],
	  "web_permissions": [{
	    "domain": "github.com",
	    "exclusions": [{"contains": "github.com/evil-org"}]
	  }],
	  "mcp_permissions": [{
	    "tool_prefix": "mcp__linear__",
	    "exclusions": [{"tool_prefix": "mcp__linear__delete_"}]
	  }]
	}`

	var ps translator.PermissionSet
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	fp := ps.FilePermissions[0]
	if fp.BasenamePrefix != "src_" {
		t.Errorf("BasenamePrefix=%q want src_", fp.BasenamePrefix)
	}
	if !fp.SnapshotExisting {
		t.Error("SnapshotExisting should be true")
	}
	if len(fp.Exclusions) != 2 {
		t.Fatalf("file exclusions len=%d want 2", len(fp.Exclusions))
	}
	if fp.Exclusions[0].Kind != "pattern" || fp.Exclusions[0].BasenamePrefix != ".env" {
		t.Errorf("file exclusion[0]=%+v", fp.Exclusions[0])
	}
	if fp.Exclusions[1].Kind != "paths" || len(fp.Exclusions[1].Paths) != 2 {
		t.Errorf("file exclusion[1]=%+v", fp.Exclusions[1])
	}

	if got := ps.BashPermissions[0].Exclusions[0].Prefix; got != "npm publish" {
		t.Errorf("bash exclusion prefix=%q", got)
	}
	if got := ps.WebPermissions[0].Exclusions[0].Contains; got != "github.com/evil-org" {
		t.Errorf("web exclusion contains=%q", got)
	}
	if got := ps.MCPPermissions[0].Exclusions[0].ToolPrefix; got != "mcp__linear__delete_" {
		t.Errorf("mcp exclusion tool_prefix=%q", got)
	}
}
