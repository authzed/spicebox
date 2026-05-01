package translator

import (
	"fmt"
	"path/filepath"
	"strings"
)

// HasExplicitExclusions checks if a PermissionSet contains any explicit
// exclusion rules. SnapshotExisting is not treated as an explicit exclusion
// because it is resolved at confirm time by Materialize.
// Returns human-readable descriptions of each exclusion found.
func HasExplicitExclusions(ps *PermissionSet) []string {
	if ps == nil {
		return nil
	}
	var found []string

	for _, fp := range ps.FilePermissions {
		for _, ex := range fp.Exclusions {
			d := describeFileExclusion(ex)
			found = append(found, fmt.Sprintf("file %s access to %s: excludes %s", fp.Access, fp.Path, d.Description))
		}
	}
	for _, bp := range ps.BashPermissions {
		for _, ex := range bp.Exclusions {
			found = append(found, fmt.Sprintf("bash %q: excludes commands starting with %q", bp.Prefix, ex.Prefix))
		}
	}
	for _, wp := range ps.WebPermissions {
		for _, ex := range wp.Exclusions {
			found = append(found, fmt.Sprintf("web %q: excludes URLs containing %q", wp.Domain, ex.Contains))
		}
	}
	for _, mp := range ps.MCPPermissions {
		for _, ex := range mp.Exclusions {
			d := describeMCPExclusion(ex)
			tool := mp.ToolName
			if mp.ToolPrefix != "" {
				tool = mp.ToolPrefix + "*"
			}
			found = append(found, fmt.Sprintf("MCP %s: excludes %s", tool, d.Description))
		}
	}
	return found
}

// CheckExclusionConflicts checks whether any permissions in the grant
// PermissionSet would be blocked by exclusion rules in the initial session
// PermissionSet. Returns descriptions of each conflict found.
func CheckExclusionConflicts(initial, grant *PermissionSet) []string {
	if initial == nil || grant == nil {
		return nil
	}
	var conflicts []string
	conflicts = append(conflicts, checkFileConflicts(initial, grant)...)
	conflicts = append(conflicts, checkBashConflicts(initial, grant)...)
	conflicts = append(conflicts, checkWebConflicts(initial, grant)...)
	conflicts = append(conflicts, checkMCPConflicts(initial, grant)...)
	return conflicts
}

func checkFileConflicts(initial, grant *PermissionSet) []string {
	var conflicts []string
	for _, gfp := range grant.FilePermissions {
		for _, ifp := range initial.FilePermissions {
			if !fileAccessOverlaps(gfp.Access, ifp.Access) {
				continue
			}
			for _, ex := range ifp.Exclusions {
				if reason := fileExclusionConflictsGrant(gfp, ifp, ex); reason != "" {
					conflicts = append(conflicts, reason)
				}
			}
		}
	}
	return conflicts
}

func fileAccessOverlaps(grantAccess, initialAccess string) bool {
	if grantAccess == initialAccess {
		return true
	}
	// write exclusion also blocks write grants
	if initialAccess == "write" && grantAccess == "write" {
		return true
	}
	return false
}

func fileExclusionConflictsGrant(grant FilePermission, parent FilePermission, ex FileExclusion) string {
	grantPath := grant.Path
	parentPath := parent.Path

	switch ex.Kind {
	case "paths":
		for _, p := range ex.Paths {
			// Grant covers an excluded exact path
			if pathContains(grantPath, p) {
				return fmt.Sprintf(
					"%s access to %q is blocked by an exclusion rule (excluded path: %s)",
					grant.Access, grant.Path, p)
			}
			// Grant IS an excluded exact path
			if filepath.Clean(p) == filepath.Clean(grantPath) {
				return fmt.Sprintf(
					"%s access to %q is blocked by an exclusion rule (exact excluded path)",
					grant.Access, grant.Path)
			}
		}
	default: // "pattern"
		if !pathContains(parentPath, grantPath) {
			return ""
		}
		if ex.BasenamePrefix != "" {
			base := filepath.Base(grantPath)
			if strings.HasPrefix(base, ex.BasenamePrefix) {
				return fmt.Sprintf(
					"%s access to %q is blocked by an exclusion rule (files with basename starting with %q are excluded under %s)",
					grant.Access, grant.Path, ex.BasenamePrefix, parentPath)
			}
			// If grant is a directory (ends in /), the exclusion could block some contents
			if strings.HasSuffix(grantPath, "/") || !strings.Contains(filepath.Base(grantPath), ".") {
				return fmt.Sprintf(
					"%s access to %q may be partially blocked by an exclusion rule (files with basename starting with %q are excluded under %s)",
					grant.Access, grant.Path, ex.BasenamePrefix, parentPath)
			}
		}
		if ex.Suffix != "" {
			if strings.HasSuffix(grantPath, ex.Suffix) {
				return fmt.Sprintf(
					"%s access to %q is blocked by an exclusion rule (%s files are excluded under %s)",
					grant.Access, grant.Path, ex.Suffix, parentPath)
			}
			if grant.Suffix == ex.Suffix {
				return fmt.Sprintf(
					"%s access to %s %s files is blocked by an exclusion rule (%s files are excluded under %s)",
					grant.Access, grant.Path, grant.Suffix, ex.Suffix, parentPath)
			}
		}
		if ex.Path != "" && ex.Suffix == "" && ex.BasenamePrefix == "" {
			exPath := ex.Path
			if pathContains(exPath, grantPath) || pathContains(grantPath, exPath) {
				return fmt.Sprintf(
					"%s access to %q is blocked by an exclusion rule (path %s is excluded)",
					grant.Access, grant.Path, exPath)
			}
		}
	}
	return ""
}

func checkBashConflicts(initial, grant *PermissionSet) []string {
	var conflicts []string
	for _, gbp := range grant.BashPermissions {
		for _, ibp := range initial.BashPermissions {
			for _, ex := range ibp.Exclusions {
				if bashExclusionConflictsGrant(gbp, ex) {
					conflicts = append(conflicts, fmt.Sprintf(
						"bash commands starting with %q may be blocked by an exclusion rule (commands starting with %q are excluded)",
						gbp.Prefix, ex.Prefix))
				}
			}
		}
	}
	return conflicts
}

func bashExclusionConflictsGrant(grant BashPermission, ex BashExclusion) bool {
	// Grant prefix starts with excluded prefix (grant is more specific, definitely blocked)
	if strings.HasPrefix(grant.Prefix, ex.Prefix) {
		return true
	}
	// Excluded prefix starts with grant prefix (grant is broader, partially blocked)
	if strings.HasPrefix(ex.Prefix, grant.Prefix) {
		return true
	}
	return false
}

func checkWebConflicts(initial, grant *PermissionSet) []string {
	var conflicts []string
	for _, gwp := range grant.WebPermissions {
		for _, iwp := range initial.WebPermissions {
			for _, ex := range iwp.Exclusions {
				if webExclusionConflictsGrant(gwp, ex) {
					conflicts = append(conflicts, fmt.Sprintf(
						"web access to %q may be blocked by an exclusion rule (URLs containing %q are excluded)",
						gwp.Domain, ex.Contains))
				}
			}
		}
	}
	return conflicts
}

func webExclusionConflictsGrant(grant WebPermission, ex WebExclusion) bool {
	// The grant's domain is a substring match. The exclusion's Contains is also
	// substring-based. If either contains the other, there's overlap.
	return strings.Contains(grant.Domain, ex.Contains) || strings.Contains(ex.Contains, grant.Domain)
}

func checkMCPConflicts(initial, grant *PermissionSet) []string {
	var conflicts []string
	for _, gmp := range grant.MCPPermissions {
		for _, imp := range initial.MCPPermissions {
			for _, ex := range imp.Exclusions {
				if reason := mcpExclusionConflictsGrant(gmp, ex); reason != "" {
					conflicts = append(conflicts, reason)
				}
			}
		}
	}
	return conflicts
}

func mcpExclusionConflictsGrant(grant MCPPermission, ex MCPExclusion) string {
	grantTool := grant.ToolName
	if grant.ToolPrefix != "" {
		grantTool = grant.ToolPrefix
	}

	if ex.ToolPrefix != "" {
		if grant.ToolPrefix != "" {
			if strings.HasPrefix(grant.ToolPrefix, ex.ToolPrefix) || strings.HasPrefix(ex.ToolPrefix, grant.ToolPrefix) {
				return fmt.Sprintf(
					"MCP tools matching %q may be blocked by an exclusion rule (tools starting with %q are excluded)",
					grantTool, ex.ToolPrefix)
			}
		}
		if grant.ToolName != "" && strings.HasPrefix(grant.ToolName, ex.ToolPrefix) {
			return fmt.Sprintf(
				"MCP tool %q is blocked by an exclusion rule (tools starting with %q are excluded)",
				grant.ToolName, ex.ToolPrefix)
		}
	}

	if ex.ToolName != "" {
		if grant.ToolName == ex.ToolName {
			return fmt.Sprintf(
				"MCP tool %q is blocked by an exclusion rule",
				grant.ToolName)
		}
		if grant.ToolPrefix != "" && strings.HasPrefix(ex.ToolName, grant.ToolPrefix) {
			return fmt.Sprintf(
				"MCP tools matching %q may be partially blocked by an exclusion rule (tool %q is excluded)",
				grant.ToolPrefix, ex.ToolName)
		}
	}

	return ""
}

// pathContains reports whether child is under parent (prefix-based).
func pathContains(parent, child string) bool {
	if parent == "" {
		return true
	}
	p := filepath.Clean(parent)
	c := filepath.Clean(child)
	if p == c {
		return true
	}
	if !strings.HasSuffix(p, string(filepath.Separator)) {
		p += string(filepath.Separator)
	}
	return strings.HasPrefix(c, p)
}
