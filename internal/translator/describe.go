package translator

import (
	"fmt"
	"strings"
)

// PermissionDescription pairs a short label with a human-readable explanation.
type PermissionDescription struct {
	Label            string
	Description      string
	Kind             string // "blanket", "file", "bash", "web", "mcp"
	Index            int    // index within the permission kind's slice
	RequiresApproval bool   // whether this permission requires user confirmation
	Warning          string // non-empty when the permission is an approximation
	Unmatched        bool   // true when the permission could not be represented at all
	Exclusions       []ExclusionDescription
}

// ExclusionDescription describes one exclusion nested under a parent
// PermissionDescription.
type ExclusionDescription struct {
	Description string
	Reason      string
	Collapsed   bool
	Count       int
}

// Describe returns a human-readable list of what a PermissionSet enables.
func Describe(ps *PermissionSet) []PermissionDescription {
	var descs []PermissionDescription

	for i, bp := range ps.BlanketPermissions {
		approval := bp.RequiresApproval != nil && *bp.RequiresApproval
		descs = append(descs, PermissionDescription{
			Label:            "blanket:" + bp.Category,
			Description:      describeBlanket(bp.Category),
			Kind:             "blanket",
			Index:            i,
			RequiresApproval: approval,
			Warning:          bp.Warning,
			Unmatched:        bp.Unmatched,
		})
	}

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

	for i, bp := range ps.BashPermissions {
		approval := bp.RequiresApproval != nil && *bp.RequiresApproval
		var exDescs []ExclusionDescription
		for _, ex := range bp.Exclusions {
			exDescs = append(exDescs, ExclusionDescription{
				Description: fmt.Sprintf("commands starting with %q", ex.Prefix),
				Reason:      ex.Reason,
			})
		}
		descs = append(descs, PermissionDescription{
			Label:            "bash:" + bp.Prefix,
			Description:      fmt.Sprintf("Run commands starting with %q", bp.Prefix),
			Kind:             "bash",
			Index:            i,
			RequiresApproval: approval,
			Warning:          bp.Warning,
			Unmatched:        bp.Unmatched,
			Exclusions:       exDescs,
		})
	}

	for i, wp := range ps.WebPermissions {
		approval := wp.RequiresApproval != nil && *wp.RequiresApproval
		var exDescs []ExclusionDescription
		for _, ex := range wp.Exclusions {
			exDescs = append(exDescs, ExclusionDescription{
				Description: fmt.Sprintf("URLs containing %q", ex.Contains),
				Reason:      ex.Reason,
			})
		}
		descs = append(descs, PermissionDescription{
			Label:            "web:" + wp.Domain,
			Description:      fmt.Sprintf("Fetch URLs containing %q", wp.Domain),
			Kind:             "web",
			Index:            i,
			RequiresApproval: approval,
			Warning:          wp.Warning,
			Unmatched:        wp.Unmatched,
			Exclusions:       exDescs,
		})
	}

	for i, mp := range ps.MCPPermissions {
		var desc, label string
		if mp.ToolPrefix != "" {
			label = "mcp_prefix:" + mp.ToolPrefix
			desc = fmt.Sprintf("Invoke MCP tools starting with %q", mp.ToolPrefix)
		} else {
			label = "mcp:" + mp.ToolName
			desc = fmt.Sprintf("Invoke MCP tool %s", mp.ToolName)
			if mp.ParameterName != "" && mp.ParameterValue != "" {
				desc += fmt.Sprintf(" (only when %s starts with %q)", mp.ParameterName, mp.ParameterValue)
			}
		}
		approval := mp.RequiresApproval != nil && *mp.RequiresApproval
		var exDescs []ExclusionDescription
		for _, ex := range mp.Exclusions {
			exDescs = append(exDescs, describeMCPExclusion(ex))
		}
		descs = append(descs, PermissionDescription{
			Label:            label,
			Description:      desc,
			Kind:             "mcp",
			Index:            i,
			RequiresApproval: approval,
			Warning:          mp.Warning,
			Unmatched:        mp.Unmatched,
			Exclusions:       exDescs,
		})
	}

	return descs
}

func describeFileExclusion(ex FileExclusion) ExclusionDescription {
	switch ex.Kind {
	case "paths":
		return ExclusionDescription{
			Description: fmt.Sprintf("%d excluded paths", len(ex.Paths)),
			Collapsed:   true,
			Count:       len(ex.Paths),
			Reason:      ex.Reason,
		}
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

func describeMCPExclusion(ex MCPExclusion) ExclusionDescription {
	if ex.ToolPrefix != "" {
		return ExclusionDescription{
			Description: fmt.Sprintf("MCP tools starting with %q", ex.ToolPrefix),
			Reason:      ex.Reason,
		}
	}
	if ex.ToolName != "" && ex.ParameterName != "" && ex.ParameterValue != "" {
		return ExclusionDescription{
			Description: fmt.Sprintf("MCP tool %s when %s starts with %q", ex.ToolName, ex.ParameterName, ex.ParameterValue),
			Reason:      ex.Reason,
		}
	}
	return ExclusionDescription{
		Description: fmt.Sprintf("MCP tool %s", ex.ToolName),
		Reason:      ex.Reason,
	}
}

// FilterPermissions returns a new PermissionSet containing only the permissions
// corresponding to the given descriptions.
func FilterPermissions(ps *PermissionSet, descs []PermissionDescription) *PermissionSet {
	result := &PermissionSet{}
	for _, d := range descs {
		switch d.Kind {
		case "blanket":
			result.BlanketPermissions = append(result.BlanketPermissions, ps.BlanketPermissions[d.Index])
		case "file":
			result.FilePermissions = append(result.FilePermissions, ps.FilePermissions[d.Index])
		case "bash":
			result.BashPermissions = append(result.BashPermissions, ps.BashPermissions[d.Index])
		case "web":
			result.WebPermissions = append(result.WebPermissions, ps.WebPermissions[d.Index])
		case "mcp":
			result.MCPPermissions = append(result.MCPPermissions, ps.MCPPermissions[d.Index])
		}
	}
	return result
}

// SandboxPrompter provides the system prompt snippet for the active sandbox.
// This is satisfied by sandbox.Sandbox implementations.
type SandboxPrompter interface {
	SystemPromptSnippet() string
}

// SummarizePermissions returns a human-readable summary of the granted permissions,
// suitable for injecting into Claude's system prompt so it knows its boundaries.
// The cwd is used to tell Claude where to write the SECUREAGENTS.md file.
// If sandbox is non-nil, its system prompt snippet is appended.
func SummarizePermissions(ps *PermissionSet, cwd string, sandbox SandboxPrompter) string {
	descs := Describe(ps)
	if len(descs) == 0 {
		return "You have no granted permissions. All tool calls will be denied."
	}

	s := "You are operating under SpiceBox permission control. Tool calls that exceed your granted permissions will be automatically denied by a pre-tool-use hook.\n\nYour granted permissions:\n"
	for _, d := range descs {
		suffix := " (auto-approved)"
		if d.RequiresApproval {
			suffix = " (requires approval)"
		}
		line := fmt.Sprintf("- %s%s", d.Description, suffix)
		if len(d.Exclusions) > 0 {
			var parts []string
			for _, ex := range d.Exclusions {
				parts = append(parts, "except "+ex.Description)
			}
			line += " (" + strings.Join(parts, "; ") + ")"
		}
		s += line + "\n"
	}
	s += "\nPermissions marked \"auto-approved\" will be silently allowed. Permissions marked \"requires approval\" will prompt the user for confirmation before proceeding."
	s += "\nAny tool call outside these permissions will be blocked. Do not attempt actions you are not permitted to perform."
	if sandbox != nil {
		if snippet := sandbox.SystemPromptSnippet(); snippet != "" {
			s += "\n" + snippet
		}
	}

	s += fmt.Sprintf("\n\nSaving permissions: ONLY if the user explicitly asks you to save, persist, or remember the current session's SpiceBox permissions, write a natural-language description of the above granted permissions to the file %s/SECUREAGENTS.md. Do NOT write this file proactively or without a direct request from the user. The file contents should be a plain description suitable for use as a SpiceBox permission prompt (not JSON, not a list of internal labels — just a human-readable description of what is allowed, like the original prompt that was used to create these permissions). This allows the permissions to be automatically loaded as the default prompt the next time SpiceBox is run in this directory.", cwd)

	return s
}

func describeBlanket(cat string) string {
	switch cat {
	case "file_read":
		return "Read any file"
	case "file_write":
		return "Write/edit any file"
	case "bash":
		return "Run any bash command"
	case "web_fetch":
		return "Fetch any URL"
	case "web_search":
		return "Perform web searches"
	case "agent":
		return "Spawn sub-agents"
	case "mcp":
		return "Invoke any MCP tool"
	default:
		return "Allow " + cat
	}
}
