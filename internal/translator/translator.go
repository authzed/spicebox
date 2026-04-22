package translator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/spicedb"
)

// TranslateResult holds the outcome of a translation call.
type TranslateResult struct {
	// Permissions is set if translation succeeded.
	Permissions *PermissionSet
	// Clarification is set if Claude needs more info.
	Clarification string
	// Warnings contains non-fatal issues (e.g. unknown MCP servers).
	Warnings []string
}

// IdentifyMCPServers calls Claude to determine which MCP servers the user
// is referencing in their description. Returns the subset of known server names.
func IdentifyMCPServers(ctx context.Context, description string, mcpInfo *MCPInfo) ([]string, error) {
	debuglog.Printf("IdentifyMCPServers: known servers=%v", mcpInfo.ServerNames)
	prompt := BuildIdentifyServersPrompt(description, mcpInfo.ServerNames)

	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--output-format", "text", "--no-session-persistence", "--allowedTools", "")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("claude CLI (identify servers): %w\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}

	raw := stripCodeFences(strings.TrimSpace(stdout.String()))

	var result struct {
		Servers []string `json:"servers"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, fmt.Errorf("parse server identification JSON: %w\nraw output: %s", err, raw)
	}

	// Match returned names to known servers. Supports exact match and
	// substring matching (e.g., "linear" matches "linear-server").
	var filtered []string
	seen := make(map[string]bool)
	for _, s := range result.Servers {
		for _, name := range mcpInfo.ServerNames {
			if seen[name] {
				continue
			}
			if strings.EqualFold(s, name) || strings.Contains(strings.ToLower(name), strings.ToLower(s)) {
				filtered = append(filtered, name)
				seen[name] = true
				break
			}
		}
	}
	debuglog.Printf("IdentifyMCPServers: result=%v", filtered)
	return filtered, nil
}

// DiscoverMCPTools calls Claude with MCP access to discover the actual tools
// available from the specified servers. Built-in tools are disabled so only
// MCP tools remain accessible.
func DiscoverMCPTools(ctx context.Context, servers []string, cwd string) ([]MCPTool, error) {
	debuglog.Printf("DiscoverMCPTools: servers=%v", servers)
	prompt := BuildDiscoverToolsPrompt(servers)

	disallowed := "Bash,Read,Edit,Write,Glob,Grep,WebFetch,WebSearch,Agent,LSP,NotebookEdit"
	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--output-format", "text", "--no-session-persistence", "--disallowedTools", disallowed)
	cmd.Dir = cwd

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("claude CLI (discover tools): %w\nstderr: %s", err, stderr.String())
	}

	raw := stripCodeFences(strings.TrimSpace(stdout.String()))

	var result struct {
		Tools []MCPTool `json:"tools"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, fmt.Errorf("parse tool discovery JSON: %w\nraw output: %s", err, raw)
	}

	// Filter to only tools from the identified servers.
	serverSet := make(map[string]bool)
	for _, s := range servers {
		serverSet[s] = true
	}
	var filtered []MCPTool
	for _, t := range result.Tools {
		parts := strings.SplitN(t.Name, "__", 3)
		if len(parts) >= 3 && parts[0] == "mcp" && serverSet[parts[1]] {
			filtered = append(filtered, t)
		}
	}
	debuglog.Printf("DiscoverMCPTools: found %d tools", len(filtered))
	for _, t := range filtered {
		debuglog.Printf("DiscoverMCPTools:   %s — %s", t.Name, t.Description)
	}
	return filtered, nil
}

// Translate calls the Claude CLI to convert natural language permissions
// into a structured PermissionSet. Uses the user's existing Claude authentication.
// The mcpInfo parameter provides known MCP servers for prompt context and validation.
func Translate(ctx context.Context, description string, cwd string, mcpInfo *MCPInfo, toolkits []ToolkitContext) (*TranslateResult, error) {
	prompt := BuildPrompt(mcpInfo, toolkits) + "\n\nCurrent working directory: " + cwd + "\n\nUser request:\n" + description

	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--output-format", "text", "--no-session-persistence", "--allowedTools", "")
	cmd.Dir = cwd

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("claude CLI: %w\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}

	raw := strings.TrimSpace(stdout.String())
	debuglog.Printf("Translate: raw Claude output:\n%s", raw)

	// Strip markdown code fences if present.
	raw = stripCodeFences(raw)

	var ps PermissionSet
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		return nil, fmt.Errorf("parse permissions JSON: %w\nraw output: %s", err, raw)
	}

	blanketCats := make([]string, len(ps.BlanketPermissions))
	for i, bp := range ps.BlanketPermissions {
		blanketCats[i] = bp.Category
	}
	debuglog.Printf("Translate: parsed PermissionSet (before fix): blanket=%v file=%d bash=%d web=%d mcp=%d",
		blanketCats, len(ps.FilePermissions), len(ps.BashPermissions), len(ps.WebPermissions), len(ps.MCPPermissions))
	for i, mp := range ps.MCPPermissions {
		debuglog.Printf("Translate:   mcp[%d] tool_name=%q tool_prefix=%q param_name=%q param_value=%q",
			i, mp.ToolName, mp.ToolPrefix, mp.ParameterName, mp.ParameterValue)
	}

	// Fix MCP tool/prefix names that use the wrong server name.
	// Claude often normalizes "linear-server" to "linear", etc.
	FixMCPServerNames(&ps, mcpInfo)

	debuglog.Printf("Translate: after FixMCPServerNames:")
	for i, mp := range ps.MCPPermissions {
		debuglog.Printf("Translate:   mcp[%d] tool_name=%q tool_prefix=%q param_name=%q param_value=%q",
			i, mp.ToolName, mp.ToolPrefix, mp.ParameterName, mp.ParameterValue)
	}

	warnings := ValidateMCPPermissions(&ps, mcpInfo)

	// Apply default approval settings for any permissions that don't specify it.
	applyApprovalDefaults(&ps)

	return &TranslateResult{Permissions: &ps, Warnings: warnings}, nil
}

// TranslateSimple calls the Claude CLI to convert natural language permissions
// into a structured PermissionSet without MCP server context. This is used by
// the claude-agent subcommand where MCP info is not available.
// It strips ANTHROPIC_API_KEY and CLAUDECODE from the environment to avoid
// interfering with Claude CLI's own authentication.
func TranslateSimple(ctx context.Context, description string, cwd string, toolkits []ToolkitContext) (*TranslateResult, error) {
	prompt := BuildPrompt(nil, toolkits) + "\n\nCurrent working directory: " + cwd + "\n\nUser request:\n" + description

	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--output-format", "text", "--no-session-persistence", "--allowedTools", "")
	cmd.Dir = cwd
	cmd.Env = filterEnv(os.Environ(), "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDECODE")

	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("claude CLI: %w\n%s", err, strings.TrimSpace(string(output)))
	}

	raw := strings.TrimSpace(string(output))
	debuglog.Printf("TranslateSimple: raw Claude output:\n%s", raw)

	raw = stripCodeFences(raw)

	var ps PermissionSet
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		return nil, fmt.Errorf("parse permissions JSON: %w\nraw output: %s", err, raw)
	}

	applyApprovalDefaults(&ps)

	return &TranslateResult{Permissions: &ps}, nil
}

// filterEnv returns a copy of env with the named variables removed.
func filterEnv(env []string, remove ...string) []string {
	filtered := make([]string, 0, len(env))
	for _, e := range env {
		skip := false
		for _, r := range remove {
			if strings.HasPrefix(e, r+"=") {
				skip = true
				break
			}
		}
		if !skip {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

// applyApprovalDefaults sets RequiresApproval for any permissions where it is nil,
// based on sensible defaults:
//   - Read-oriented (file_read, web_fetch, web_search): false (auto-approve)
//   - Write/execute-oriented (file_write, bash, agent, mcp): true (requires confirmation)
//   - FilePermission: depends on Access (read→false, write→true)
func applyApprovalDefaults(ps *PermissionSet) {
	for i := range ps.BlanketPermissions {
		if ps.BlanketPermissions[i].RequiresApproval == nil {
			switch ps.BlanketPermissions[i].Category {
			case "file_read", "web_fetch", "web_search":
				ps.BlanketPermissions[i].RequiresApproval = boolPtr(false)
			default:
				// file_write, bash, agent, mcp
				ps.BlanketPermissions[i].RequiresApproval = boolPtr(true)
			}
		}
	}
	for i := range ps.FilePermissions {
		if ps.FilePermissions[i].RequiresApproval == nil {
			if ps.FilePermissions[i].Access == "read" {
				ps.FilePermissions[i].RequiresApproval = boolPtr(false)
			} else {
				ps.FilePermissions[i].RequiresApproval = boolPtr(true)
			}
		}
	}
	for i := range ps.BashPermissions {
		if ps.BashPermissions[i].RequiresApproval == nil {
			ps.BashPermissions[i].RequiresApproval = boolPtr(true)
		}
	}
	for i := range ps.WebPermissions {
		if ps.WebPermissions[i].RequiresApproval == nil {
			ps.WebPermissions[i].RequiresApproval = boolPtr(false)
		}
	}
	for i := range ps.MCPPermissions {
		if ps.MCPPermissions[i].RequiresApproval == nil {
			ps.MCPPermissions[i].RequiresApproval = boolPtr(true)
		}
	}
}

// FixMCPServerNames corrects MCP tool names and prefixes that reference
// a server name that doesn't match any configured server, but is a
// substring of one. E.g., "mcp__linear__get_issue" → "mcp__linear-server__get_issue".
func FixMCPServerNames(ps *PermissionSet, info *MCPInfo) {
	if info == nil || len(info.ServerNames) == 0 {
		return
	}
	for i := range ps.MCPPermissions {
		mp := &ps.MCPPermissions[i]
		if mp.ToolName != "" {
			mp.ToolName = fixServerInToolName(mp.ToolName, info.ServerNames)
		}
		if mp.ToolPrefix != "" {
			mp.ToolPrefix = fixServerInToolName(mp.ToolPrefix, info.ServerNames)
		}
	}
}

// fixServerInToolName checks if the server segment of a tool name/prefix
// matches a known server. If not, tries substring matching and replaces.
func fixServerInToolName(name string, serverNames []string) string {
	parts := strings.SplitN(name, "__", 3)
	if len(parts) < 2 || parts[0] != "mcp" {
		return name
	}
	serverPart := parts[1]

	// Check if it's already a known server.
	for _, s := range serverNames {
		if s == serverPart {
			return name
		}
	}

	// Try to find a known server that contains this as a substring.
	for _, s := range serverNames {
		if strings.Contains(strings.ToLower(s), strings.ToLower(serverPart)) {
			// Replace the server segment.
			parts[1] = s
			return strings.Join(parts, "__")
		}
	}

	return name
}

// stripCodeFences removes ```json ... ``` wrapping if present.
// If the output contains multiple fenced blocks (e.g. Claude corrected itself),
// the last fenced block is extracted.
func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)

	// Find the last fenced block in the output.
	lastFenceOpen := strings.LastIndex(s, "```json")
	if lastFenceOpen == -1 {
		lastFenceOpen = strings.LastIndex(s, "```{")
	}
	if lastFenceOpen == -1 && !strings.HasPrefix(s, "```") {
		return s
	}

	if lastFenceOpen != -1 {
		s = s[lastFenceOpen:]
	}

	// Remove opening fence line.
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i != -1 {
			s = s[i+1:]
		}
	}
	// Remove closing fence.
	if i := strings.LastIndex(s, "```"); i != -1 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// ruleIDGenerator produces unique rule IDs with an optional prefix.
type ruleIDGenerator struct {
	prefix string
	idx    int
}

func (g *ruleIDGenerator) next(kind string) string {
	id := fmt.Sprintf("%s%s_%d", g.prefix, kind, g.idx)
	g.idx++
	return id
}

// PermissionSetToRelationships converts a PermissionSet into SpiceDB relationships.
//
// For caveated permissions (files, bash, web, mcp), it creates intermediate
// "rule" objects so that multiple allowed paths/prefixes/domains each get their
// own relationship. The main resource points to the rules via arrows, and
// SpiceDB evaluates the union.
//
// When a permission has RequiresApproval set to true, an additional
// approval_required relationship is written mirroring the granted one.
func PermissionSetToRelationships(ps *PermissionSet) []spicedb.Relationship {
	return permissionSetToRelationships(ps, &ruleIDGenerator{})
}

// PermissionSetToRelationshipsWithPrefix is like PermissionSetToRelationships but
// generates rule IDs with the given prefix (e.g. "g-abc123") to avoid collisions
// between startup-time and grant-time permissions.
func PermissionSetToRelationshipsWithPrefix(ps *PermissionSet, prefix string) []spicedb.Relationship {
	return permissionSetToRelationships(ps, &ruleIDGenerator{prefix: prefix + "-"})
}

func permissionSetToRelationships(ps *PermissionSet, gen *ruleIDGenerator) []spicedb.Relationship {
	var rels []spicedb.Relationship

	// Blanket permissions — direct, no rules needed.
	for _, bp := range ps.BlanketPermissions {
		rels = append(rels, spicedb.Relationship{
			ResourceType: "tool_category",
			ResourceID:   bp.Category,
			Relation:     "allowed",
		})
		if bp.RequiresApproval != nil && *bp.RequiresApproval {
			rels = append(rels, spicedb.Relationship{
				ResourceType: "tool_category",
				ResourceID:   bp.Category,
				Relation:     "approval_required",
			})
		}

		// For resource-backed categories, also emit a bare-session grant on the
		// matching resource so the hook server's resource-first check (which
		// honors exclusions) allows it.
		approvalRequired := bp.RequiresApproval != nil && *bp.RequiresApproval
		approvalExempt := bp.RequiresApproval != nil && !*bp.RequiresApproval
		switch bp.Category {
		case "file_read":
			ruleID := gen.next("blanket-fr")
			rels = append(rels,
				spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "granted"},
				spicedb.Relationship{ResourceType: "file_resource", ResourceID: "files", Relation: "reader",
					SubjectType: "file_rule", SubjectID: ruleID},
			)
			if approvalRequired {
				rels = append(rels, spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "approval_required"})
			} else if approvalExempt {
				rels = append(rels, spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "approval_exempt"})
			}
		case "file_write":
			ruleID := gen.next("blanket-fw")
			rels = append(rels,
				spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "granted"},
				spicedb.Relationship{ResourceType: "file_resource", ResourceID: "files", Relation: "writer",
					SubjectType: "file_rule", SubjectID: ruleID},
			)
			if approvalRequired {
				rels = append(rels, spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "approval_required"})
			} else if approvalExempt {
				rels = append(rels, spicedb.Relationship{ResourceType: "file_rule", ResourceID: ruleID, Relation: "approval_exempt"})
			}
		case "bash":
			ruleID := gen.next("blanket-br")
			rels = append(rels,
				spicedb.Relationship{ResourceType: "bash_rule", ResourceID: ruleID, Relation: "granted"},
				spicedb.Relationship{ResourceType: "bash_resource", ResourceID: "commands", Relation: "executor",
					SubjectType: "bash_rule", SubjectID: ruleID},
			)
			if approvalRequired {
				rels = append(rels, spicedb.Relationship{ResourceType: "bash_rule", ResourceID: ruleID, Relation: "approval_required"})
			} else if approvalExempt {
				rels = append(rels, spicedb.Relationship{ResourceType: "bash_rule", ResourceID: ruleID, Relation: "approval_exempt"})
			}
		case "web_fetch":
			ruleID := gen.next("blanket-wr")
			rels = append(rels,
				spicedb.Relationship{ResourceType: "url_rule", ResourceID: ruleID, Relation: "granted"},
				spicedb.Relationship{ResourceType: "web_resource", ResourceID: "web", Relation: "fetcher",
					SubjectType: "url_rule", SubjectID: ruleID},
			)
			if approvalRequired {
				rels = append(rels, spicedb.Relationship{ResourceType: "url_rule", ResourceID: ruleID, Relation: "approval_required"})
			} else if approvalExempt {
				rels = append(rels, spicedb.Relationship{ResourceType: "url_rule", ResourceID: ruleID, Relation: "approval_exempt"})
			}
		case "mcp":
			ruleID := gen.next("blanket-mr")
			rels = append(rels,
				spicedb.Relationship{ResourceType: "mcp_rule", ResourceID: ruleID, Relation: "granted"},
				spicedb.Relationship{ResourceType: "mcp_tool", ResourceID: "_prefix", Relation: "invoker",
					SubjectType: "mcp_rule", SubjectID: ruleID},
			)
			if approvalRequired {
				rels = append(rels, spicedb.Relationship{ResourceType: "mcp_rule", ResourceID: ruleID, Relation: "approval_required"})
			} else if approvalExempt {
				rels = append(rels, spicedb.Relationship{ResourceType: "mcp_rule", ResourceID: ruleID, Relation: "approval_exempt"})
			}
		}
	}

	// File permissions — one file_rule per path, linked to file_resource:files.
	for _, fp := range ps.FilePermissions {
		ruleID := gen.next("fr")

		relation := "reader"
		excludedRelation := "read_excluded"
		if fp.Access == "write" {
			relation = "writer"
			excludedRelation = "write_excluded"
		}

		// Choose caveat based on inclusion filters.
		var caveatName string
		caveatContext := map[string]string{}
		bareSession := fp.Path == "" && fp.Suffix == "" && fp.BasenamePrefix == ""
		if !bareSession {
			caveatContext["allowed_path"] = fp.Path
			switch {
			case fp.BasenamePrefix != "":
				caveatName = "file_path_and_basename_prefix_match"
				caveatContext["allowed_basename_prefix"] = regexEscape(fp.BasenamePrefix)
			case fp.Suffix != "":
				caveatName = "file_path_and_suffix_match"
				caveatContext["allowed_suffix"] = fp.Suffix
			default:
				caveatName = "file_path_match"
			}
		}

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

		rels = append(rels, spicedb.Relationship{
			ResourceType: "file_resource",
			ResourceID:   "files",
			Relation:     relation,
			SubjectType:  "file_rule",
			SubjectID:    ruleID,
		})

		if fp.RequiresApproval != nil && *fp.RequiresApproval {
			approvalRel := spicedb.Relationship{
				ResourceType: "file_rule",
				ResourceID:   ruleID,
				Relation:     "approval_required",
			}
			if !bareSession {
				approvalRel.CaveatName = caveatName
				approvalRel.CaveatContext = caveatContext
			}
			rels = append(rels, approvalRel)
		} else if fp.RequiresApproval != nil && !*fp.RequiresApproval {
			exemptRel := spicedb.Relationship{
				ResourceType: "file_rule",
				ResourceID:   ruleID,
				Relation:     "approval_exempt",
			}
			if !bareSession {
				exemptRel.CaveatName = caveatName
				exemptRel.CaveatContext = caveatContext
			}
			rels = append(rels, exemptRel)
		}

		// Exclusions
		for _, ex := range fp.Exclusions {
			switch ex.Kind {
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
			default: // "pattern" (also default for backward compat)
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
			}
		}
	}

	// Bash permissions — one bash_rule per prefix.
	for _, bp := range ps.BashPermissions {
		ruleID := gen.next("br")
		bareSession := bp.Prefix == ""

		grantRel := spicedb.Relationship{
			ResourceType: "bash_rule",
			ResourceID:   ruleID,
			Relation:     "granted",
		}
		if !bareSession {
			grantRel.CaveatName = "bash_command_match"
			grantRel.CaveatContext = map[string]string{"allowed_prefix": bp.Prefix}
		}
		rels = append(rels, grantRel)

		rels = append(rels, spicedb.Relationship{
			ResourceType: "bash_resource",
			ResourceID:   "commands",
			Relation:     "executor",
			SubjectType:  "bash_rule",
			SubjectID:    ruleID,
		})

		if bp.RequiresApproval != nil && *bp.RequiresApproval {
			approvalRel := spicedb.Relationship{
				ResourceType: "bash_rule",
				ResourceID:   ruleID,
				Relation:     "approval_required",
			}
			if !bareSession {
				approvalRel.CaveatName = "bash_command_match"
				approvalRel.CaveatContext = map[string]string{"allowed_prefix": bp.Prefix}
			}
			rels = append(rels, approvalRel)
		} else if bp.RequiresApproval != nil && !*bp.RequiresApproval {
			exemptRel := spicedb.Relationship{
				ResourceType: "bash_rule",
				ResourceID:   ruleID,
				Relation:     "approval_exempt",
			}
			if !bareSession {
				exemptRel.CaveatName = "bash_command_match"
				exemptRel.CaveatContext = map[string]string{"allowed_prefix": bp.Prefix}
			}
			rels = append(rels, exemptRel)
		}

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
	}

	// Web permissions — one url_rule per domain.
	for _, wp := range ps.WebPermissions {
		ruleID := gen.next("wr")
		bareSession := wp.Domain == ""

		grantRel := spicedb.Relationship{
			ResourceType: "url_rule",
			ResourceID:   ruleID,
			Relation:     "granted",
		}
		if !bareSession {
			grantRel.CaveatName = "url_domain_match"
			grantRel.CaveatContext = map[string]string{"allowed_domain": wp.Domain}
		}
		rels = append(rels, grantRel)

		rels = append(rels, spicedb.Relationship{
			ResourceType: "web_resource",
			ResourceID:   "web",
			Relation:     "fetcher",
			SubjectType:  "url_rule",
			SubjectID:    ruleID,
		})

		if wp.RequiresApproval != nil && *wp.RequiresApproval {
			approvalRel := spicedb.Relationship{
				ResourceType: "url_rule",
				ResourceID:   ruleID,
				Relation:     "approval_required",
			}
			if !bareSession {
				approvalRel.CaveatName = "url_domain_match"
				approvalRel.CaveatContext = map[string]string{"allowed_domain": wp.Domain}
			}
			rels = append(rels, approvalRel)
		} else if wp.RequiresApproval != nil && !*wp.RequiresApproval {
			exemptRel := spicedb.Relationship{
				ResourceType: "url_rule",
				ResourceID:   ruleID,
				Relation:     "approval_exempt",
			}
			if !bareSession {
				exemptRel.CaveatName = "url_domain_match"
				exemptRel.CaveatContext = map[string]string{"allowed_domain": wp.Domain}
			}
			rels = append(rels, exemptRel)
		}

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
	}

	// Web search — direct, no caveat.
	// (Handled by blanket "web_search" tool_category)

	// MCP permissions — one mcp_rule per tool or prefix.
	for _, mp := range ps.MCPPermissions {
		ruleID := gen.next("mr")

		if mp.ToolPrefix != "" {
			// Prefix-based: use mcp_tool_name_match caveat, point to mcp_tool:_prefix.
			rels = append(rels, spicedb.Relationship{
				ResourceType:  "mcp_rule",
				ResourceID:    ruleID,
				Relation:      "granted",
				CaveatName:    "mcp_tool_name_match",
				CaveatContext: map[string]string{"allowed_prefix": mp.ToolPrefix},
			})
			rels = append(rels, spicedb.Relationship{
				ResourceType: "mcp_tool",
				ResourceID:   "_prefix",
				Relation:     "invoker",
				SubjectType:  "mcp_rule",
				SubjectID:    ruleID,
			})

			if mp.RequiresApproval != nil && *mp.RequiresApproval {
				rels = append(rels, spicedb.Relationship{
					ResourceType:  "mcp_rule",
					ResourceID:    ruleID,
					Relation:      "approval_required",
					CaveatName:    "mcp_tool_name_match",
					CaveatContext: map[string]string{"allowed_prefix": mp.ToolPrefix},
				})
			} else if mp.RequiresApproval != nil && !*mp.RequiresApproval {
				rels = append(rels, spicedb.Relationship{
					ResourceType:  "mcp_rule",
					ResourceID:    ruleID,
					Relation:      "approval_exempt",
					CaveatName:    "mcp_tool_name_match",
					CaveatContext: map[string]string{"allowed_prefix": mp.ToolPrefix},
				})
			}
		} else if mp.ToolName != "" && mp.ParameterName != "" && mp.ParameterValue != "" {
			// Exact tool with parameter prefix constraint.
			rels = append(rels, spicedb.Relationship{
				ResourceType:  "mcp_rule",
				ResourceID:    ruleID,
				Relation:      "granted",
				CaveatName:    "mcp_param_prefix_match",
				CaveatContext: map[string]string{"allowed_prefix": mp.ParameterValue},
			})
			rels = append(rels, spicedb.Relationship{
				ResourceType: "mcp_tool",
				ResourceID:   mp.ToolName + "/" + mp.ParameterName,
				Relation:     "invoker",
				SubjectType:  "mcp_rule",
				SubjectID:    ruleID,
			})

			if mp.RequiresApproval != nil && *mp.RequiresApproval {
				rels = append(rels, spicedb.Relationship{
					ResourceType:  "mcp_rule",
					ResourceID:    ruleID,
					Relation:      "approval_required",
					CaveatName:    "mcp_param_prefix_match",
					CaveatContext: map[string]string{"allowed_prefix": mp.ParameterValue},
				})
			} else if mp.RequiresApproval != nil && !*mp.RequiresApproval {
				rels = append(rels, spicedb.Relationship{
					ResourceType:  "mcp_rule",
					ResourceID:    ruleID,
					Relation:      "approval_exempt",
					CaveatName:    "mcp_param_prefix_match",
					CaveatContext: map[string]string{"allowed_prefix": mp.ParameterValue},
				})
			}
		} else {
			// Exact tool name, no constraints.
			rels = append(rels, spicedb.Relationship{
				ResourceType: "mcp_rule",
				ResourceID:   ruleID,
				Relation:     "granted",
			})
			rels = append(rels, spicedb.Relationship{
				ResourceType: "mcp_tool",
				ResourceID:   mp.ToolName,
				Relation:     "invoker",
				SubjectType:  "mcp_rule",
				SubjectID:    ruleID,
			})

			if mp.RequiresApproval != nil && *mp.RequiresApproval {
				rels = append(rels, spicedb.Relationship{
					ResourceType: "mcp_rule",
					ResourceID:   ruleID,
					Relation:     "approval_required",
				})
			} else if mp.RequiresApproval != nil && !*mp.RequiresApproval {
				rels = append(rels, spicedb.Relationship{
					ResourceType: "mcp_rule",
					ResourceID:   ruleID,
					Relation:     "approval_exempt",
				})
			}
		}

		// MCP exclusions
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
	}

	return rels
}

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
	if path == "" && ex.Suffix == "" && ex.BasenamePrefix == "" {
		return "", nil
	}
	ctx["allowed_path"] = path
	switch {
	case ex.BasenamePrefix != "":
		ctx["allowed_basename_prefix"] = regexEscape(ex.BasenamePrefix)
		return "file_path_and_basename_prefix_match", ctx
	case ex.Suffix != "":
		ctx["allowed_suffix"] = ex.Suffix
		return "file_path_and_suffix_match", ctx
	default:
		return "file_path_match", ctx
	}
}

// regexEscape escapes RE2 metacharacters so a literal string can be embedded
// in a regex pattern. The file_path_and_basename_prefix_match caveat composes
// the basename-prefix value into a regex; escaping prevents metacharacters
// like "." from matching any character.
func regexEscape(s string) string {
	const meta = `\.+*?()|[]{}^$`
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if strings.IndexByte(meta, c) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}
