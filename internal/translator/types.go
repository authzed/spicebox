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

// WebExclusion subtracts a URL substring match from a WebPermission.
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
