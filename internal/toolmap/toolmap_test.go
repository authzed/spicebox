package toolmap

import (
	"encoding/json"
	"testing"
)

func TestMapToolCall(t *testing.T) {
	tests := []struct {
		name           string
		toolName       string
		toolInput      json.RawMessage
		cwd            string
		wantErr        bool
		wantCategory   string
		wantResType    string
		wantResID      string
		wantPermission string
		wantCaveat     map[string]string
		wantFallbacks  int // expected number of fallback checks; 0 means none
	}{
		{
			name:           "Read tool maps to file_read category",
			toolName:       "Read",
			toolInput:      json.RawMessage(`{"file_path":"/tmp/foo.txt"}`),
			wantCategory:   "file_read",
			wantResType:    "file_resource",
			wantResID:      "files",
			wantPermission: "read",
			wantCaveat:     map[string]string{"requested_path": "/tmp/foo.txt"},
		},
		{
			name:           "Edit tool maps to file_write category",
			toolName:       "Edit",
			toolInput:      json.RawMessage(`{"file_path":"/tmp/bar.go"}`),
			wantCategory:   "file_write",
			wantResType:    "file_resource",
			wantResID:      "files",
			wantPermission: "write",
			wantCaveat:     map[string]string{"requested_path": "/tmp/bar.go"},
		},
		{
			name:           "Write tool maps to file_write category",
			toolName:       "Write",
			toolInput:      json.RawMessage(`{"file_path":"/tmp/new.txt"}`),
			wantCategory:   "file_write",
			wantResType:    "file_resource",
			wantResID:      "files",
			wantPermission: "write",
			wantCaveat:     map[string]string{"requested_path": "/tmp/new.txt"},
		},
		{
			name:           "Bash tool maps to bash category with command",
			toolName:       "Bash",
			toolInput:      json.RawMessage(`{"command":"ls -la"}`),
			wantCategory:   "bash",
			wantResType:    "bash_resource",
			wantResID:      "commands",
			wantPermission: "execute",
			wantCaveat:     map[string]string{"requested_command": "ls -la"},
		},
		{
			name:           "WebFetch maps to web_fetch category with url",
			toolName:       "WebFetch",
			toolInput:      json.RawMessage(`{"url":"https://example.com"}`),
			wantCategory:   "web_fetch",
			wantResType:    "web_resource",
			wantResID:      "web",
			wantPermission: "fetch",
			wantCaveat:     map[string]string{"requested_url": "https://example.com"},
		},
		{
			name:           "WebSearch maps to web_search with no caveat context",
			toolName:       "WebSearch",
			toolInput:      json.RawMessage(`{}`),
			wantCategory:   "web_search",
			wantResType:    "web_resource",
			wantResID:      "web",
			wantPermission: "search",
			wantCaveat:     nil,
		},
		{
			name:           "Agent maps to agent category",
			toolName:       "Agent",
			toolInput:      json.RawMessage(`{}`),
			wantCategory:   "agent",
			wantResType:    "agent_resource",
			wantResID:      "agent",
			wantPermission: "spawn",
			wantCaveat:     nil,
		},
		{
			name:           "Glob with empty path falls back to cwd",
			toolName:       "Glob",
			toolInput:      json.RawMessage(`{"pattern":"*.go"}`),
			cwd:            "/home/user/project",
			wantCategory:   "file_read",
			wantResType:    "file_resource",
			wantResID:      "files",
			wantPermission: "read",
			wantCaveat:     map[string]string{"requested_path": "/home/user/project"},
		},
		{
			name:           "Glob with path uses provided path",
			toolName:       "Glob",
			toolInput:      json.RawMessage(`{"pattern":"*.go","path":"/opt/src"}`),
			cwd:            "/home/user/project",
			wantCategory:   "file_read",
			wantResType:    "file_resource",
			wantResID:      "files",
			wantPermission: "read",
			wantCaveat:     map[string]string{"requested_path": "/opt/src"},
		},
		{
			name:           "Grep with empty path falls back to cwd",
			toolName:       "Grep",
			toolInput:      json.RawMessage(`{"pattern":"TODO"}`),
			cwd:            "/workspace",
			wantCategory:   "file_read",
			wantResType:    "file_resource",
			wantResID:      "files",
			wantPermission: "read",
			wantCaveat:     map[string]string{"requested_path": "/workspace"},
		},
		{
			name:           "MCP tool maps to mcp category with fallbacks",
			toolName:       "mcp__myserver__mytool",
			toolInput:      json.RawMessage(`{"repo":"myrepo"}`),
			wantCategory:   "mcp",
			wantResType:    "mcp_tool",
			wantResID:      "mcp__myserver__mytool",
			wantPermission: "invoke",
			wantCaveat:     nil,
			wantFallbacks:  2, // prefix fallback + one param fallback
		},
		{
			name:           "Skill maps to skill category",
			toolName:       "Skill",
			toolInput:      json.RawMessage(`{"skill":"commit"}`),
			wantCategory:   "skill",
			wantResType:    "tool_category",
			wantResID:      "skills",
			wantPermission: "use",
			wantCaveat:     map[string]string{"requested_skill": "commit"},
		},
		{
			name:           "ToolSearch maps to skill category",
			toolName:       "ToolSearch",
			toolInput:      json.RawMessage(`{"query":"chrome tabs"}`),
			wantCategory:   "skill",
			wantResType:    "tool_category",
			wantResID:      "skills",
			wantPermission: "use",
			wantCaveat:     map[string]string{"requested_skill": "chrome tabs"},
		},
		{
			name:           "EnterWorktree maps to bash category",
			toolName:       "EnterWorktree",
			toolInput:      json.RawMessage(`{}`),
			wantCategory:   "bash",
			wantResType:    "bash_resource",
			wantResID:      "commands",
			wantPermission: "execute",
			wantCaveat:     nil,
		},
		{
			name:           "ListMcpResourcesTool maps to mcp category",
			toolName:       "ListMcpResourcesTool",
			toolInput:      json.RawMessage(`{}`),
			wantCategory:   "mcp",
			wantResType:    "mcp_tool",
			wantResID:      "mcp_resources",
			wantPermission: "invoke",
			wantCaveat:     nil,
		},
		{
			name:           "Unknown tool maps to unknown category (not error)",
			toolName:       "CompletelyUnknown",
			toolInput:      json.RawMessage(`{}`),
			wantCategory:   "unknown",
			wantResType:    "tool_category",
			wantResID:      "unknown_tools",
			wantPermission: "use",
			wantCaveat:     map[string]string{"requested_tool": "CompletelyUnknown"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MapToolCall(tt.toolName, tt.toolInput, tt.cwd)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Category != tt.wantCategory {
				t.Errorf("Category = %q, want %q", got.Category, tt.wantCategory)
			}
			if got.ResourceType != tt.wantResType {
				t.Errorf("ResourceType = %q, want %q", got.ResourceType, tt.wantResType)
			}
			if got.ResourceID != tt.wantResID {
				t.Errorf("ResourceID = %q, want %q", got.ResourceID, tt.wantResID)
			}
			if got.Permission != tt.wantPermission {
				t.Errorf("Permission = %q, want %q", got.Permission, tt.wantPermission)
			}

			// Check caveat context.
			if tt.wantCaveat == nil {
				if got.CaveatContext != nil {
					t.Errorf("CaveatContext = %v, want nil", got.CaveatContext)
				}
			} else {
				if got.CaveatContext == nil {
					t.Fatalf("CaveatContext is nil, want %v", tt.wantCaveat)
				}
				for k, v := range tt.wantCaveat {
					if got.CaveatContext[k] != v {
						t.Errorf("CaveatContext[%q] = %q, want %q", k, got.CaveatContext[k], v)
					}
				}
				if len(got.CaveatContext) != len(tt.wantCaveat) {
					t.Errorf("CaveatContext has %d keys, want %d", len(got.CaveatContext), len(tt.wantCaveat))
				}
			}

			// Check fallbacks.
			if tt.wantFallbacks > 0 {
				if len(got.FallbackChecks) != tt.wantFallbacks {
					t.Errorf("FallbackChecks count = %d, want %d", len(got.FallbackChecks), tt.wantFallbacks)
				}
			} else {
				if len(got.FallbackChecks) != 0 {
					t.Errorf("FallbackChecks count = %d, want 0", len(got.FallbackChecks))
				}
			}
		})
	}

	// Agent tools all map to the same CheckParams.
	agentTools := []string{
		"TaskCreate", "TaskUpdate", "TaskGet", "TaskList", "TaskOutput", "TaskStop",
		"SendMessage",
		"CronCreate", "CronDelete", "CronList", "RemoteTrigger",
		"TeamCreate", "TeamDelete",
	}
	for _, toolName := range agentTools {
		t.Run(toolName+" maps to agent category", func(t *testing.T) {
			got, err := MapToolCall(toolName, json.RawMessage(`{}`), "")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Category != "agent" {
				t.Errorf("Category = %q, want %q", got.Category, "agent")
			}
			if got.ResourceType != "agent_resource" {
				t.Errorf("ResourceType = %q, want %q", got.ResourceType, "agent_resource")
			}
			if got.ResourceID != "agent" {
				t.Errorf("ResourceID = %q, want %q", got.ResourceID, "agent")
			}
			if got.Permission != "spawn" {
				t.Errorf("Permission = %q, want %q", got.Permission, "spawn")
			}
			if got.CaveatContext != nil {
				t.Errorf("CaveatContext = %v, want nil", got.CaveatContext)
			}
		})
	}
}

func TestMapToolCall_MCPFallbackDetails(t *testing.T) {
	toolName := "mcp__github__create_issue"
	input := json.RawMessage(`{"repo":"authzed/spicedb","title":"bug"}`)

	got, err := MapToolCall(toolName, input, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Primary check should target the exact tool name.
	if got.ResourceID != toolName {
		t.Errorf("primary ResourceID = %q, want %q", got.ResourceID, toolName)
	}

	// There should be 3 fallbacks: 1 prefix + 2 param-value.
	if len(got.FallbackChecks) != 3 {
		t.Fatalf("FallbackChecks count = %d, want 3", len(got.FallbackChecks))
	}

	// First fallback is always the prefix check.
	prefix := got.FallbackChecks[0]
	if prefix.ResourceID != "_prefix" {
		t.Errorf("prefix fallback ResourceID = %q, want %q", prefix.ResourceID, "_prefix")
	}
	if prefix.CaveatContext["requested_tool"] != toolName {
		t.Errorf("prefix fallback requested_tool = %q, want %q", prefix.CaveatContext["requested_tool"], toolName)
	}

	// Remaining fallbacks should be param-based. Collect them by resource ID.
	paramFallbacks := make(map[string]string)
	for _, fb := range got.FallbackChecks[1:] {
		paramFallbacks[fb.ResourceID] = fb.CaveatContext["requested_value"]
	}

	wantParams := map[string]string{
		toolName + "/repo":  "authzed/spicedb",
		toolName + "/title": "bug",
	}
	for k, v := range wantParams {
		if paramFallbacks[k] != v {
			t.Errorf("param fallback[%q] = %q, want %q", k, paramFallbacks[k], v)
		}
	}
}

func TestMapToolCall_InvalidJSON(t *testing.T) {
	_, err := MapToolCall("Read", json.RawMessage(`{invalid`), "")
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

func TestMapToolCall_EmptyInput(t *testing.T) {
	// Empty input should not error; getString returns "" for missing keys.
	got, err := MapToolCall("Read", nil, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CaveatContext["requested_path"] != "" {
		t.Errorf("expected empty requested_path, got %q", got.CaveatContext["requested_path"])
	}
}
