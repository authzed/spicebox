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

func TestExclusionsSubtract_AllResources(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	rels := []spicedb.Relationship{
		{ResourceType: "file_rule", ResourceID: "fr-in", Relation: "granted",
			CaveatName:    "file_path_match",
			CaveatContext: map[string]string{"allowed_path": "/project/"}},
		{ResourceType: "file_resource", ResourceID: "files", Relation: "reader",
			SubjectType: "file_rule", SubjectID: "fr-in"},

		{ResourceType: "file_rule", ResourceID: "fr-ex", Relation: "granted",
			CaveatName:    "file_path_equals",
			CaveatContext: map[string]string{"allowed_path": "/project/.env"}},
		{ResourceType: "file_resource", ResourceID: "files", Relation: "read_excluded",
			SubjectType: "file_rule", SubjectID: "fr-ex"},

		{ResourceType: "bash_rule", ResourceID: "br-in", Relation: "granted",
			CaveatName:    "bash_command_match",
			CaveatContext: map[string]string{"allowed_prefix": "npm"}},
		{ResourceType: "bash_resource", ResourceID: "commands", Relation: "executor",
			SubjectType: "bash_rule", SubjectID: "br-in"},

		{ResourceType: "bash_rule", ResourceID: "br-ex", Relation: "granted",
			CaveatName:    "bash_command_match",
			CaveatContext: map[string]string{"allowed_prefix": "npm publish"}},
		{ResourceType: "bash_resource", ResourceID: "commands", Relation: "execute_excluded",
			SubjectType: "bash_rule", SubjectID: "br-ex"},

		{ResourceType: "url_rule", ResourceID: "ur-in", Relation: "granted",
			CaveatName:    "url_domain_match",
			CaveatContext: map[string]string{"allowed_domain": "github.com"}},
		{ResourceType: "web_resource", ResourceID: "web", Relation: "fetcher",
			SubjectType: "url_rule", SubjectID: "ur-in"},

		{ResourceType: "url_rule", ResourceID: "ur-ex", Relation: "granted",
			CaveatName:    "url_domain_match",
			CaveatContext: map[string]string{"allowed_domain": "github.com/evil-org"}},
		{ResourceType: "web_resource", ResourceID: "web", Relation: "fetch_excluded",
			SubjectType: "url_rule", SubjectID: "ur-ex"},

		{ResourceType: "mcp_rule", ResourceID: "mr-in", Relation: "granted",
			CaveatName:    "mcp_tool_name_match",
			CaveatContext: map[string]string{"allowed_prefix": "mcp__linear__"}},
		{ResourceType: "mcp_tool", ResourceID: "_prefix", Relation: "invoker",
			SubjectType: "mcp_rule", SubjectID: "mr-in"},

		{ResourceType: "mcp_rule", ResourceID: "mr-ex", Relation: "granted",
			CaveatName:    "mcp_tool_name_match",
			CaveatContext: map[string]string{"allowed_prefix": "mcp__linear__delete_"}},
		{ResourceType: "mcp_tool", ResourceID: "_prefix", Relation: "invoke_excluded",
			SubjectType: "mcp_rule", SubjectID: "mr-ex"},
	}
	if err := spicedb.WriteRelationships(ctx, srv.Client, rels); err != nil {
		t.Fatalf("write: %v", err)
	}

	type check struct {
		rtype, rid, perm string
		ctx              map[string]string
		wantAllow        bool
	}
	cases := []check{
		{"file_resource", "files", "read", map[string]string{"requested_path": "/project/main.go"}, true},
		{"file_resource", "files", "read", map[string]string{"requested_path": "/project/.env"}, false},
		{"bash_resource", "commands", "execute", map[string]string{"requested_command": "npm test"}, true},
		{"bash_resource", "commands", "execute", map[string]string{"requested_command": "npm publish --tag next"}, false},
		{"web_resource", "web", "fetch", map[string]string{"requested_url": "https://github.com/authzed/spicedb"}, true},
		{"web_resource", "web", "fetch", map[string]string{"requested_url": "https://github.com/evil-org/pkg"}, false},
		{"mcp_tool", "_prefix", "invoke", map[string]string{"requested_tool": "mcp__linear__create_issue"}, true},
		{"mcp_tool", "_prefix", "invoke", map[string]string{"requested_tool": "mcp__linear__delete_issue"}, false},
	}
	for _, c := range cases {
		res, err := spicedb.CheckPermission(ctx, srv.Client, c.rtype, c.rid, c.perm, c.ctx)
		if err != nil {
			t.Fatalf("check %s:%s#%s ctx=%v: %v", c.rtype, c.rid, c.perm, c.ctx, err)
		}
		if res.Allowed != c.wantAllow {
			t.Errorf("%s:%s#%s ctx=%v allowed=%v want=%v reason=%q",
				c.rtype, c.rid, c.perm, c.ctx, res.Allowed, c.wantAllow, res.Reason)
		}
	}
}
