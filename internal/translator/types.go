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
// When Suffix is set (e.g., ".txt"), only files under Path with that suffix match.
type FilePermission struct {
	Path             string `json:"path"`
	Suffix           string `json:"suffix,omitempty"` // e.g., ".txt", ".go"
	Access           string `json:"access"`           // "read" or "write"
	RequiresApproval *bool  `json:"requires_approval,omitempty"`
	Warning          string `json:"warning,omitempty"`
	Unmatched        bool   `json:"unmatched,omitempty"`
}

// BashPermission represents an allowed command prefix.
type BashPermission struct {
	Prefix           string `json:"prefix"`
	RequiresApproval *bool  `json:"requires_approval,omitempty"`
	Warning          string `json:"warning,omitempty"`
	Unmatched        bool   `json:"unmatched,omitempty"`
}

// WebPermission represents an allowed domain.
type WebPermission struct {
	Domain           string `json:"domain"`
	RequiresApproval *bool  `json:"requires_approval,omitempty"`
	Warning          string `json:"warning,omitempty"`
	Unmatched        bool   `json:"unmatched,omitempty"`
}

// MCPTool represents a discovered MCP tool with its name and description.
type MCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// MCPPermission represents access to an MCP tool, optionally with parameter constraints.
// Either ToolName (exact match) or ToolPrefix (startsWith match) should be set, not both.
type MCPPermission struct {
	ToolName         string `json:"tool_name,omitempty"`
	ToolPrefix       string `json:"tool_prefix,omitempty"`
	ParameterName    string `json:"parameter_name,omitempty"`
	ParameterValue   string `json:"parameter_value,omitempty"`
	RequiresApproval *bool  `json:"requires_approval,omitempty"`
	Warning          string `json:"warning,omitempty"`
	Unmatched        bool   `json:"unmatched,omitempty"`
}

// boolPtr returns a pointer to the given bool value.
func boolPtr(b bool) *bool {
	return &b
}
