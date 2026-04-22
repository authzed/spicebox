package schema_test

import (
	"context"
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/schema"
	"github.com/authzed/spicebox/internal/spicedb"
)

// TestBasenamePrefixCaveat_Match verifies the new file_path_and_basename_prefix_match
// caveat matches when the basename of requested_path starts with allowed_basename_prefix
// AND requested_path starts with allowed_path.
func TestBasenamePrefixCaveat_Match(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	rels := []spicedb.Relationship{
		{
			ResourceType: "file_rule",
			ResourceID:   "r1",
			Relation:     "granted",
			CaveatName:   "file_path_and_basename_prefix_match",
			CaveatContext: map[string]string{
				"allowed_path":            "/project/",
				"allowed_basename_prefix": ".env",
			},
		},
		{
			ResourceType: "file_resource",
			ResourceID:   "files",
			Relation:     "reader",
			SubjectType:  "file_rule",
			SubjectID:    "r1",
		},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, rels); err != nil {
		t.Fatalf("write: %v", err)
	}

	cases := []struct {
		path string
		want bool
	}{
		{"/project/.env", true},
		{"/project/.env.local", true},
		{"/project/sub/.env.production", true},
		{"/project/main.go", false},
		{"/project/sub/main.go", false},
		{"/other/.env", false},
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

	if want := "file_path_and_basename_prefix_match"; !strings.Contains(schema.Schema, want) {
		t.Errorf("schema missing caveat %q", want)
	}
}

func TestFilePathEqualsCaveat_Match(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	rels := []spicedb.Relationship{
		{
			ResourceType:  "file_rule",
			ResourceID:    "eq1",
			Relation:      "granted",
			CaveatName:    "file_path_equals",
			CaveatContext: map[string]string{"allowed_path": "/project/main.go"},
		},
		{
			ResourceType: "file_resource",
			ResourceID:   "files",
			Relation:     "reader",
			SubjectType:  "file_rule",
			SubjectID:    "eq1",
		},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, rels); err != nil {
		t.Fatalf("write: %v", err)
	}

	cases := []struct {
		path string
		want bool
	}{
		{"/project/main.go", true},
		{"/project/main.gox", false},
		{"/project/main.go/child", false},
		{"/project/other.go", false},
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

func TestBareSessionGrants_AllRuleTypes(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	rels := []spicedb.Relationship{
		{ResourceType: "file_rule", ResourceID: "fbare", Relation: "granted"},
		{ResourceType: "file_resource", ResourceID: "files", Relation: "reader",
			SubjectType: "file_rule", SubjectID: "fbare"},

		{ResourceType: "bash_rule", ResourceID: "bbare", Relation: "granted"},
		{ResourceType: "bash_resource", ResourceID: "commands", Relation: "executor",
			SubjectType: "bash_rule", SubjectID: "bbare"},

		{ResourceType: "url_rule", ResourceID: "ubare", Relation: "granted"},
		{ResourceType: "web_resource", ResourceID: "web", Relation: "fetcher",
			SubjectType: "url_rule", SubjectID: "ubare"},

		{ResourceType: "mcp_rule", ResourceID: "mbare", Relation: "granted"},
		{ResourceType: "mcp_tool", ResourceID: "mcp__anything__here", Relation: "invoker",
			SubjectType: "mcp_rule", SubjectID: "mbare"},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, rels); err != nil {
		t.Fatalf("write: %v", err)
	}

	checks := []struct {
		rtype, rid, perm string
		ctx              map[string]string
	}{
		{"file_resource", "files", "read", map[string]string{"requested_path": "/anywhere"}},
		{"bash_resource", "commands", "execute", map[string]string{"requested_command": "rm -rf /"}},
		{"web_resource", "web", "fetch", map[string]string{"requested_url": "https://evil.example/path"}},
		{"mcp_tool", "mcp__anything__here", "invoke", nil},
	}
	for _, c := range checks {
		res, err := spicedb.CheckPermission(ctx, srv.Client, c.rtype, c.rid, c.perm, c.ctx)
		if err != nil {
			t.Fatalf("check %s:%s#%s: %v", c.rtype, c.rid, c.perm, err)
		}
		if !res.Allowed {
			t.Errorf("expected bare-session grant to allow %s:%s#%s, got reason=%q",
				c.rtype, c.rid, c.perm, res.Reason)
		}
	}
}
