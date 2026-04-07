package network

import (
	"fmt"
	"strings"
)

// BypassPerms controls which enforcement layers are disabled.
type BypassPerms struct {
	Network    bool // Skip network restrictions in sandbox
	Filesystem bool // Skip filesystem restrictions in sandbox
	ToolCalls  bool // Skip SpiceDB tool-call checks (always allow)
}

// ParseBypassPerms parses a comma-separated string of bypass keys.
// Valid keys: "network", "filesystem", "toolcalls".
func ParseBypassPerms(s string) (BypassPerms, error) {
	if s == "" {
		return BypassPerms{}, nil
	}
	var bp BypassPerms
	for _, key := range strings.Split(s, ",") {
		switch strings.TrimSpace(key) {
		case "network":
			bp.Network = true
		case "filesystem":
			bp.Filesystem = true
		case "toolcalls":
			bp.ToolCalls = true
		default:
			return BypassPerms{}, fmt.Errorf("unknown bypass key: %q (valid: network, filesystem, toolcalls)", key)
		}
	}
	return bp, nil
}
