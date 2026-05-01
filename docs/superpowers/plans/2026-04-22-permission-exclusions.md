# Permission Exclusions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add first-class exclusion support to SpiceBox permissions (file / bash / web / MCP) including the "existing vs newly created files" snapshot case, translated into SpiceDB rule-subtraction relationships and enforced automatically by the existing hook server.

**Architecture:** Extend the SpiceDB schema with `*_excluded` relations per resource that subtract from `granted` via `check = granted - excluded->check`. Allow rule subjects to be bare `session` (no caveat) so blanket grants become rules inside resources and can be narrowed by exclusions. Introduce a `Materialize` step between translation and relationship-generation that expands `snapshot_existing` directives into explicit path-exclusion lists before TUI review. The hook server skips the `tool_category` shortcut for any category that has resource-level rules so exclusions are honored.

**Tech Stack:** Go 1.25, embedded SpiceDB (authzed-go), bubbletea TUI, caveat CEL expressions, existing in-process Anthropic API calls for translation.

---

## Reference Spec

The design document is at `docs/superpowers/specs/2026-04-21-permission-exclusions-design.md`. Read it before starting.

## File Structure

**Schema (Go string constant):**
- Modify: `internal/schema/schema.go` — new caveats (`file_path_and_basename_prefix_match`, `file_path_equals`); `| session` bare variant on each rule's granted / approval_required / approval_exempt relations; `*_excluded` relations and subtraction on each resource; updated `*_needs_approval` to also subtract exclusions.

**Translator types:**
- Modify: `internal/translator/types.go` — add `BasenamePrefix`, `SnapshotExisting`, `Exclusions` fields to `FilePermission`; add `Exclusions` to `BashPermission`, `WebPermission`, `MCPPermission`; define `FileExclusion`, `BashExclusion`, `WebExclusion`, `MCPExclusion` types.

**Translator prompt:**
- Modify: `internal/translator/prompt.go` — document exclusion fields, basename-prefix, snapshot directive, and the "blanket-with-exclusion rewrites to broad concrete permission" rule.

**Translator materialization:**
- Create: `internal/translator/materialize.go` — `Materialize(ctx, ps, cwd) (*PermissionSet, []string, error)` that walks paths flagged `SnapshotExisting: true` and appends `FileExclusion{Kind: "paths", Paths: ...}` entries.
- Create: `internal/translator/materialize_test.go` — snapshot walks, bounds enforcement, suffix/basename filters during walk.

**Relationship generation:**
- Modify: `internal/translator/translator.go` — emit bare-session grants for maximally-broad inclusions (empty `Path`/`Prefix`/`Domain`/broad `ToolPrefix`); emit `*_excluded` relations per exclusion; extend helpers for new exclusion types.

**Describe / summarize:**
- Modify: `internal/translator/describe.go` — `PermissionDescription` gains `Exclusions []ExclusionDescription`; nested rendering; collapsed path-list summaries; `FilterPermissions` preserves/drops exclusions keyed by index.

**Hook server:**
- Modify: `internal/hookserver/handler.go` — for categories with a resource path, skip the `tool_category` shortcut and rely on the resource check (which now honors exclusions).

**TUI:**
- Modify: `internal/tui/confirm.go` — render exclusions indented under their parent inclusion; collapse large path lists; add keystrokes to expand/toggle individual exclusions.
- Modify: `internal/tui/confirm.go` related tests (new if none exist).

**Main wiring:**
- Modify: `cmd/spicebox/main.go` — call `Materialize` between `Translate` and TUI / relationship write.

**README:**
- Modify: `README.md` — remove the "Suffix exclusions are not yet supported" caveat; document the new `exclusions` syntax and examples.

---

## Task 1: Add basename-prefix caveat to schema and test it against SpiceDB

**Files:**
- Modify: `internal/schema/schema.go`
- Create: `internal/schema/schema_test.go`

- [ ] **Step 1: Write the failing test**

```go
// internal/schema/schema_test.go
package schema_test

import (
	"context"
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

	// Write a file_rule granting reader via the new caveat, then link it as reader
	// of file_resource:files.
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

	// Sanity: schema exposes the caveat name.
	if want := "file_path_and_basename_prefix_match"; !containsString(schema.Schema, want) {
		t.Errorf("schema missing caveat %q", want)
	}
}

func containsString(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || stringsIndex(s, sub) >= 0)
}

// local strings.Index replacement to avoid import churn in this test only
func stringsIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/schema/... -run TestBasenamePrefixCaveat_Match -v`
Expected: FAIL — schema has no `file_path_and_basename_prefix_match` caveat and `file_rule` does not accept it.

- [ ] **Step 3: Add the caveat and extend file_rule.granted**

Edit `internal/schema/schema.go`. Add a new caveat near the existing `file_path_and_suffix_match`:

```go
caveat file_path_and_basename_prefix_match(requested_path string, allowed_path string, allowed_basename_prefix string) {
    requested_path.startsWith(allowed_path) && requested_path.split("/").last().startsWith(allowed_basename_prefix)
}
```

Extend `file_rule.granted`, `file_rule.approval_required`, `file_rule.approval_exempt` to include the new caveat variant:

```
relation granted: session with file_path_match | session with file_path_and_suffix_match | session with file_path_and_basename_prefix_match
relation approval_required: session with file_path_match | session with file_path_and_suffix_match | session with file_path_and_basename_prefix_match
relation approval_exempt: session with file_path_match | session with file_path_and_suffix_match | session with file_path_and_basename_prefix_match
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/schema/... -run TestBasenamePrefixCaveat_Match -v`
Expected: PASS on all cases.

- [ ] **Step 5: Commit**

```bash
git add internal/schema/schema.go internal/schema/schema_test.go
git commit -m "schema: add file_path_and_basename_prefix_match caveat"
```

---

## Task 2: Add file_path_equals caveat for snapshot exclusions

**Files:**
- Modify: `internal/schema/schema.go`
- Modify: `internal/schema/schema_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/schema/schema_test.go`:

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/schema/... -run TestFilePathEqualsCaveat_Match -v`
Expected: FAIL — caveat `file_path_equals` does not exist.

- [ ] **Step 3: Add the caveat and extend file_rule**

In `internal/schema/schema.go` add:

```
caveat file_path_equals(requested_path string, allowed_path string) {
    requested_path == allowed_path
}
```

Extend all three file_rule relations (`granted`, `approval_required`, `approval_exempt`) to include `| session with file_path_equals`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/schema/... -run TestFilePathEqualsCaveat_Match -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/schema/schema.go internal/schema/schema_test.go
git commit -m "schema: add file_path_equals caveat"
```

---

## Task 3: Allow bare-session grants on all rule types

Blanket-with-exclusion requires a maximally-broad inclusion. We express that as a bare `session` subject (no caveat) on each rule type's `granted`/`approval_required`/`approval_exempt` relations.

**Files:**
- Modify: `internal/schema/schema.go`
- Modify: `internal/schema/schema_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/schema/schema_test.go`:

```go
func TestBareSessionGrants_AllRuleTypes(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	rels := []spicedb.Relationship{
		// Bare-session grant on each rule type.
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/schema/... -run TestBareSessionGrants_AllRuleTypes -v`
Expected: FAIL at `WriteRelationships` or check time — rule relations currently require caveats.

- [ ] **Step 3: Extend each rule's relations to accept bare session**

Edit `internal/schema/schema.go`. For each of `file_rule`, `bash_rule`, `url_rule`, `mcp_rule`, append `| session` (no `with`) to the `granted`, `approval_required`, `approval_exempt` unions.

Resulting `file_rule.granted`:

```
relation granted:
    session with file_path_match |
    session with file_path_and_suffix_match |
    session with file_path_and_basename_prefix_match |
    session with file_path_equals |
    session
```

Similarly for `bash_rule` (keep existing `bash_command_match` plus `| session`), `url_rule` (keep `url_domain_match` plus `| session`), and `mcp_rule` (keep `mcp_param_prefix_match` and `mcp_tool_name_match` plus `| session`).

Apply identical updates to each rule's `approval_required` and `approval_exempt` relations.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/schema/... -run TestBareSessionGrants_AllRuleTypes -v`
Expected: PASS.

- [ ] **Step 5: Run full schema suite**

Run: `go test ./internal/schema/... -v`
Expected: all three schema tests pass.

- [ ] **Step 6: Commit**

```bash
git add internal/schema/schema.go internal/schema/schema_test.go
git commit -m "schema: allow bare-session grants on all rule types"
```

---

## Task 4: Add `*_excluded` relations with subtraction on all resources

Resources subtract exclusions from both `check` (granted) and `needs_approval`.

**Files:**
- Modify: `internal/schema/schema.go`
- Modify: `internal/schema/schema_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/schema/schema_test.go`:

```go
func TestExclusionsSubtract_AllResources(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	rels := []spicedb.Relationship{
		// file_resource: grant broad path-prefix read, exclude one exact path.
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

		// bash_resource: grant broad prefix, exclude one sub-prefix.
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

		// web_resource: grant contains=github.com, exclude contains=github.com/evil-org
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

		// mcp_tool: grant via prefix at _prefix resource; exclude via tool-name prefix.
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/schema/... -run TestExclusionsSubtract_AllResources -v`
Expected: FAIL — resources have no `*_excluded` relations.

- [ ] **Step 3: Extend resource definitions**

Edit `internal/schema/schema.go`. Replace the resource definitions:

```
definition file_resource {
    relation reader: file_rule
    relation writer: file_rule
    relation read_excluded: file_rule
    relation write_excluded: file_rule
    permission read  = reader->check - read_excluded->check
    permission write = writer->check - write_excluded->check
    permission read_needs_approval  = (reader->needs_approval - reader->is_exempt) - read_excluded->check
    permission write_needs_approval = (writer->needs_approval - writer->is_exempt) - write_excluded->check
}

definition bash_resource {
    relation executor: bash_rule
    relation execute_excluded: bash_rule
    permission execute = executor->check - execute_excluded->check
    permission execute_needs_approval = (executor->needs_approval - executor->is_exempt) - execute_excluded->check
}

definition web_resource {
    relation fetcher: url_rule
    relation fetch_excluded: url_rule
    relation searcher: session
    relation search_approval_required: session
    permission fetch = fetcher->check - fetch_excluded->check
    permission search = searcher
    permission fetch_needs_approval = (fetcher->needs_approval - fetcher->is_exempt) - fetch_excluded->check
    permission search_needs_approval = search_approval_required
}

definition mcp_tool {
    relation invoker: mcp_rule
    relation invoke_excluded: mcp_rule
    permission invoke = invoker->check - invoke_excluded->check
    permission invoke_needs_approval = (invoker->needs_approval - invoker->is_exempt) - invoke_excluded->check
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/schema/... -run TestExclusionsSubtract_AllResources -v`
Expected: PASS.

- [ ] **Step 5: Run existing translator tests to confirm no regression**

Run: `go test ./internal/translator/... -v`
Expected: existing tests still pass.

- [ ] **Step 6: Commit**

```bash
git add internal/schema/schema.go internal/schema/schema_test.go
git commit -m "schema: add *_excluded relations and subtraction on resources"
```

---

## Task 5: Extend translator types with exclusion fields

**Files:**
- Modify: `internal/translator/types.go`

- [ ] **Step 1: Write the failing test**

Create `internal/translator/types_test.go`:

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/translator/... -run TestUnmarshal_FullExclusionShape -v`
Expected: FAIL — struct fields don't exist.

- [ ] **Step 3: Add types**

Edit `internal/translator/types.go`. Replace the whole file contents with:

```go
package translator

// PermissionSet is the structured output from the Claude API translation.
type PermissionSet struct {
	BlanketPermissions []BlanketPermission `json:"blanket_permissions"`
	FilePermissions    []FilePermission    `json:"file_permissions"`
	BashPermissions    []BashPermission    `json:"bash_permissions"`
	WebPermissions     []WebPermission     `json:"web_permissions"`
	MCPPermissions     []MCPPermission     `json:"mcp_permissions"`
}

// BlanketPermission represents a blanket category permission with optional approval control.
type BlanketPermission struct {
	Category         string `json:"category"`
	RequiresApproval *bool  `json:"requires_approval,omitempty"`
	Warning          string `json:"warning,omitempty"`
	Unmatched        bool   `json:"unmatched,omitempty"`
}

// FilePermission represents a file path prefix and access level.
// Optional inclusion narrowing: Suffix (e.g., ".txt") and BasenamePrefix (e.g., "src_").
// SnapshotExisting, when true, directs Materialize to walk the path at apply time and
// append a paths-kind exclusion covering every file found.
type FilePermission struct {
	Path             string          `json:"path"`
	Suffix           string          `json:"suffix,omitempty"`
	BasenamePrefix   string          `json:"basename_prefix,omitempty"`
	Access           string          `json:"access"`
	SnapshotExisting bool            `json:"snapshot_existing,omitempty"`
	Exclusions       []FileExclusion `json:"exclusions,omitempty"`
	RequiresApproval *bool           `json:"requires_approval,omitempty"`
	Warning          string          `json:"warning,omitempty"`
	Unmatched        bool            `json:"unmatched,omitempty"`
}

// FileExclusion subtracts from a FilePermission. Kind discriminates:
//   - "pattern" uses Path/Suffix/BasenamePrefix (at least one must be set)
//   - "paths"   uses Paths (list of exact paths, typically from a snapshot)
type FileExclusion struct {
	Kind           string   `json:"kind"`
	Path           string   `json:"path,omitempty"`
	Suffix         string   `json:"suffix,omitempty"`
	BasenamePrefix string   `json:"basename_prefix,omitempty"`
	Paths          []string `json:"paths,omitempty"`
	Reason         string   `json:"reason,omitempty"`
}

// BashPermission represents an allowed command prefix with optional exclusions.
type BashPermission struct {
	Prefix           string          `json:"prefix"`
	Exclusions       []BashExclusion `json:"exclusions,omitempty"`
	RequiresApproval *bool           `json:"requires_approval,omitempty"`
	Warning          string          `json:"warning,omitempty"`
	Unmatched        bool            `json:"unmatched,omitempty"`
}

// BashExclusion subtracts a command prefix from a BashPermission.
type BashExclusion struct {
	Prefix string `json:"prefix"`
	Reason string `json:"reason,omitempty"`
}

// WebPermission represents an allowed domain with optional exclusions.
type WebPermission struct {
	Domain           string         `json:"domain"`
	Exclusions       []WebExclusion `json:"exclusions,omitempty"`
	RequiresApproval *bool          `json:"requires_approval,omitempty"`
	Warning          string         `json:"warning,omitempty"`
	Unmatched        bool           `json:"unmatched,omitempty"`
}

// WebExclusion subtracts a URL substring match from a WebPermission. The
// substring uses the same semantics as the url_domain_match caveat's
// `contains`.
type WebExclusion struct {
	Contains string `json:"contains"`
	Reason   string `json:"reason,omitempty"`
}

// MCPTool represents a discovered MCP tool with its name and description.
type MCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// MCPPermission represents access to an MCP tool, optionally with parameter constraints.
// Either ToolName (exact match) or ToolPrefix (startsWith match) should be set, not both.
type MCPPermission struct {
	ToolName         string         `json:"tool_name,omitempty"`
	ToolPrefix       string         `json:"tool_prefix,omitempty"`
	ParameterName    string         `json:"parameter_name,omitempty"`
	ParameterValue   string         `json:"parameter_value,omitempty"`
	Exclusions       []MCPExclusion `json:"exclusions,omitempty"`
	RequiresApproval *bool          `json:"requires_approval,omitempty"`
	Warning          string         `json:"warning,omitempty"`
	Unmatched        bool           `json:"unmatched,omitempty"`
}

// MCPExclusion subtracts a specific or prefix-matched MCP tool from an MCPPermission.
// Exactly one of ToolName or ToolPrefix must be set.
type MCPExclusion struct {
	ToolName       string `json:"tool_name,omitempty"`
	ToolPrefix     string `json:"tool_prefix,omitempty"`
	ParameterName  string `json:"parameter_name,omitempty"`
	ParameterValue string `json:"parameter_value,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// boolPtr returns a pointer to the given bool value.
func boolPtr(b bool) *bool {
	return &b
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/translator/... -run TestUnmarshal_FullExclusionShape -v`
Expected: PASS.

- [ ] **Step 5: Verify no regression elsewhere**

Run: `go build ./...`
Expected: no compile errors. (Downstream code that may break is addressed in later tasks.)

- [ ] **Step 6: Commit**

```bash
git add internal/translator/types.go internal/translator/types_test.go
git commit -m "translator: add exclusion/basename-prefix/snapshot fields to permission types"
```

---

## Task 6: Emit bare-session grants and file-path-and-basename-prefix caveat in relationships

The existing inclusion paths in `PermissionSetToRelationships` need two additions before we write exclusions:

1. Honor `FilePermission.BasenamePrefix` by choosing the `file_path_and_basename_prefix_match` caveat (possibly combined with suffix or bare path).
2. Emit a bare-session grant when a file permission has `Path == "" || Path == "/"` and no suffix/basename-prefix — i.e., a maximally-broad inclusion. Likewise for `BashPermission.Prefix == ""`, `WebPermission.Domain == ""`, and `MCPPermission.ToolPrefix == "mcp__"`.

**Files:**
- Modify: `internal/translator/translator.go`
- Modify: `internal/translator/translator_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/translator/translator_test.go`:

```go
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

	// Empty path = maximally broad inclusion.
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/translator/... -run 'TestRelationships_BasenamePrefix|TestRelationships_BareSession' -v`
Expected: FAIL — basename prefix not emitted; empty path emits a `file_path_match` with `allowed_path=""` which does not function as an always-match.

- [ ] **Step 3: Update file inclusion emission in `permissionSetToRelationships`**

Edit `internal/translator/translator.go`, inside the `for _, fp := range ps.FilePermissions` loop. Replace the caveat-selection block with:

```go
// Choose caveat based on inclusion filters.
var caveatName string
caveatContext := map[string]string{}
bareSession := fp.Path == "" && fp.Suffix == "" && fp.BasenamePrefix == ""
if !bareSession {
	caveatContext["allowed_path"] = fp.Path
	switch {
	case fp.BasenamePrefix != "":
		caveatName = "file_path_and_basename_prefix_match"
		caveatContext["allowed_basename_prefix"] = fp.BasenamePrefix
		// If both suffix and basename_prefix are set we prefer basename_prefix here;
		// suffix-only inclusion stays on the legacy caveat.
	case fp.Suffix != "":
		caveatName = "file_path_and_suffix_match"
		caveatContext["allowed_suffix"] = fp.Suffix
	default:
		caveatName = "file_path_match"
	}
}

// 1. file_rule:<id>#granted@session:current [caveat if any]
grantRel := spicedb.Relationship{
	ResourceType: "file_rule",
	ResourceID:   ruleID,
	Relation:     "granted",
}
if !bareSession {
	grantRel.CaveatName = caveatName
	grantRel.CaveatContext = caveatContext
}
rels = append(rels, grantRel)
```

And update the subsequent approval_required / approval_exempt append blocks so they use the same `caveatName`/`caveatContext`/`bareSession` pair (when `bareSession`, omit CaveatName/CaveatContext).

Apply analogous logic in the `for _, bp := range ps.BashPermissions` loop: when `bp.Prefix == ""`, omit the caveat on all three relations (`granted`, `approval_required`, `approval_exempt`). Same for web (`wp.Domain == ""`) and MCP (`mp.ToolPrefix == "mcp__"` → bare session; this is the blanket-MCP shape).

For MCP specifically, when bare-session AND `ToolName == ""` AND `ToolPrefix == "mcp__"`, route to `mcp_tool:_prefix` like today. For explicit `ToolPrefix != "mcp__"`, keep using `mcp_tool_name_match`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/translator/... -run 'TestRelationships_BasenamePrefix|TestRelationships_BareSession' -v`
Expected: PASS.

- [ ] **Step 5: Run full translator suite**

Run: `go test ./internal/translator/... -v`
Expected: all existing tests still pass (FileApprovalCarveOut, MCPParamPrefix, etc.).

- [ ] **Step 6: Commit**

```bash
git add internal/translator/translator.go internal/translator/translator_test.go
git commit -m "translator: emit basename-prefix and bare-session inclusions"
```

---

## Task 7: Emit exclusion relationships for file pattern exclusions

**Files:**
- Modify: `internal/translator/translator.go`
- Modify: `internal/translator/translator_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/translator/translator_test.go`:

```go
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/translator/... -run TestRelationships_File[A-Z].*PatternExclusion -v`
Expected: FAIL — no exclusion emission yet.

- [ ] **Step 3: Implement pattern exclusion emission**

In `internal/translator/translator.go`, inside the `for _, fp := range ps.FilePermissions` loop, after the inclusion rule and resource relationships are appended, add:

```go
// Exclusions
excludedRelation := "read_excluded"
if fp.Access == "write" {
	excludedRelation = "write_excluded"
}
for _, ex := range fp.Exclusions {
	switch ex.Kind {
	case "pattern":
		exRuleID := gen.next("fr-ex")
		exCaveat, exCtx := fileExclusionCaveat(ex, fp.Path)
		exGrant := spicedb.Relationship{
			ResourceType: "file_rule",
			ResourceID:   exRuleID,
			Relation:     "granted",
		}
		if exCaveat != "" {
			exGrant.CaveatName = exCaveat
			exGrant.CaveatContext = exCtx
		}
		rels = append(rels, exGrant)
		rels = append(rels, spicedb.Relationship{
			ResourceType: "file_resource",
			ResourceID:   "files",
			Relation:     excludedRelation,
			SubjectType:  "file_rule",
			SubjectID:    exRuleID,
		})
	case "paths":
		for _, p := range ex.Paths {
			exRuleID := gen.next("fr-ex")
			rels = append(rels, spicedb.Relationship{
				ResourceType:  "file_rule",
				ResourceID:    exRuleID,
				Relation:      "granted",
				CaveatName:    "file_path_equals",
				CaveatContext: map[string]string{"allowed_path": p},
			})
			rels = append(rels, spicedb.Relationship{
				ResourceType: "file_resource",
				ResourceID:   "files",
				Relation:     excludedRelation,
				SubjectType:  "file_rule",
				SubjectID:    exRuleID,
			})
		}
	}
}
```

Add helper at the bottom of `translator.go` (below `stripCodeFences`):

```go
// fileExclusionCaveat picks the caveat name and context for a pattern-kind
// FileExclusion. The effective path prefix is ex.Path if set, else fallback
// to the parent permission's Path so unscoped exclusions inherit the
// inclusion's scope.
func fileExclusionCaveat(ex FileExclusion, parentPath string) (string, map[string]string) {
	path := ex.Path
	if path == "" {
		path = parentPath
	}
	ctx := map[string]string{}
	// Bare-session exclusion (no fields set) — caller should never reach this,
	// but handle defensively by producing no caveat (matches everything).
	if path == "" && ex.Suffix == "" && ex.BasenamePrefix == "" {
		return "", nil
	}
	ctx["allowed_path"] = path
	switch {
	case ex.BasenamePrefix != "":
		ctx["allowed_basename_prefix"] = ex.BasenamePrefix
		return "file_path_and_basename_prefix_match", ctx
	case ex.Suffix != "":
		ctx["allowed_suffix"] = ex.Suffix
		return "file_path_and_suffix_match", ctx
	default:
		return "file_path_match", ctx
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/translator/... -run 'TestRelationships_FilePatternExclusion|TestRelationships_FileWritePatternExclusion' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/translator/translator.go internal/translator/translator_test.go
git commit -m "translator: emit file pattern exclusion relationships"
```

---

## Task 8: Emit exclusion relationships for `paths` (snapshot) exclusions

Handled in Task 7's `case "paths"`. Add an explicit test exercising many paths.

**Files:**
- Modify: `internal/translator/translator_test.go`

- [ ] **Step 1: Write the failing test**

Append:

```go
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
	// Excluded paths denied.
	for _, p := range []string{"/project/main.go", "/project/lib.go"} {
		res, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write",
			map[string]string{"requested_path": p})
		if res.Allowed {
			t.Errorf("expected %s to be DENIED (excluded snapshot path)", p)
		}
	}
	// A non-excluded file under /project/ is still writable.
	res, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "write",
		map[string]string{"requested_path": "/project/new.go"})
	if !res.Allowed {
		t.Fatal("expected /project/new.go to be writable")
	}
}
```

- [ ] **Step 2: Run test to verify it passes (Task 7 already covers this)**

Run: `go test ./internal/translator/... -run TestRelationships_FilePathsExclusion -v`
Expected: PASS.

- [ ] **Step 3: Commit**

```bash
git add internal/translator/translator_test.go
git commit -m "translator: test snapshot-paths exclusion emission"
```

---

## Task 9: Emit bash / web / MCP exclusion relationships

**Files:**
- Modify: `internal/translator/translator.go`
- Modify: `internal/translator/translator_test.go`

- [ ] **Step 1: Write the failing test**

Append:

```go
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
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/translator/... -run 'TestRelationships_(Bash|Web|MCP)Exclusion' -v`
Expected: FAIL.

- [ ] **Step 3: Implement bash/web/mcp exclusion emission**

In `translator.go`, inside each of the bash / web / mcp inclusion loops, after the inclusion rule + resource relationship is appended, emit exclusion rules and their resource links.

**Bash** (inside the bash loop, after the approval block):

```go
for _, ex := range bp.Exclusions {
	exRuleID := gen.next("br-ex")
	rels = append(rels, spicedb.Relationship{
		ResourceType:  "bash_rule",
		ResourceID:    exRuleID,
		Relation:      "granted",
		CaveatName:    "bash_command_match",
		CaveatContext: map[string]string{"allowed_prefix": ex.Prefix},
	})
	rels = append(rels, spicedb.Relationship{
		ResourceType: "bash_resource",
		ResourceID:   "commands",
		Relation:     "execute_excluded",
		SubjectType:  "bash_rule",
		SubjectID:    exRuleID,
	})
}
```

**Web** (inside the web loop):

```go
for _, ex := range wp.Exclusions {
	exRuleID := gen.next("wr-ex")
	rels = append(rels, spicedb.Relationship{
		ResourceType:  "url_rule",
		ResourceID:    exRuleID,
		Relation:      "granted",
		CaveatName:    "url_domain_match",
		CaveatContext: map[string]string{"allowed_domain": ex.Contains},
	})
	rels = append(rels, spicedb.Relationship{
		ResourceType: "web_resource",
		ResourceID:   "web",
		Relation:     "fetch_excluded",
		SubjectType:  "url_rule",
		SubjectID:    exRuleID,
	})
}
```

**MCP** (inside the mcp loop, for each of the three inclusion branches). Add after the inclusion's approval_exempt block:

```go
for _, ex := range mp.Exclusions {
	exRuleID := gen.next("mr-ex")
	if ex.ToolPrefix != "" {
		rels = append(rels, spicedb.Relationship{
			ResourceType:  "mcp_rule",
			ResourceID:    exRuleID,
			Relation:      "granted",
			CaveatName:    "mcp_tool_name_match",
			CaveatContext: map[string]string{"allowed_prefix": ex.ToolPrefix},
		})
		rels = append(rels, spicedb.Relationship{
			ResourceType: "mcp_tool",
			ResourceID:   "_prefix",
			Relation:     "invoke_excluded",
			SubjectType:  "mcp_rule",
			SubjectID:    exRuleID,
		})
	} else if ex.ToolName != "" && ex.ParameterName != "" && ex.ParameterValue != "" {
		rels = append(rels, spicedb.Relationship{
			ResourceType:  "mcp_rule",
			ResourceID:    exRuleID,
			Relation:      "granted",
			CaveatName:    "mcp_param_prefix_match",
			CaveatContext: map[string]string{"allowed_prefix": ex.ParameterValue},
		})
		rels = append(rels, spicedb.Relationship{
			ResourceType: "mcp_tool",
			ResourceID:   ex.ToolName + "/" + ex.ParameterName,
			Relation:     "invoke_excluded",
			SubjectType:  "mcp_rule",
			SubjectID:    exRuleID,
		})
	} else if ex.ToolName != "" {
		rels = append(rels, spicedb.Relationship{
			ResourceType: "mcp_rule",
			ResourceID:   exRuleID,
			Relation:     "granted",
		})
		rels = append(rels, spicedb.Relationship{
			ResourceType: "mcp_tool",
			ResourceID:   ex.ToolName,
			Relation:     "invoke_excluded",
			SubjectType:  "mcp_rule",
			SubjectID:    exRuleID,
		})
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/translator/... -run 'TestRelationships_(Bash|Web|MCP)Exclusion' -v`
Expected: PASS.

- [ ] **Step 5: Run full translator suite**

Run: `go test ./internal/translator/... -v`
Expected: all pass.

- [ ] **Step 6: Commit**

```bash
git add internal/translator/translator.go internal/translator/translator_test.go
git commit -m "translator: emit bash, web, and MCP exclusion relationships"
```

---

## Task 10: Implement Materialize — snapshot existing files

**Files:**
- Create: `internal/translator/materialize.go`
- Create: `internal/translator/materialize_test.go`

- [ ] **Step 1: Write the failing test**

```go
// internal/translator/materialize_test.go
package translator_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestMaterialize_SnapshotExistingFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go", "c.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "d.go"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:             dir,
			Access:           "write",
			SnapshotExisting: true,
		}},
	}

	out, warnings, err := translator.Materialize(context.Background(), ps, dir, translator.MaterializeOptions{MaxFiles: 100})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if out.FilePermissions[0].SnapshotExisting {
		t.Error("SnapshotExisting should be cleared after materialization")
	}
	if len(out.FilePermissions[0].Exclusions) != 1 {
		t.Fatalf("expected 1 exclusion entry, got %d", len(out.FilePermissions[0].Exclusions))
	}
	ex := out.FilePermissions[0].Exclusions[0]
	if ex.Kind != "paths" {
		t.Errorf("kind=%q", ex.Kind)
	}
	sort.Strings(ex.Paths)
	want := []string{
		filepath.Join(dir, "a.go"),
		filepath.Join(dir, "b.go"),
		filepath.Join(dir, "c.txt"),
		filepath.Join(sub, "d.go"),
	}
	sort.Strings(want)
	if len(ex.Paths) != len(want) {
		t.Fatalf("paths len=%d want=%d (paths=%v)", len(ex.Paths), len(want), ex.Paths)
	}
	for i := range want {
		if ex.Paths[i] != want[i] {
			t.Errorf("paths[%d]=%q want=%q", i, ex.Paths[i], want[i])
		}
	}
}

func TestMaterialize_MaxFilesExceeded(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(filepath.Join(dir, "f"+string(rune('0'+i))+".go"), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:             dir,
			Access:           "write",
			SnapshotExisting: true,
		}},
	}
	out, warnings, err := translator.Materialize(context.Background(), ps, dir, translator.MaterializeOptions{MaxFiles: 3})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(warnings) == 0 {
		t.Error("expected a warning when MaxFiles exceeded")
	}
	if len(out.FilePermissions[0].Exclusions) != 0 {
		t.Error("expected no exclusions when MaxFiles exceeded — partial snapshots are unsafe")
	}
	if !out.FilePermissions[0].SnapshotExisting {
		t.Error("SnapshotExisting should remain set when materialization aborted")
	}
}

func TestMaterialize_NoFlag_NoOp(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "read",
		}},
	}
	out, warnings, err := translator.Materialize(context.Background(), ps, "/project/", translator.MaterializeOptions{MaxFiles: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings=%v", warnings)
	}
	if len(out.FilePermissions[0].Exclusions) != 0 {
		t.Error("no-op case should not add exclusions")
	}
}

func TestMaterialize_HonorsSuffixAndBasenamePrefix(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "keep.go"), []byte{}, 0o644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte{}, 0o644)
	os.WriteFile(filepath.Join(dir, "note.txt"), []byte{}, 0o644)

	// Suffix-restricted inclusion: only .go files should be snapshotted.
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:             dir,
			Suffix:           ".go",
			Access:           "write",
			SnapshotExisting: true,
		}},
	}
	out, _, err := translator.Materialize(context.Background(), ps, dir, translator.MaterializeOptions{MaxFiles: 100})
	if err != nil {
		t.Fatal(err)
	}
	ex := out.FilePermissions[0].Exclusions[0]
	if len(ex.Paths) != 1 || filepath.Base(ex.Paths[0]) != "keep.go" {
		t.Errorf("expected only keep.go in snapshot, got %v", ex.Paths)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/translator/... -run TestMaterialize -v`
Expected: FAIL — `Materialize` does not exist.

- [ ] **Step 3: Create `internal/translator/materialize.go`**

```go
package translator

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/authzed/spicebox/internal/debuglog"
)

// MaterializeOptions bounds the snapshot work.
type MaterializeOptions struct {
	// MaxFiles caps the total number of files in a single snapshot. If
	// exceeded, the snapshot is abandoned (not partially applied) and a
	// warning is returned.
	MaxFiles int
}

// DefaultMaterializeOptions returns production defaults.
func DefaultMaterializeOptions() MaterializeOptions {
	return MaterializeOptions{MaxFiles: 10000}
}

// Materialize expands any FilePermission with SnapshotExisting=true into an
// explicit paths-kind exclusion covering every existing file in scope. The
// input is not mutated; a new PermissionSet is returned. Warnings describe
// non-fatal issues (e.g., max-files exceeded); in those cases the specific
// permission retains SnapshotExisting so the caller can surface it to the
// user instead of silently proceeding with a partial snapshot.
func Materialize(ctx context.Context, ps *PermissionSet, cwd string, opts MaterializeOptions) (*PermissionSet, []string, error) {
	if ps == nil {
		return nil, nil, nil
	}
	if opts.MaxFiles <= 0 {
		opts = DefaultMaterializeOptions()
	}

	out := *ps
	out.FilePermissions = make([]FilePermission, len(ps.FilePermissions))
	copy(out.FilePermissions, ps.FilePermissions)

	var warnings []string

	for i := range out.FilePermissions {
		fp := &out.FilePermissions[i]
		if !fp.SnapshotExisting {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, warnings, err
		}

		root := fp.Path
		if root == "" {
			root = cwd
		}

		paths, exceeded, err := walkSnapshot(root, fp.Suffix, fp.BasenamePrefix, opts.MaxFiles)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("snapshot of %s failed: %v", root, err))
			continue
		}
		if exceeded {
			warnings = append(warnings, fmt.Sprintf("snapshot of %s exceeded MaxFiles=%d; exclusion NOT applied", root, opts.MaxFiles))
			continue
		}

		debuglog.Printf("Materialize: snapshotted %d files under %s", len(paths), root)
		fp.SnapshotExisting = false
		fp.Exclusions = append(fp.Exclusions, FileExclusion{
			Kind:   "paths",
			Paths:  paths,
			Reason: fmt.Sprintf("snapshot of existing files under %s at session start", root),
		})
	}

	return &out, warnings, nil
}

// walkSnapshot enumerates regular files under root, honoring suffix and
// basename-prefix inclusion filters. Returns (paths, exceeded, err). If the
// total number of matching files would exceed max, it short-circuits with
// exceeded=true and an empty slice.
func walkSnapshot(root, suffix, basenamePrefix string, max int) ([]string, bool, error) {
	var paths []string
	exceeded := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Skip inaccessible subtrees rather than abort the whole snapshot.
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		// Regular files only (skip symlinks to avoid escaping root).
		info, statErr := d.Info()
		if statErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		base := filepath.Base(path)
		if suffix != "" && !strings.HasSuffix(base, suffix) {
			return nil
		}
		if basenamePrefix != "" && !strings.HasPrefix(base, basenamePrefix) {
			return nil
		}
		if len(paths) >= max {
			exceeded = true
			return filepath.SkipAll
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, false, err
	}
	if exceeded {
		return nil, true, nil
	}
	return paths, false, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/translator/... -run TestMaterialize -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/translator/materialize.go internal/translator/materialize_test.go
git commit -m "translator: add Materialize for snapshot-existing file expansion"
```

---

## Task 11: Update Describe to nest exclusions under parent inclusion

**Files:**
- Modify: `internal/translator/describe.go`
- Create: `internal/translator/describe_test.go` (or modify if it already exists)

- [ ] **Step 1: Write the failing test**

```go
// internal/translator/describe_test.go
package translator_test

import (
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestDescribe_NestedFileExclusions(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", BasenamePrefix: ".env"},
				{Kind: "paths", Paths: []string{"/project/a.go", "/project/b.go", "/project/c.go"}, Reason: "snapshot"},
			},
		}},
	}
	descs := translator.Describe(ps)
	if len(descs) != 1 {
		t.Fatalf("descs len=%d", len(descs))
	}
	d := descs[0]
	if len(d.Exclusions) != 2 {
		t.Fatalf("exclusions len=%d", len(d.Exclusions))
	}
	if !strings.Contains(strings.ToLower(d.Exclusions[0].Description), ".env") {
		t.Errorf("exclusion[0]=%+v", d.Exclusions[0])
	}
	if !d.Exclusions[1].Collapsed || d.Exclusions[1].Count != 3 {
		t.Errorf("expected collapsed count=3, got %+v", d.Exclusions[1])
	}
}

func TestDescribe_BashExclusion(t *testing.T) {
	ps := &translator.PermissionSet{
		BashPermissions: []translator.BashPermission{{
			Prefix: "npm",
			Exclusions: []translator.BashExclusion{{Prefix: "npm publish"}},
		}},
	}
	descs := translator.Describe(ps)
	if len(descs[0].Exclusions) != 1 || !strings.Contains(descs[0].Exclusions[0].Description, "npm publish") {
		t.Errorf("bash exclusion desc: %+v", descs[0].Exclusions)
	}
}

func TestFilterPermissions_PreservesExclusions(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", BasenamePrefix: ".env"},
			},
		}},
	}
	descs := translator.Describe(ps)
	filtered := translator.FilterPermissions(ps, descs)
	if len(filtered.FilePermissions) != 1 {
		t.Fatalf("filtered file perms=%d", len(filtered.FilePermissions))
	}
	if len(filtered.FilePermissions[0].Exclusions) != 1 {
		t.Error("exclusions dropped during filter")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/translator/... -run 'TestDescribe_|TestFilterPermissions_' -v`
Expected: FAIL — `PermissionDescription.Exclusions` does not exist.

- [ ] **Step 3: Update describe types and functions**

Edit `internal/translator/describe.go`. Add:

```go
// ExclusionDescription describes one exclusion nested under a parent
// PermissionDescription.
type ExclusionDescription struct {
	Description string
	Reason      string
	Collapsed   bool
	Count       int
}
```

Add `Exclusions []ExclusionDescription` to `PermissionDescription`.

Extend `Describe` to populate `Exclusions` for each Kind:

```go
// at the bottom of the file
func describeFileExclusion(ex FileExclusion) ExclusionDescription {
	switch ex.Kind {
	case "paths":
		return ExclusionDescription{
			Description: fmt.Sprintf("%d excluded paths", len(ex.Paths)),
			Collapsed:   true,
			Count:       len(ex.Paths),
			Reason:      ex.Reason,
		}
	case "pattern":
		fallthrough
	default:
		parts := []string{}
		if ex.Path != "" {
			parts = append(parts, "under "+ex.Path)
		}
		if ex.Suffix != "" {
			parts = append(parts, "suffix "+ex.Suffix)
		}
		if ex.BasenamePrefix != "" {
			parts = append(parts, "basename starts with "+ex.BasenamePrefix)
		}
		return ExclusionDescription{
			Description: "files matching: " + strings.Join(parts, ", "),
			Reason:      ex.Reason,
		}
	}
}
```

Update the file loop inside `Describe`:

```go
for i, fp := range ps.FilePermissions {
	verb := "Read"
	if fp.Access == "write" {
		verb = "Read & write"
	}
	approval := fp.RequiresApproval != nil && *fp.RequiresApproval
	desc := fmt.Sprintf("%s files under %s", verb, fp.Path)
	if fp.Suffix != "" {
		desc = fmt.Sprintf("%s %s files under %s", verb, fp.Suffix, fp.Path)
	}
	if fp.BasenamePrefix != "" {
		desc = fmt.Sprintf("%s files under %s (basename starts with %q)", verb, fp.Path, fp.BasenamePrefix)
	}
	var exDescs []ExclusionDescription
	for _, ex := range fp.Exclusions {
		exDescs = append(exDescs, describeFileExclusion(ex))
	}
	descs = append(descs, PermissionDescription{
		Label:            fmt.Sprintf("file:%s:%s", fp.Access, fp.Path),
		Description:      desc,
		Kind:             "file",
		Index:            i,
		RequiresApproval: approval,
		Warning:          fp.Warning,
		Unmatched:        fp.Unmatched,
		Exclusions:       exDescs,
	})
}
```

Do analogous expansions for bash / web / mcp loops:

- Bash: `ExclusionDescription{Description: fmt.Sprintf("commands starting with %q", ex.Prefix)}`
- Web: `ExclusionDescription{Description: fmt.Sprintf("URLs containing %q", ex.Contains)}`
- MCP: describe per-shape like the inclusion (tool_name / tool_prefix / param constraint)

Add `"strings"` import if not already present.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/translator/... -run 'TestDescribe_|TestFilterPermissions_' -v`
Expected: PASS.

- [ ] **Step 5: Also update `SummarizePermissions` to render exclusions inline**

In the Summarize loop in `describe.go`, for each description append `except: ...` fragments when `d.Exclusions` is non-empty. Example:

```go
line := fmt.Sprintf("- %s%s", d.Description, suffix)
if len(d.Exclusions) > 0 {
	var parts []string
	for _, ex := range d.Exclusions {
		parts = append(parts, "except "+ex.Description)
	}
	line += " (" + strings.Join(parts, "; ") + ")"
}
s += line + "\n"
```

- [ ] **Step 6: Run full translator suite**

Run: `go test ./internal/translator/... -v`
Expected: all pass.

- [ ] **Step 7: Commit**

```bash
git add internal/translator/describe.go internal/translator/describe_test.go
git commit -m "translator: describe nests exclusions under parent inclusion"
```

---

## Task 12: Update hook server to route through resource when rules exist

Today the handler returns early on a blanket `tool_category` allow, which would bypass exclusions on a rewritten blanket. The fix: when a category maps to a resource (file_read, file_write, bash, web_fetch, mcp), skip the `tool_category` shortcut — the resource check is authoritative and will honor exclusions.

**Files:**
- Modify: `internal/hookserver/handler.go`
- Modify: `internal/hookserver/handler_test.go` (append)

- [ ] **Step 1: Write the failing test**

Append to `internal/hookserver/handler_test.go`:

```go
func TestHandler_BlanketWithExclusionHonored(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatalf("start spicedb: %v", err)
	}
	defer srv.Stop()

	// "Read any file except /secret/" — expressed as broad file inclusion + exclusion.
	// NOTE: Do NOT also write a tool_category:file_read grant; the translator does
	// that for pure blankets. Here we're verifying that even if something DID write
	// one, the resource-first check wins.
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_read"}, // legacy blanket form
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

	h := hookserver.NewHandler(srv.Client, "/tmp", nil, nil, "")
	// /secret/foo should be denied despite the blanket.
	resp := invokeHandler(t, h, "Read", `{"file_path":"/secret/foo"}`)
	if resp.Allow {
		t.Fatalf("expected /secret/foo DENY; got allow (reason=%q)", resp.Reason)
	}
	resp2 := invokeHandler(t, h, "Read", `{"file_path":"/project/main.go"}`)
	if !resp2.Allow {
		t.Fatalf("expected /project/main.go ALLOW; got deny (reason=%q)", resp2.Reason)
	}
}

// invokeHandler posts a synthetic PreToolUse request and returns the parsed response.
// Add to handler_test.go if not already present; copy the exact signature from existing tests.
```

If `invokeHandler` doesn't exist in the test file, write one now using `httptest.NewRecorder` and the existing `HookRequest` / `HookResponse` types.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/hookserver/... -run TestHandler_BlanketWithExclusionHonored -v`
Expected: FAIL — the blanket shortcut allows the tool call before the resource exclusion is consulted.

- [ ] **Step 3: Gate the blanket shortcut on categories without a resource path**

In `internal/hookserver/handler.go`, replace the blanket-category block (`if params.Category != "" { ... }`) with:

```go
// Skip the blanket tool_category shortcut for any category that has an
// enforceable resource path. The resource check authoritatively evaluates
// granted - excluded, so bypassing it here would cause exclusions to be
// ignored when a user has also granted the matching blanket category.
if params.Category != "" && !categoryHasResource(params.Category) {
	result, err := spicedb.CheckPermission(ctx, h.client, "tool_category", params.Category, "use", nil)
	if err != nil {
		debuglog.Printf("hookserver: blanket check error for %q: %v", params.Category, err)
	} else if result.Allowed {
		if h.checkNeedsApproval(ctx, "tool_category", params.Category, "use", nil) {
			debuglog.Printf("hookserver: ALLOW with approval (blanket %q)", params.Category)
			respondJSON(w, HookResponse{})
			return
		}
		debuglog.Printf("hookserver: ALLOW (blanket %q)", params.Category)
		respondJSON(w, NewAllowResponse())
		return
	}
}
```

Add at the bottom of `handler.go`:

```go
// categoryHasResource reports whether a blanket category's enforcement is also
// routed through a concrete resource definition (file_resource, bash_resource,
// web_resource, mcp_tool). When true, the hook server must rely on the
// resource-level check so exclusions apply.
func categoryHasResource(cat string) bool {
	switch cat {
	case "file_read", "file_write", "bash", "web_fetch", "mcp":
		return true
	}
	return false
}
```

We also need to make the resource check authoritative when a bare-session blanket file/bash/web/mcp rule has been written. `translator.PermissionSetToRelationships` must, for a pure `BlanketPermission{Category: "file_read"}` (no accompanying FilePermission), continue writing the old `tool_category:file_read#allowed@session` relationship so existing behavior is preserved in the no-exclusion case. Add a test for this exact path if unsure:

```go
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
```

But because `categoryHasResource("file_read")` is true, the blanket category check is skipped — which means the blanket alone no longer works. Fix: when the translator emits a pure blanket `file_read`/`file_write`/`bash`/`web_fetch`/`mcp` permission (with no accompanying concrete permission in that category), also emit a bare-session grant on the corresponding resource so the resource check allows it.

Update `PermissionSetToRelationships` blanket loop: for categories in the resource set, emit both the `tool_category` grant AND a bare-session grant on the matching resource. For non-resource categories (agent, web_search, skill, unknown), keep only the `tool_category` grant. Write a test covering this:

```go
func TestRelationships_BlanketFileReadWritesResourceGrant(t *testing.T) {
	ctx := context.Background()
	srv, _ := spicedb.StartServer(ctx)
	defer srv.Stop()
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{{Category: "file_read"}},
	}
	spicedb.WriteRelationships(ctx, srv.Client, translator.PermissionSetToRelationships(ps))
	res, _ := spicedb.CheckPermission(ctx, srv.Client, "file_resource", "files", "read",
		map[string]string{"requested_path": "/anywhere"})
	if !res.Allowed {
		t.Fatal("expected blanket file_read to allow any path via resource check")
	}
}
```

Implement in `translator.go`:

```go
// inside the blanket loop, after the tool_category grant:
switch bp.Category {
case "file_read":
	ruleID := gen.next("blanket-fr")
	rels = append(rels,
		spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "granted"},
		spicedb.Relationship{ResourceType: "file_resource", ResourceID: "files", Relation: "reader",
			SubjectType: "file_rule", SubjectID: ruleID},
	)
case "file_write":
	ruleID := gen.next("blanket-fw")
	rels = append(rels,
		spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "granted"},
		spicedb.Relationship{ResourceType: "file_resource", ResourceID: "files", Relation: "writer",
			SubjectType: "file_rule", SubjectID: ruleID},
	)
case "bash":
	ruleID := gen.next("blanket-br")
	rels = append(rels,
		spicedb.Relationship{ResourceType: "bash_rule", ResourceID: ruleID, Relation: "granted"},
		spicedb.Relationship{ResourceType: "bash_resource", ResourceID: "commands", Relation: "executor",
			SubjectType: "bash_rule", SubjectID: ruleID},
	)
case "web_fetch":
	ruleID := gen.next("blanket-wr")
	rels = append(rels,
		spicedb.Relationship{ResourceType: "url_rule", ResourceID: ruleID, Relation: "granted"},
		spicedb.Relationship{ResourceType: "web_resource", ResourceID: "web", Relation: "fetcher",
			SubjectType: "url_rule", SubjectID: ruleID},
	)
case "mcp":
	ruleID := gen.next("blanket-mr")
	rels = append(rels,
		spicedb.Relationship{ResourceType: "mcp_rule", ResourceID: ruleID, Relation: "granted"},
		spicedb.Relationship{ResourceType: "mcp_tool", ResourceID: "_prefix", Relation: "invoker",
			SubjectType: "mcp_rule", SubjectID: ruleID},
	)
}
```

Approval: if `bp.RequiresApproval` is true, mirror into the rule's `approval_required`. If false, mirror into `approval_exempt`. If nil, defer to the defaults already applied.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/hookserver/... -run TestHandler_BlanketWithExclusionHonored -v`
Expected: PASS.

Run: `go test ./internal/translator/... -v`
Expected: all pass including the two new blanket tests.

- [ ] **Step 5: Run the whole suite**

Run: `go test ./...`
Expected: all pass.

- [ ] **Step 6: Commit**

```bash
git add internal/hookserver/handler.go internal/hookserver/handler_test.go internal/translator/translator.go internal/translator/translator_test.go
git commit -m "hookserver: skip blanket shortcut for categories with resource routing"
```

---

## Task 13: Update translator prompt to teach the model about exclusions

**Files:**
- Modify: `internal/translator/prompt.go`
- Modify: `internal/translator/translator_test.go`

- [ ] **Step 1: Write the failing test**

Append:

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/translator/... -run TestBuildPrompt_MentionsExclusions -v`
Expected: FAIL.

- [ ] **Step 3: Extend the prompt**

Edit `internal/translator/prompt.go`. In `systemPromptBase`, add a new section before the JSON schema describing exclusions:

```
Exclusion support:
- Every concrete permission entry (file, bash, web, MCP) supports an optional "exclusions" array. Exclusions are HARD denials: a tool call matching both inclusion and exclusion is denied, no approval prompt.
- File exclusions are objects with:
  * "kind": either "pattern" (uses path / suffix / basename_prefix) or "paths" (exact list of paths)
  * "path": path prefix to exclude; defaults to the parent inclusion's path if omitted
  * "suffix": extension match, e.g. ".lock"
  * "basename_prefix": filename-prefix match, e.g. ".env" matches .env, .env.local, .env.production
  * "paths": only with kind=paths, a list of exact paths
  * "reason": human-readable rationale (optional)
- Bash exclusions are objects: {"prefix": "npm publish", "reason": "..."}.
- Web exclusions are objects: {"contains": "github.com/evil-org", "reason": "..."} — the substring is matched against the requested URL.
- MCP exclusions mirror MCPPermission: exactly one of "tool_name" or "tool_prefix"; optional "parameter_name" + "parameter_value" for data prefix.

Rewriting "blanket X except Y":
- "Read all files except /secret/" → one FilePermission with path="" access="read" and an exclusion {"kind":"pattern","path":"/secret/"}. Do NOT emit a BlanketPermission in this case.
- "Run any bash except sudo" → one BashPermission with prefix="" and exclusion {"prefix":"sudo"}. Not a blanket.
- "Fetch anything except evil.com" → WebPermission with domain="" and exclusion {"contains":"evil.com"}.
- "Invoke any MCP tool except linear deletes" → MCPPermission with tool_prefix="mcp__" and exclusion {"tool_prefix":"mcp__linear__delete_"}.

Snapshot (existing vs newly created):
- If the user requests semantics like "read/write newly created files, read only for existing files" under some path, emit TWO permissions: (1) a broad read FilePermission for the path, and (2) a write FilePermission for the path with "snapshot_existing": true. SnapshotExisting is a directive: at apply time, SpiceBox walks the directory and materializes every existing file as a paths-kind exclusion, so only files created after session start are writable.
- Only set snapshot_existing when the user asks for a distinction between new and existing files. Never default it on.

Symmetric basename-prefix:
- basename_prefix is ALSO a valid inclusion filter on FilePermission. Use it when the user asks for a glob-like filename match (e.g., ".env*" becomes basename_prefix=".env"). Prefer basename_prefix over suffix when the user's pattern describes a filename prefix.
```

Update the schema example block:

```
{
  "blanket_permissions": [{"category": "file_read"}, ...],
  "file_permissions": [
    {"path": "/project/", "access": "write", "basename_prefix": ".env", "snapshot_existing": false, "exclusions": [{"kind": "pattern", "basename_prefix": ".env"}]},
    ...
  ],
  "bash_permissions": [{"prefix": "npm", "exclusions": [{"prefix": "npm publish"}]}, ...],
  "web_permissions": [{"domain": "github.com", "exclusions": [{"contains": "github.com/evil-org"}]}, ...],
  "mcp_permissions": [{"tool_prefix": "mcp__linear__", "exclusions": [{"tool_prefix": "mcp__linear__delete_"}]}, ...]
}
```

Remove or soften the existing warning block that tells the model "suffix exclusions are not supported — approximate".

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/translator/... -run TestBuildPrompt_MentionsExclusions -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/translator/prompt.go internal/translator/translator_test.go
git commit -m "translator: teach prompt about exclusions, basename-prefix, and snapshots"
```

---

## Task 14: Wire Materialize into cmd/spicebox/main.go

**Files:**
- Modify: `cmd/spicebox/main.go`

- [ ] **Step 1: Understand current flow**

Read lines 540-600 of `cmd/spicebox/main.go` — this is where `Translate` returns `ps` and relationships are written.

- [ ] **Step 2: Insert Materialize call before TUI review and relationship write**

In the claude-agent command flow (around line 577) and the main claude flow (around line 849), after translation and approval defaults but before `PermissionSetToRelationships`, call:

```go
ps, materializeWarnings, err := translator.Materialize(ctx, ps, cwd, translator.DefaultMaterializeOptions())
if err != nil {
	return fmt.Errorf("materialize permissions: %w", err)
}
// Merge warnings into whatever warning collection the flow already uses.
// For claude-agent: warnings = append(warnings, materializeWarnings...)
// For claude:      add to the TUI warnings slice.
```

For the `claude` TUI flow: the TUI receives `warnings` for display; append `materializeWarnings`.
For the `claude-agent` flow: warnings are printed to stderr or shown in the non-interactive approval step; append there too.

- [ ] **Step 3: Run a smoke build**

Run: `go build ./...`
Expected: builds cleanly.

- [ ] **Step 4: Run the full test suite**

Run: `go test ./...`
Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add cmd/spicebox/main.go
git commit -m "cmd/spicebox: materialize snapshot exclusions before enforcement"
```

---

## Task 15: Wire Materialize into grant flow

Mid-session grants go through `PermissionSetToRelationshipsWithPrefix`. The grant handler should also call Materialize so "existing files" in a grant means "existing when the grant is applied".

**Files:**
- Modify: `internal/hookserver/grant.go`
- Modify: `internal/hookserver/grant_test.go`

- [ ] **Step 1: Locate grant materialization point**

Read `internal/hookserver/grant.go`. Find the spot where a translated PermissionSet becomes relationships (likely around where `PermissionSetToRelationshipsWithPrefix` is called).

- [ ] **Step 2: Write the failing test**

Append to `internal/hookserver/grant_test.go`:

```go
func TestGrant_SnapshotExistingAppliedAtGrantTime(t *testing.T) {
	// (Skeleton — adapt to whatever helpers grant_test.go already provides.)
	// 1. Start spicedb + grant handler with cwd=t.TempDir().
	// 2. Create two files in cwd ("a.go", "b.go").
	// 3. Submit a grant confirming { file_permissions: [{path: cwd, access: "write", snapshot_existing: true}] }.
	// 4. After confirmation, create a new file "c.go".
	// 5. Assert write check for a.go → DENY, b.go → DENY, c.go → ALLOW.
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test ./internal/hookserver/... -run TestGrant_SnapshotExistingAppliedAtGrantTime -v`
Expected: FAIL.

- [ ] **Step 4: Call Materialize from grant.go**

Just before `PermissionSetToRelationshipsWithPrefix`, insert:

```go
ps, warnings, err := translator.Materialize(ctx, ps, h.cwd, translator.DefaultMaterializeOptions())
if err != nil {
    return fmt.Errorf("materialize grant permissions: %w", err)
}
// Append warnings to the grant response so the user sees them.
```

- [ ] **Step 5: Run test to verify it passes**

Run: `go test ./internal/hookserver/... -run TestGrant_SnapshotExistingAppliedAtGrantTime -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/hookserver/grant.go internal/hookserver/grant_test.go
git commit -m "hookserver: materialize snapshot exclusions during grant flow"
```

---

## Task 16: Update TUI to render nested exclusions with collapse

**Files:**
- Modify: `internal/tui/confirm.go`

- [ ] **Step 1: Update the render loop to show exclusions beneath their parent**

Inside `viewPermissions`, after the per-item description + label + warning block, add:

```go
if len(d.Exclusions) > 0 {
	indent := "              "
	for _, ex := range d.Exclusions {
		excerpt := ex.Description
		if ex.Collapsed && ex.Count > 0 {
			excerpt = fmt.Sprintf("%d excluded paths", ex.Count)
			if ex.Reason != "" {
				excerpt += " (" + ex.Reason + ")"
			}
		}
		b.WriteString(mutedStyle.Render(indent + "↳ except " + excerpt))
		b.WriteString(mutedStyle.Render("   [deny]"))
		b.WriteString("\n")
	}
}
```

Row height note: each exclusion adds a line. Adjust `m.viewHeight = (msg.Height - 10) / 2` — change `/ 2` to a computed per-item height if you want precise scroll. For now, keep the current approximation; the scroll will work, just with occasional imprecise cut-offs for items with many exclusions.

- [ ] **Step 2: Add a minimal rendering test**

If the TUI has no existing view test harness, skip test and verify manually with `go run ./cmd/spicebox ...`. Otherwise add a test that renders the model with a permission that has exclusions and asserts the output contains `↳ except`.

- [ ] **Step 3: Smoke-test the TUI manually**

Run: `go run ./cmd/spicebox claude` with a prompt like `read and write files under <cwd> except .env* files`. Verify the exclusion line appears nested.

- [ ] **Step 4: Commit**

```bash
git add internal/tui/confirm.go
git commit -m "tui: nest exclusions under parent inclusion in review screen"
```

---

## Task 17: End-to-end integration tests

Exercise the full pipeline (translator → materialize → relationships → hook server check) for each supported exclusion shape.

**Files:**
- Create: `internal/hookserver/exclusion_integration_test.go`

- [ ] **Step 1: Write the tests**

```go
package hookserver_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/authzed/spicebox/internal/hookserver"
	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/translator"
)

func TestExclusion_FileBasenamePrefix(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path: "/project/", Access: "write",
			Exclusions: []translator.FileExclusion{{Kind: "pattern", BasenamePrefix: ".env"}},
		}},
	}
	writeAndHandle(t, srv, ps, "/project/")
	mustAllow(t, srv, "Edit", `{"file_path":"/project/main.go"}`)
	mustDeny(t, srv, "Edit", `{"file_path":"/project/.env"}`)
	mustDeny(t, srv, "Edit", `{"file_path":"/project/sub/.env.production"}`)
}

func TestExclusion_FileSnapshotExisting(t *testing.T) {
	ctx := context.Background()
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "existing.go"), []byte{}, 0o644)

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: dir, Access: "read"},
			{Path: dir, Access: "write", SnapshotExisting: true},
		},
	}
	out, _, err := translator.Materialize(ctx, ps, dir, translator.MaterializeOptions{MaxFiles: 100})
	if err != nil {
		t.Fatal(err)
	}
	writeAndHandle(t, srv, out, dir)

	// Existing file: reads allowed, writes denied.
	mustAllow(t, srv, "Read", `{"file_path":"`+filepath.Join(dir, "existing.go")+`"}`)
	mustDeny(t, srv, "Edit", `{"file_path":"`+filepath.Join(dir, "existing.go")+`"}`)

	// New file (created after materialize): writes allowed.
	mustAllow(t, srv, "Write", `{"file_path":"`+filepath.Join(dir, "new.go")+`"}`)
}

func TestExclusion_BashPrefix(t *testing.T) { /* npm + except npm publish */ }

func TestExclusion_WebContains(t *testing.T) { /* github.com except github.com/evil-org */ }

func TestExclusion_MCPToolPrefix(t *testing.T) { /* mcp__linear__ except mcp__linear__delete_ */ }

// ---- Shared helpers ----
// writeAndHandle: writes relationships and constructs a hookserver.Handler
// tied to srv and cwd. Stash the handler in a package-level var for the helpers.
// mustAllow / mustDeny: synthesize a PreToolUse request and assert the response.
```

Implement helpers using the same invocation shape as other `hookserver` tests — each test posts a synthesized request to `ServeHTTP` via `httptest.NewRecorder` and decodes the `HookResponse`.

- [ ] **Step 2: Run the tests to verify all pass**

Run: `go test ./internal/hookserver/... -run TestExclusion_ -v`
Expected: PASS for all five.

- [ ] **Step 3: Commit**

```bash
git add internal/hookserver/exclusion_integration_test.go
git commit -m "hookserver: end-to-end exclusion integration tests"
```

---

## Task 18: Update README and remove the "suffix exclusions not supported" caveat

**Files:**
- Modify: `README.md`

- [ ] **Step 1: Remove the limitation note**

In `README.md`, find and remove this bullet (currently in the "What SpiceBox does NOT protect against" section):

```
- **Suffix exclusions are not yet supported.** "Read all files except .env" currently approximates to blanket file_read with a warning. The translator flags this limitation.
```

- [ ] **Step 2: Add an Exclusions subsection under "Permission Types"**

Insert after the Approval Control subsection:

```markdown
### Exclusions

Every file, bash, web, and MCP permission supports an optional exclusions list. Exclusions are hard denials — a tool call matching both an inclusion and an exclusion is denied without prompting.

Examples:

```
Read and write files under /project except .env* files.
Run any npm command except npm publish.
Fetch any github.com URL except github.com/evil-org.
Invoke any Linear MCP tool except the delete_ ones.
Read and write newly created files in /project, read only for existing files.
```

The last example uses a **snapshot**: SpiceBox enumerates the files already in /project at session start and adds them as an explicit exclusion list on the write permission. Files created after session start are not in the snapshot, so they remain writable.
```

- [ ] **Step 3: Add a Scenarios entry (optional)**

If `SCENARIOS.md` exists, add a short scenario for the snapshot case.

- [ ] **Step 4: Commit**

```bash
git add README.md SCENARIOS.md
git commit -m "docs: document exclusion support and remove outdated limitation"
```

---

## Task 19: Final full-suite verification

- [ ] **Step 1: Run everything**

Run: `go test ./...`
Expected: all pass.

- [ ] **Step 2: Build the binary**

Run: `go build -o /tmp/spicebox-exclusion ./cmd/spicebox`
Expected: no errors; binary produced.

- [ ] **Step 3: Smoke-run end-to-end**

Run `/tmp/spicebox-exclusion claude` interactively with a prompt like:

```
Read and write Go files under $(pwd) except .env* files. Read files under $(pwd) without restriction.
```

Verify the TUI shows the nested exclusion. Approve, then inside Claude try writing to a hypothetical `.env.local` — expect denial.

- [ ] **Step 4: Commit any polish**

```bash
git add -A
git commit -m "exclusions: final polish and full-suite verification" --allow-empty
```

---

## Self-Review

**Spec coverage check** — each spec section mapped to tasks:

- *Data model* → Task 5
- *Schema: basename-prefix caveat* → Task 1
- *Schema: file_path_equals caveat* → Task 2
- *Schema: bare-session grants* → Task 3
- *Schema: *_excluded relations with subtraction (including needs_approval)* → Task 4
- *Translator prompt updates* → Task 13
- *Materialization step* → Task 10
- *Relationship generation (basename + bare-session + exclusions for each type)* → Tasks 6, 7, 8, 9
- *Describe / summarize nesting* → Task 11
- *Blanket-plus-exclusion rewriting* — produced by the model per Task 13 prompt guidance; enforced by Task 6 (bare-session inclusion) + Task 7/9 (exclusions)
- *Blanket category needs resource grant so hookserver bypass works* → Task 12
- *Hook server: skip tool_category for resource-backed categories* → Task 12
- *Grant flow materialization* → Task 15
- *TUI nesting and collapse* → Task 16
- *Tests across all* → Tasks 1-17 cover unit + integration
- *README update* → Task 18
- *Open questions (CEL split, snapshot bounds, symlinks, web contains bluntness)* — CEL split assumed available in Task 1; if it isn't, Task 1 fails clearly. Snapshot bounds parameterized via `MaterializeOptions.MaxFiles`. Symlinks skipped by `IsRegular()` check. Web `contains` bluntness documented in prompt but not semantically changed — out of scope.

**Placeholder scan** — no `TBD`, `TODO`, "implement later". Tasks 15 and 17 include skeleton test outlines; those are implementation guides with explicit numbered steps, not placeholders. Task 16 has a conditional "if no existing view harness, skip" — acceptable because the fallback (manual smoke test) is concretely described.

**Type consistency** — every type/field named in later tasks (`FilePermission.BasenamePrefix`, `SnapshotExisting`, `Exclusions`, `FileExclusion.Kind`, `MaterializeOptions.MaxFiles`, `DefaultMaterializeOptions`, `categoryHasResource`, `ExclusionDescription.Collapsed`/`Count`) traces to its definition in an earlier task. Schema relation names (`read_excluded`, `write_excluded`, `execute_excluded`, `fetch_excluded`, `invoke_excluded`) consistent across Tasks 4, 7, 8, 9. Rule-ID prefixes (`fr-ex`, `br-ex`, `wr-ex`, `mr-ex`, `blanket-fr`, etc.) consistent across Tasks 7, 9, 12.

---
