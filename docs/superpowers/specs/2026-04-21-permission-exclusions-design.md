# Permission Exclusions — Design

**Status:** Draft
**Date:** 2026-04-21
**Author:** sam@authzed.com

## Summary

Add first-class exclusion support to SpiceBox permissions. Users can describe
permissions like `read and write files under /project except .env*` or
`read and write newly created files but read only for all existing files` in
natural language. These get translated into structured exclusion entries,
materialized into SpiceDB relationships using caveat-guarded rule subtraction,
and enforced transparently by the existing hook server.

Today the translator flags "X except Y" requests as an approximation and warns
the user. This design removes that limitation.

## Goals

1. Exclusions supported across all permission categories: file, bash, web, MCP.
2. File exclusions expressible by path prefix, suffix, basename prefix, or
   explicit paths (for the "existing files" snapshot case).
3. Enforcement remains deterministic and fully encoded in SpiceDB — no new
   runtime checks in the hook server beyond the existing caveat flow.
4. The TUI review step shows exclusions nested under their parent inclusion so
   users can see and toggle them before approving.
5. Works at session start and via mid-session grants.

## Non-goals

- Full glob or regex support (`*.log`, `**/test/**`). Basename-prefix + suffix
  covers the common `.env*` / `.log` cases. Broader glob semantics are out of
  scope for this pass.
- Watching the filesystem mid-session. The "existing files" snapshot is
  point-in-time at the moment the permission takes effect.
- Exclusions on the `agent`, `web_search`, `skill`, and `unknown` blanket
  categories — these have no resource-level caveat structure to subtract from.

## User experience

### Prompt examples (what users type)

```
Read and write files under /project except .env* files.
```

```
Read and write newly created files under /project, read only for existing files.
```

```
Run any npm command except npm publish.
```

```
Fetch any URL on github.com except github.com/evil-org.
```

```
Invoke any linear tool except the delete_ tools.
```

### TUI review rendering

Exclusions appear indented under their parent inclusion. Snapshot-generated
exclusion lists collapse behind a single summary row:

```
[x] Read & write files under /project             [auto]
      except basename starts with ".env"          [deny]
      except 347 existing files at session start  [deny]  [expand]
[x] Read files under /project                     [auto]
[x] Run commands starting with "npm"              [confirm]
      except "npm publish"                        [deny]
```

Toggling an exclusion off removes it from the materialized rule set. Toggling
a parent inclusion off removes it and its exclusions together.

## Data model

### PermissionSet additions

Each concrete permission type gains an `exclusions` field. `FilePermission`
additionally gains a `basename_prefix` inclusion filter (symmetric with the
new exclusion shape) and a `snapshot_existing` directive.

```go
// FilePermission — updated
type FilePermission struct {
    Path             string         // absolute path prefix (inclusion)
    Suffix           string         // suffix inclusion filter, e.g. ".go"
    BasenamePrefix   string         // NEW: basename prefix inclusion filter
    Access           string         // "read" or "write"
    SnapshotExisting bool           // NEW: materialize existing files as exclusions
    Exclusions       []FileExclusion // NEW
    RequiresApproval *bool
    Warning          string
    Unmatched        bool
}

// FileExclusion — new
type FileExclusion struct {
    Kind           string   // "pattern" | "paths"
    Path           string   // pattern kind: path prefix to exclude
    Suffix         string   // pattern kind: suffix to exclude
    BasenamePrefix string   // pattern kind: basename prefix to exclude
    Paths          []string // paths kind: explicit list of exact paths
    Reason         string   // human-readable explanation (e.g., "snapshot of existing files")
}

// BashPermission — updated
type BashPermission struct {
    Prefix           string
    Exclusions       []BashExclusion // NEW
    RequiresApproval *bool
    Warning          string
    Unmatched        bool
}

// BashExclusion — new
type BashExclusion struct {
    Prefix string // command prefix to exclude
    Reason string
}

// WebPermission — updated
type WebPermission struct {
    Domain           string
    Exclusions       []WebExclusion // NEW
    RequiresApproval *bool
    Warning          string
    Unmatched        bool
}

// WebExclusion — new
type WebExclusion struct {
    Contains string // URL substring to exclude (matches existing url_domain_match semantics)
    Reason   string
}

// MCPPermission — updated
type MCPPermission struct {
    ToolName         string
    ToolPrefix       string
    ParameterName    string
    ParameterValue   string
    Exclusions       []MCPExclusion // NEW
    RequiresApproval *bool
    Warning          string
    Unmatched        bool
}

// MCPExclusion — new — exactly one of ToolName or ToolPrefix set
type MCPExclusion struct {
    ToolName       string
    ToolPrefix     string
    ParameterName  string // optional
    ParameterValue string // optional
    Reason         string
}
```

### Blanket permissions with exclusions

`BlanketPermission` does **not** gain exclusion support directly. Instead, the
translator rewrites `"blanket X except Y"` into the maximally-broad concrete
permission plus exclusions. For example:

- `"read all files except /secret/"` →
  `FilePermission{ Path: "/", Access: "read", Exclusions: [{Kind: "pattern", Path: "/secret/"}] }`
- `"run any command except sudo"` →
  `BashPermission{ Prefix: "", Exclusions: [{Prefix: "sudo"}] }`
- `"fetch anything except evil.com"` →
  `WebPermission{ Domain: "", Exclusions: [{Contains: "evil.com"}] }`
- `"invoke any MCP tool except linear deletes"` →
  `MCPPermission{ ToolPrefix: "mcp__", Exclusions: [{ToolPrefix: "mcp__linear__delete_"}] }`

The maximally-broad caveat form requires a caveat that always matches; we
handle this by allowing a no-caveat grant on each rule type (see schema below).

## Schema changes

### Caveats

Add one new caveat for the symmetric basename-prefix filter used by both
inclusions and exclusions.

```cel
caveat file_path_and_basename_prefix_match(
    requested_path string,
    allowed_path string,
    allowed_basename_prefix string
) {
    requested_path.startsWith(allowed_path) &&
    requested_path.split("/").last().startsWith(allowed_basename_prefix)
}
```

Existing caveats (`file_path_match`, `file_path_and_suffix_match`,
`bash_command_match`, `url_domain_match`, `mcp_tool_name_match`,
`mcp_param_prefix_match`) are reused for both inclusions and exclusions;
the rule direction (reader/writer vs `*_excluded`) determines whether a
caveat match allows or denies.

For the "exact path" exclusion case (snapshot of existing files), a new
caveat expresses exact equality. The existing `file_path_match` uses
`startsWith`, which would overmatch — excluding `/project/foo.go` via
prefix would also exclude any new file under a `/project/foo.go/` path,
and in general is not what "exclude this exact file" means. Hence:

```cel
caveat file_path_equals(requested_path string, allowed_path string) {
    requested_path == allowed_path
}
```

### Rule definitions

Each rule type is extended to accept a bare `session` subject so that
blanket-scope grants can be expressed as an always-match rule. The existing
caveated variants remain.

```
definition file_rule {
    relation granted:
        session with file_path_match |
        session with file_path_and_suffix_match |
        session with file_path_and_basename_prefix_match |
        session with file_path_equals |
        session
    relation approval_required: /* same union */
    relation approval_exempt:   /* same union */
    permission check          = granted
    permission needs_approval = approval_required
    permission is_exempt      = approval_exempt
}

definition bash_rule {
    relation granted: session with bash_command_match | session
    // ... approval relations similarly
    permission check = granted
    // ...
}

definition url_rule {
    relation granted: session with url_domain_match | session
    // ...
}

definition mcp_rule {
    relation granted:
        session with mcp_param_prefix_match |
        session with mcp_tool_name_match |
        session
    // ...
}
```

### Resource definitions

Resources gain `*_excluded` relations and subtract them from the granted
permission.

```
definition file_resource {
    relation reader:         file_rule
    relation writer:         file_rule
    relation read_excluded:  file_rule
    relation write_excluded: file_rule

    permission read  = reader->check - read_excluded->check
    permission write = writer->check - write_excluded->check

    permission read_needs_approval  = (reader->needs_approval - reader->is_exempt) - read_excluded->check
    permission write_needs_approval = (writer->needs_approval - writer->is_exempt) - write_excluded->check
}

definition bash_resource {
    relation executor:         bash_rule
    relation execute_excluded: bash_rule
    permission execute                 = executor->check - execute_excluded->check
    permission execute_needs_approval  = (executor->needs_approval - executor->is_exempt) - execute_excluded->check
}

definition web_resource {
    relation fetcher:        url_rule
    relation fetch_excluded: url_rule
    relation searcher: session
    relation search_approval_required: session
    permission fetch  = fetcher->check - fetch_excluded->check
    permission search = searcher
    permission fetch_needs_approval  = (fetcher->needs_approval - fetcher->is_exempt) - fetch_excluded->check
    permission search_needs_approval = search_approval_required
}

definition mcp_tool {
    relation invoker:         mcp_rule
    relation invoke_excluded: mcp_rule
    permission invoke                = invoker->check - invoke_excluded->check
    permission invoke_needs_approval = (invoker->needs_approval - invoker->is_exempt) - invoke_excluded->check
}
```

Subtracting the exclusion from `needs_approval` is important: if a tool call
matches both an inclusion and an exclusion, we deny it outright — no approval
prompt — so the downstream approval logic never runs.

## Translator changes

### Prompt

Add sections to `systemPromptBase`:

1. **Exclusion syntax.** Each concrete permission type supports an optional
   `exclusions` array. Explain fields per type. Explain that exclusions are
   hard denials: a tool call matching both inclusion and exclusion is denied.
2. **Symmetric basename-prefix.** Add `basename_prefix` as an inclusion filter
   and explain it handles glob-like requests such as `.env*`, `.log`, etc.
3. **Newly-created vs existing.** When the user says "newly created" or
   "only new files", emit a FilePermission with `snapshot_existing: true`.
   Document that snapshotting happens at permission-apply time.
4. **Blanket-plus-exclusion rewriting.** Examples and guidance: "all X except Y"
   becomes the broadest concrete permission with an `exclusions` entry, never
   a BlanketPermission.
5. **Warning field.** Keep the `warning` mechanism for remaining unsupported
   cases (e.g., full glob patterns that aren't basename-prefix or suffix).

Update JSON schema examples in the prompt.

### Materialization step

Add a new `Materialize(ctx, ps, cwd)` step that runs after `Translate` and
before TUI review. It:

1. Walks `FilePermission` entries with `SnapshotExisting: true`.
2. For each, enumerates files under `Path` (respecting `Suffix` /
   `BasenamePrefix` inclusion filters).
3. Appends an exclusion of `Kind: "paths"` containing the enumerated paths.
4. Clears `SnapshotExisting` once materialized so the user reviews a concrete
   set.

Configuration: file walk is bounded by a max-count (e.g., 10,000 files) and
max-depth. Exceeding either surfaces a warning and falls back to the user's
choice (abort or proceed with partial snapshot).

### Describe / summarize

`describe.go` gains a `Describe` output that nests exclusions under their
parent inclusion. `PermissionDescription` gets:

```go
type PermissionDescription struct {
    // ... existing fields
    Exclusions []ExclusionDescription
}

type ExclusionDescription struct {
    Description string
    Collapsed   bool // true for large path lists (show count instead)
    Count       int  // populated when Collapsed
    Reason      string
}
```

`FilterPermissions` preserves exclusions when a user toggles inclusions. A
separate path exists for toggling individual exclusions: they are keyed by
`(Kind, Index, ExclusionIndex)`.

`SummarizePermissions` (for the system prompt fed to Claude) renders
exclusions inline: `Read & write files under /project (except .env*, except
347 existing files at session start)`.

## Relationship generation

`PermissionSetToRelationships` is extended:

- For each inclusion, write the usual `granted` relationship, plus one
  `*_excluded` relationship per exclusion on the resource side.
- Exclusions produce rule objects of the same type as inclusions (`file_rule`,
  `bash_rule`, `url_rule`, `mcp_rule`) with the appropriate caveat. They link
  to the resource via the new `*_excluded` relation.
- Blanket-in-disguise permissions (e.g., `FilePermission{ Path: "/" }`)
  produce a `file_rule#granted@session:current` with no caveat (the new
  bare-session variant).
- Snapshot exclusions (`Kind: "paths"`) produce one rule per path with the
  `file_path_equals` caveat. Grouped under one user-visible exclusion entry
  for review purposes, but expanded into many relationships at write time.

Approval relationships follow the existing pattern; they are **not** mirrored
on exclusion rules because `*_excluded->check` subtracts from both granted and
needs_approval.

## Hook server changes

Today the handler flow is:

1. Check blanket `tool_category` → allow if granted.
2. Check specific resource → allow if granted.
3. Check fallbacks → allow if granted.
4. Deny.

New flow for categories that route through a resource (file_read, file_write,
bash, web_fetch, mcp):

1. Skip the `tool_category` shortcut — it would bypass exclusions.
2. Check resource permission (now honors exclusions via subtraction).
3. Check fallbacks.
4. Deny.

For categories without a resource path (`agent`, `web_search`, `skill`,
`unknown`, `file_read`/`file_write` when only a blanket was declared with no
exclusions), the old `tool_category` check remains. Determining which path to
take is based on whether any exclusion or non-blanket rule exists in that
category — resolved at hook-server startup by inspecting the written
relationships, or encoded into a small per-category config passed to the
handler.

Simplest implementation: always check the resource first when a resource path
exists for the category; fall back to `tool_category` only if the resource has
no relationships written for that category. This keeps the handler stateless.

### Caveat context

The handler already passes `requested_path`, `requested_command`,
`requested_url`, `requested_tool`, and `requested_value`. No new context
fields are required — the basename-prefix caveat derives the basename from
`requested_path` inside CEL.

## Grant flow

Mid-session grants use `PermissionSetToRelationshipsWithPrefix`. The same
translator + materialize + relationship generator are invoked. Snapshot
exclusions run at grant-apply time (not session-start time) so "existing
files" means "existing when the grant is applied", consistent with user
intent.

## Testing

Unit tests:

- `translator_test.go` — parse JSON with exclusion fields into `PermissionSet`;
  apply default approval to inclusions and confirm exclusions are not
  approval-mirrored; rewrite blanket-plus-exclusion cases.
- `describe_test.go` — nested rendering of exclusions; collapsed
  path-list rendering with count; toggle semantics.
- New `materialize_test.go` — snapshot walks produce expected paths; bounds
  enforced; filters honored.
- `schema_test.go` (new) — parse the extended schema, assert subtraction
  semantics via integration with the embedded SpiceDB.

Integration tests (via `hookserver_test.go` / `grant_integration_test.go`):

- `read /project except .env*` — reading `/project/.env.local` is denied,
  `/project/main.go` is allowed.
- `read/write newly created except existing` — before snapshot, create file
  A; snapshot; write to A is denied, write to new file B is allowed.
- `blanket bash except sudo` — `ls` allowed, `sudo rm -rf /` denied.
- `fetch github.com except github.com/evil-org` — both path/branch.
- `mcp linear except delete_*` — positive/negative.

## Migration

The schema change is backward compatible for existing permission sets:

- Existing permissions without exclusions produce zero `*_excluded`
  relationships; subtraction of an empty set equals the original permission.
- Existing blanket `file_read` / `file_write` / etc. still work via the
  `tool_category` shortcut for the no-exclusion case.

No migration of persisted data is needed — SpiceDB in SpiceBox is in-memory
per session.

## Open questions

1. **CEL `split` availability.** SpiceDB's caveat engine supports CEL string
   functions; confirm `split(string).last()` is available, or fall back to a
   user-extension function / rewrite using `lastIndexOf("/")` + substring.
2. **Snapshot bounds.** The default max-file-count for `SnapshotExisting` —
   10,000 is a guess. Tune based on realistic project sizes; surface as a
   config flag (`--snapshot-max-files`).
3. **Symlink handling during snapshot.** Follow symlinks (may escape the path
   prefix) or ignore them. Default: ignore — snapshot only files whose real
   path is under the declared `Path` prefix.
4. **Web exclusion expressiveness.** `contains` may be too blunt for
   `github.com/evil-org` (would match `github.com/someone-evil-org-fan`).
   Consider adding a path-aware variant. For now, document the sharp edge.

## Summary of files touched

- `internal/schema/schema.go` — caveats + rule/resource definitions.
- `internal/translator/types.go` — structs.
- `internal/translator/prompt.go` — prompt additions + examples.
- `internal/translator/translator.go` — relationship generation, approval
  defaults.
- `internal/translator/describe.go` — nested rendering.
- `internal/translator/materialize.go` — **new** — snapshot expansion.
- `internal/hookserver/handler.go` — bypass `tool_category` for categories
  with active resource-level rules.
- `internal/tui/*` — render nested exclusions; toggle semantics.
- `README.md` — remove the "suffix exclusions not yet supported" caveat;
  document the new `exclusions` syntax and examples.
- Tests across the above.
