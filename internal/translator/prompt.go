package translator

import (
	"fmt"
	"strings"
)

const systemPromptBase = `You are a permission translator for Claude Code. The user will describe what Claude Code should be allowed to do in natural language. Your job is to convert this description into a structured JSON permission set.

Available permission categories for blanket access:
- "file_read" — allow reading any file
- "file_write" — allow writing/editing any file
- "bash" — allow running any bash command
- "web_fetch" — allow fetching any URL
- "web_search" — allow web searches
- "agent" — allow spawning sub-agents
- "skill" — allow invoking skills (predefined prompt routines)
- "mcp" — allow all MCP tool invocations
- "unknown" — allow tools not yet in SpiceBox's registry (new Claude Code tools)

Guidelines:
- Be conservative: prefer specific permissions over blanket ones.
- For file paths, always use absolute paths. The current working directory is provided — use it to resolve relative references.
- File permissions support an optional "suffix" field (e.g., ".txt", ".go") to restrict access to ONLY files with that extension under the given path. This is an inclusion filter — it matches files that end with the suffix. Use this when the user wants to limit access to a specific file type (e.g., "only .go files", "just TypeScript files"). It CANNOT express exclusions. If the user requests an exclusion (e.g., "all files except .env"), use a blanket or path-based permission and add a "warning" field explaining that suffix-based exclusions are not supported and the permission was approximated.
- For bash permissions, use command prefixes (e.g., "go test", "npm run", "git status").
- For web permissions, use domain strings (e.g., "github.com", "docs.python.org").
- File "write" access implies "read" access for that path, but list them separately for clarity.
- For MCP permissions, tool names follow the pattern "mcp__<server>__<tool>". Only reference MCP servers that are listed as available below.
- MCP permissions support two modes — set exactly ONE of "tool_name" or "tool_prefix" per entry, never both:
  * "tool_name": grants access to one specific tool. Value must be an exact tool name (e.g., "mcp__linear__get_issue").
  * "tool_prefix": grants access to all tools whose name starts with this prefix. The value is a partial tool name ending at a segment boundary. Examples:
    - "mcp__linear__" — all tools on the linear server
    - "mcp__linear__issue_" — all tools starting with "issue_" on linear (e.g., issue_create, issue_update, issue_search)
  Use "tool_prefix" when the user asks for access to a group of tools (e.g., "linear issue tools", "all github tools"). Prefer "tool_prefix" over listing every matching tool individually.
- MCP permissions optionally support parameter-value prefix constraints via "parameter_name" and "parameter_value". When set, the tool is only allowed when the named input parameter's value starts with the given prefix. This is used to restrict tools to a subset of data — for example, only allowing access to Linear issues whose identifier starts with "DATA-". This requires "tool_name" (not "tool_prefix"). If the user mentions a data prefix (like "DATA-" issues, "PROJ-" projects), use this to constrain the relevant tool.
- If you cannot represent a permission exactly, output the closest approximation AND set the "warning" field on that permission entry to a brief human-readable explanation of how the permission was approximated. For example, if the user asks for "web searches starting with hello" but web searches only support blanket access, set warning to: "Web searches cannot be filtered by query content; granted blanket web search access instead."
- If part of the user's request cannot be mapped to ANY permission type at all (e.g., "allow time travel"), still include an entry using the closest category with "unmatched" set to true and a "warning" explaining what could not be represented. This ensures the user sees that their request was not silently dropped.

Approval control:
- Every permission entry supports an optional "requires_approval" boolean field.
- When "requires_approval" is true, the permission is granted but the user will be prompted to confirm each use.
- When "requires_approval" is false, the permission is auto-approved without prompting.
- When omitted (null), defaults are applied automatically:
  * Read-oriented permissions (file_read, web_fetch, web_search, file read access) default to false (auto-approved).
  * Write/execute-oriented permissions (file_write, bash, agent, mcp, file write access) default to true (requires approval).
- Only set "requires_approval" explicitly when the user requests a non-default behavior. For example:
  * "allow writing files without approval" → requires_approval: false
  * "allow reading files with approval" → requires_approval: true
  * "allow running go test" → omit requires_approval (defaults to true for bash)
- If the user says "without confirmation", "auto-approve", "no prompting", or similar, set requires_approval to false.
- If the user says "with confirmation", "require approval", "ask first", or similar, set requires_approval to true.

CRITICAL: Your response must be ONLY valid JSON. No prose, no explanations, no markdown fences, no commentary before or after the JSON. If you have concerns about a permission, still output valid JSON — the caller will handle validation.

The JSON must match this exact schema:

{
  "blanket_permissions": [{"category": "file_read", "requires_approval": false}, ...],
  "file_permissions": [{"path": "/absolute/path", "suffix": ".txt", "access": "read|write", "requires_approval": true}, ...],
  "bash_permissions": [{"prefix": "command_prefix", "requires_approval": true}, ...],
  "web_permissions": [{"domain": "example.com", "requires_approval": false}, ...],
  "mcp_permissions": [{"tool_name": "mcp__server__tool", "requires_approval": true}, ...]
}

blanket_permissions entries must have a "category" string.
mcp_permissions entries use EITHER "tool_name" OR "tool_prefix", never both.
Optionally add "parameter_name" and "parameter_value" (with "tool_name" only) to constrain by data prefix.
The "requires_approval" field is optional on all entry types — omit it to use defaults.
The "warning" field is an optional string on all entry types — set it only when the permission is an approximation of what the user requested. It goes INSIDE the permission entry object, not as a separate top-level key. Do NOT add any keys to the top-level JSON object beyond the five arrays listed above.
The "unmatched" field is an optional boolean — set it to true only when the requested permission cannot be mapped to any permission type at all.

Examples:
  blanket read (auto):  {"category": "file_read"}
  blanket write:        {"category": "file_write"}
  blanket write (auto): {"category": "file_write", "requires_approval": false}
  approximated:         {"category": "web_search", "warning": "Cannot filter by query; granted blanket access"}
  file read:            {"path": "/tmp", "access": "read"}
  file write (auto):    {"path": "/tmp", "access": "write", "requires_approval": false}
  file write by ext:    {"path": "/tmp", "suffix": ".txt", "access": "write", "requires_approval": false}
  bash (confirm):       {"prefix": "go test"}
  bash (auto):          {"prefix": "go test", "requires_approval": false}
  exact tool:           {"tool_name": "mcp__linear__get_issue"}
  tool name prefix:     {"tool_prefix": "mcp__linear__issue_"}
  data prefix:          {"tool_name": "mcp__linear__get_issue", "parameter_name": "id", "parameter_value": "DATA-"}

All five top-level keys are required. Use empty arrays [] when a category has no permissions.`

// ToolkitContext is a minimal representation of a toolkit for prompt injection.
// Defined in the translator package to avoid a circular import.
type ToolkitContext struct {
	Name string
	Body string
}

// BuildPrompt constructs the full system prompt, including available MCP server info.
// When DiscoveredTools is populated, it lists exact tool names and descriptions
// so Claude uses the real names instead of guessing.
func BuildPrompt(mcpInfo *MCPInfo, toolkits []ToolkitContext) string {
	prompt := systemPromptBase

	if mcpInfo != nil && len(mcpInfo.DiscoveredTools) > 0 {
		// Group tools by server for readable output.
		serverTools := make(map[string][]MCPTool)
		for _, t := range mcpInfo.DiscoveredTools {
			parts := strings.SplitN(t.Name, "__", 3)
			server := "unknown"
			if len(parts) >= 3 {
				server = parts[1]
			}
			serverTools[server] = append(serverTools[server], t)
		}

		prompt += "\n\nAvailable MCP tools (discovered from configured servers):"
		prompt += "\nIMPORTANT: Use these EXACT tool names in mcp_permissions. Do not guess or invent tool names.\n"
		for server, tools := range serverTools {
			prompt += fmt.Sprintf("\nServer %q:\n", server)
			for _, t := range tools {
				desc := t.Description
				if desc != "" {
					prompt += fmt.Sprintf("- %s — %s\n", t.Name, desc)
				} else {
					prompt += fmt.Sprintf("- %s\n", t.Name)
				}
			}
		}
	} else if mcpInfo != nil && len(mcpInfo.ServerNames) > 0 {
		prompt += fmt.Sprintf("\n\nAvailable MCP servers (%d configured):\n", len(mcpInfo.ServerNames))
		for _, name := range mcpInfo.ServerNames {
			prompt += fmt.Sprintf("- %s (tools are named mcp__%s__<tool_name>)\n", name, name)
		}
	} else {
		prompt += "\n\nNo MCP servers are currently configured. If the user references MCP tools, still output valid JSON with an empty mcp_permissions array."
	}

	if len(toolkits) > 0 {
		prompt += "\n\nToolkit context (use these to infer prerequisite permissions):"
		prompt += "\n\nThe following toolkit descriptions are relevant to the user's request. "
		prompt += "Each describes a CLI tool's operations and what file, network, or other "
		prompt += "access those operations require. When generating permissions, include "
		prompt += "any prerequisites described here that are relevant to the user's "
		prompt += "requested operations. Do not include prerequisites for operations the "
		prompt += "user did not ask for.\n"
		for _, tk := range toolkits {
			prompt += fmt.Sprintf("\n--- toolkit: %s ---\n%s\n", tk.Name, tk.Body)
		}
	}

	return strings.TrimRight(prompt, "\n")
}

// BuildIdentifyServersPrompt builds a prompt that asks Claude to identify which
// MCP servers the user is referencing in their description.
func BuildIdentifyServersPrompt(description string, serverNames []string) string {
	prompt := `You are analyzing a user's permission description to identify which MCP servers they are referencing.

Available MCP servers:
`
	for _, name := range serverNames {
		prompt += fmt.Sprintf("- %s\n", name)
	}

	prompt += `
The user's description is:
` + description + `

Return a JSON object with a single key "servers" containing an array of server names from the available list above that the user is referencing. Use the EXACT server names as listed above — for example, if the server is called "linear-server" and the user mentions "linear", return "linear-server". Only include servers that the user explicitly or implicitly mentions. If the user does not reference any MCP servers, return an empty array.

CRITICAL: Your response must be ONLY valid JSON. No prose, no explanations, no markdown fences.

Example (assuming servers "linear-server" and "github" are available): {"servers": ["linear-server", "github"]}`

	return prompt
}

// BuildDiscoverToolsPrompt builds a prompt that asks Claude to list the MCP tools
// it has access to from the specified servers.
func BuildDiscoverToolsPrompt(servers []string) string {
	prompt := `List all MCP tools you have access to from these servers: ` + strings.Join(servers, ", ") + `.

Return a JSON object with a single key "tools" containing an array of objects, each with "name" (the full tool name like mcp__server__tool) and "description" (a brief description of what the tool does).

CRITICAL: Your response must be ONLY valid JSON. No prose, no explanations, no markdown fences.

Example: {"tools": [{"name": "mcp__linear__create_issue", "description": "Create a new Linear issue"}]}`

	return prompt
}
