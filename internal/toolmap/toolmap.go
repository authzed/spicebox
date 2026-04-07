package toolmap

import (
	"encoding/json"
	"fmt"
	"strings"
)

// CheckParams describes how to check a tool call against SpiceDB.
type CheckParams struct {
	// Category is the tool_category ID for blanket permission checks.
	Category string
	// ResourceType is the SpiceDB resource type for specific checks.
	ResourceType string
	// ResourceID is the SpiceDB resource ID.
	ResourceID string
	// Permission is the SpiceDB permission to check.
	Permission string
	// CaveatContext holds caveat variable values for the check.
	CaveatContext map[string]string
	// FallbackChecks are tried in order if the primary specific check is denied.
	FallbackChecks []*CheckParams
}

// MapToolCall maps a Claude Code tool name and input to SpiceDB check parameters.
// Unknown tools are routed to the "unknown" category for policy-based handling.
func MapToolCall(toolName string, toolInput json.RawMessage, cwd string) (*CheckParams, error) {
	var input map[string]interface{}
	if len(toolInput) > 0 {
		if err := json.Unmarshal(toolInput, &input); err != nil {
			return nil, fmt.Errorf("parse tool_input: %w", err)
		}
	}

	getString := func(key string) string {
		if v, ok := input[key]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
		return ""
	}

	switch toolName {
	case "Read":
		return &CheckParams{
			Category:      "file_read",
			ResourceType:  "file_resource",
			ResourceID:    "files",
			Permission:    "read",
			CaveatContext: map[string]string{"requested_path": getString("file_path")},
		}, nil

	case "Edit":
		return &CheckParams{
			Category:      "file_write",
			ResourceType:  "file_resource",
			ResourceID:    "files",
			Permission:    "write",
			CaveatContext: map[string]string{"requested_path": getString("file_path")},
		}, nil

	case "Write":
		return &CheckParams{
			Category:      "file_write",
			ResourceType:  "file_resource",
			ResourceID:    "files",
			Permission:    "write",
			CaveatContext: map[string]string{"requested_path": getString("file_path")},
		}, nil

	case "NotebookEdit":
		return &CheckParams{
			Category:      "file_write",
			ResourceType:  "file_resource",
			ResourceID:    "files",
			Permission:    "write",
			CaveatContext: map[string]string{"requested_path": getString("notebook_path")},
		}, nil

	case "Glob":
		path := getString("path")
		if path == "" {
			path = cwd
		}
		return &CheckParams{
			Category:      "file_read",
			ResourceType:  "file_resource",
			ResourceID:    "files",
			Permission:    "read",
			CaveatContext: map[string]string{"requested_path": path},
		}, nil

	case "Grep":
		path := getString("path")
		if path == "" {
			path = cwd
		}
		return &CheckParams{
			Category:      "file_read",
			ResourceType:  "file_resource",
			ResourceID:    "files",
			Permission:    "read",
			CaveatContext: map[string]string{"requested_path": path},
		}, nil

	case "Bash":
		return &CheckParams{
			Category:      "bash",
			ResourceType:  "bash_resource",
			ResourceID:    "commands",
			Permission:    "execute",
			CaveatContext: map[string]string{"requested_command": getString("command")},
		}, nil

	case "WebFetch":
		return &CheckParams{
			Category:      "web_fetch",
			ResourceType:  "web_resource",
			ResourceID:    "web",
			Permission:    "fetch",
			CaveatContext: map[string]string{"requested_url": getString("url")},
		}, nil

	case "WebSearch":
		return &CheckParams{
			Category:     "web_search",
			ResourceType: "web_resource",
			ResourceID:   "web",
			Permission:   "search",
		}, nil

	case "Agent":
		return &CheckParams{
			Category:     "agent",
			ResourceType: "agent_resource",
			ResourceID:   "agent",
			Permission:   "spawn",
		}, nil

	case "LSP":
		// LSP is a read-only code intelligence tool — treat like file read.
		return &CheckParams{
			Category:      "file_read",
			ResourceType:  "file_resource",
			ResourceID:    "files",
			Permission:    "read",
			CaveatContext: map[string]string{"requested_path": getString("filePath")},
		}, nil

	case "Skill":
		return &CheckParams{
			Category:     "skill",
			ResourceType: "tool_category",
			ResourceID:   "skills",
			Permission:   "use",
			CaveatContext: map[string]string{"requested_skill": getString("skill")},
		}, nil

	case "ToolSearch":
		return &CheckParams{
			Category:     "skill",
			ResourceType: "tool_category",
			ResourceID:   "skills",
			Permission:   "use",
			CaveatContext: map[string]string{"requested_skill": getString("query")},
		}, nil

	case "TaskCreate", "TaskUpdate", "TaskGet", "TaskList", "TaskOutput", "TaskStop",
		"SendMessage",
		"CronCreate", "CronDelete", "CronList", "RemoteTrigger",
		"TeamCreate", "TeamDelete":
		return &CheckParams{
			Category:     "agent",
			ResourceType: "agent_resource",
			ResourceID:   "agent",
			Permission:   "spawn",
		}, nil

	case "EnterWorktree", "ExitWorktree":
		return &CheckParams{
			Category:     "bash",
			ResourceType: "bash_resource",
			ResourceID:   "commands",
			Permission:   "execute",
		}, nil

	case "ListMcpResourcesTool", "ReadMcpResourceTool":
		return &CheckParams{
			Category:     "mcp",
			ResourceType: "mcp_tool",
			ResourceID:   "mcp_resources",
			Permission:   "invoke",
		}, nil

	default:
		// MCP tools have names like "mcp__server__tool"
		if strings.HasPrefix(toolName, "mcp__") {
			fallbacks := []*CheckParams{
				// Tool-name prefix matching (mcp_tool:_prefix).
				{
					ResourceType:  "mcp_tool",
					ResourceID:    "_prefix",
					Permission:    "invoke",
					CaveatContext: map[string]string{"requested_tool": toolName},
				},
			}
			// Parameter-value prefix matching (mcp_tool:{tool}/{param}).
			for k, v := range input {
				if s, ok := v.(string); ok {
					fallbacks = append(fallbacks, &CheckParams{
						ResourceType:  "mcp_tool",
						ResourceID:    toolName + "/" + k,
						Permission:    "invoke",
						CaveatContext: map[string]string{"requested_value": s},
					})
				}
			}
			return &CheckParams{
				Category:       "mcp",
				ResourceType:   "mcp_tool",
				ResourceID:     toolName,
				Permission:     "invoke",
				FallbackChecks: fallbacks,
			}, nil
		}

		// Unknown tools get routed to the "unknown" category rather than hard-denied.
		// This prevents SpiceBox from breaking when Claude Code ships new tools.
		// The permission system decides whether to allow or deny:
		//   - Permissive sessions can grant blanket "unknown" category access
		//   - Restrictive sessions can deny it, requiring a toolmap update
		return &CheckParams{
			Category:     "unknown",
			ResourceType: "tool_category",
			ResourceID:   "unknown_tools",
			Permission:   "use",
			CaveatContext: map[string]string{"requested_tool": toolName},
		}, nil
	}
}
