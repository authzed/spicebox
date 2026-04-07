package translator

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MCPInfo holds discovered MCP server names from Claude settings,
// and optionally the actual tools discovered from those servers.
type MCPInfo struct {
	ServerNames     []string
	DiscoveredTools []MCPTool
}

// DiscoverMCPs reads Claude settings files and plugin directories to find
// configured MCP servers. It checks project-level .mcp.json, settings files
// with mcpServers keys, and the Claude plugins directory.
func DiscoverMCPs(cwd string) *MCPInfo {
	servers := make(map[string]bool)

	// 1. Project-level .mcp.json — top-level keys are server names.
	readMCPJSON(filepath.Join(cwd, ".mcp.json"), servers)

	// 2. Settings files — mcpServers key contains server names.
	home, _ := os.UserHomeDir()
	for _, path := range []string{
		filepath.Join(home, ".claude", "settings.json"),
		filepath.Join(cwd, ".claude", "settings.json"),
		filepath.Join(cwd, ".claude", "settings.local.json"),
	} {
		readSettingsMCPs(path, servers)
	}

	// 3. Claude plugins directory — each plugin may have a .mcp.json.
	pluginsDir := filepath.Join(home, ".claude", "plugins")
	_ = filepath.WalkDir(pluginsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Name() == ".mcp.json" && !d.IsDir() {
			readMCPJSON(path, servers)
		}
		return nil
	})

	info := &MCPInfo{}
	for name := range servers {
		info.ServerNames = append(info.ServerNames, name)
	}
	return info
}

// readMCPJSON reads a .mcp.json file where top-level keys are server names.
func readMCPJSON(path string, servers map[string]bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) == nil {
		for name := range raw {
			servers[name] = true
		}
	}
}

// readSettingsMCPs reads a Claude settings file and extracts mcpServers keys.
func readSettingsMCPs(path string, servers map[string]bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var settings struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(data, &settings) == nil {
		for name := range settings.MCPServers {
			servers[name] = true
		}
	}
}

// ValidateMCPPermissions checks that MCP permissions reference known servers
// (or exact tool names when DiscoveredTools is populated).
// Also warns about tools that may provide broad access (list, search, query).
// Returns warning messages for any issues found.
func ValidateMCPPermissions(ps *PermissionSet, info *MCPInfo) []string {
	if len(ps.MCPPermissions) == 0 {
		return nil
	}

	knownServers := make(map[string]bool)
	for _, name := range info.ServerNames {
		knownServers[name] = true
	}

	toolsByName := make(map[string]MCPTool)
	for _, t := range info.DiscoveredTools {
		toolsByName[t.Name] = t
	}
	hasDiscoveredTools := len(info.DiscoveredTools) > 0

	var warnings []string
	for _, mp := range ps.MCPPermissions {
		// Determine the name to validate (tool_name or tool_prefix).
		name := mp.ToolName
		if mp.ToolPrefix != "" {
			name = mp.ToolPrefix
		}

		parts := strings.SplitN(name, "__", 3)
		if len(parts) < 2 || parts[0] != "mcp" {
			warnings = append(warnings, fmt.Sprintf("Invalid MCP tool name format: %s (expected mcp__server__... )", name))
			continue
		}
		serverName := parts[1]
		if !knownServers[serverName] {
			warnings = append(warnings, fmt.Sprintf("MCP server %q is not configured (referenced by %s)", serverName, name))
			continue
		}

		if !hasDiscoveredTools {
			continue
		}

		// For exact tool names, validate the specific tool exists.
		if mp.ToolName != "" && len(parts) >= 3 {
			if _, ok := toolsByName[mp.ToolName]; !ok {
				warnings = append(warnings, fmt.Sprintf("MCP tool %s was not found on server %q", mp.ToolName, serverName))
			}
		}

		// For prefixes, warn if no tools match.
		if mp.ToolPrefix != "" {
			matched := false
			for _, t := range info.DiscoveredTools {
				if strings.HasPrefix(t.Name, mp.ToolPrefix) {
					matched = true
					break
				}
			}
			if !matched {
				warnings = append(warnings, fmt.Sprintf("No discovered tools match prefix %q on server %q", mp.ToolPrefix, serverName))
			}
		}

		// Warn about tools that may provide broad access across many items.
		for _, t := range matchedTools(mp, info.DiscoveredTools) {
			if reason := broadAccessReason(t); reason != "" {
				warnings = append(warnings, fmt.Sprintf("%s — %s (consider whether this is intended)", t.Name, reason))
			}
		}
	}
	return warnings
}

// matchedTools returns the discovered tools that a permission grants access to.
func matchedTools(mp MCPPermission, discovered []MCPTool) []MCPTool {
	if mp.ToolName != "" {
		for _, t := range discovered {
			if t.Name == mp.ToolName {
				return []MCPTool{t}
			}
		}
		return nil
	}
	var matched []MCPTool
	for _, t := range discovered {
		if strings.HasPrefix(t.Name, mp.ToolPrefix) {
			matched = append(matched, t)
		}
	}
	return matched
}

// broadAccessReason checks if a tool's name or description suggests it can
// read/list/search across many items, which could expose data beyond what
// the user intended. Returns a short reason string, or "" if no concern.
func broadAccessReason(t MCPTool) string {
	lower := strings.ToLower(t.Name + " " + t.Description)

	// Check tool name segments (after mcp__server__) for broad-access verbs.
	parts := strings.SplitN(t.Name, "__", 3)
	var toolPart string
	if len(parts) >= 3 {
		toolPart = strings.ToLower(parts[2])
	}

	broadNamePrefixes := []string{"list_", "search_", "query_", "find_", "get_all_", "fetch_all_"}
	for _, p := range broadNamePrefixes {
		if strings.HasPrefix(toolPart, p) {
			return fmt.Sprintf("may provide broad read access (%s)", t.Description)
		}
	}

	// Check description for patterns suggesting multi-item access.
	broadDescPatterns := []string{
		"list and search", "list or search",
		"search for ", "search across",
		"query ", "returns all", "fetch all",
		"lists all", "retrieve all", "get all",
	}
	for _, p := range broadDescPatterns {
		if strings.Contains(lower, p) {
			return fmt.Sprintf("may provide broad read access (%s)", t.Description)
		}
	}

	return ""
}
