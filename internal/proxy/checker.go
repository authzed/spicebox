package proxy

import (
	"context"
	"encoding/json"

	authzed "github.com/authzed/authzed-go/v1"
	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/toolmap"
)

// ToolCheckResult describes the outcome of checking a tool_use block.
type ToolCheckResult struct {
	Allowed bool
	Reason  string
}

// Checker performs SpiceDB permission checks for tool_use content blocks.
type Checker struct {
	client   *authzed.Client
	cwd      string
	approver *Approver // if nil, needs_approval → deny
}

// NewChecker creates a new permission checker.
func NewChecker(client *authzed.Client, cwd string, approver *Approver) *Checker {
	return &Checker{client: client, cwd: cwd, approver: approver}
}

// CheckToolUse checks whether a tool_use block should be allowed.
// If the permission requires approval and an approver is set, it blocks
// until the user decides. Otherwise, needs_approval is treated as deny.
func (c *Checker) CheckToolUse(ctx context.Context, toolName string, toolInput json.RawMessage) ToolCheckResult {
	params, err := toolmap.MapToolCall(toolName, toolInput, c.cwd)
	if err != nil {
		debuglog.Printf("checker: failed to parse tool input for %q: %v", toolName, err)
		return ToolCheckResult{Allowed: false, Reason: "failed to parse tool input"}
	}

	// 1. Check blanket tool category permission.
	if params.Category != "" {
		result, err := spicedb.CheckPermission(ctx, c.client, "tool_category", params.Category, "use", nil)
		if err != nil {
			debuglog.Printf("checker: blanket check error for %q: %v", params.Category, err)
		} else if result.Allowed {
			if c.checkNeedsApproval(ctx, "tool_category", params.Category, "use", nil) {
				return c.requestApproval(toolName, toolInput, "blanket "+params.Category)
			}
			debuglog.Printf("checker: ALLOW (blanket %q)", params.Category)
			return ToolCheckResult{Allowed: true}
		}
	}

	// 2. Check specific resource permission with caveat context.
	result, err := spicedb.CheckPermission(ctx, c.client, params.ResourceType, params.ResourceID, params.Permission, params.CaveatContext)
	if err != nil {
		debuglog.Printf("checker: specific check error: %v", err)
		return ToolCheckResult{Allowed: false, Reason: "permission check failed"}
	}

	if result.Allowed {
		if c.checkNeedsApproval(ctx, params.ResourceType, params.ResourceID, params.Permission, params.CaveatContext) {
			return c.requestApproval(toolName, toolInput, "specific "+params.ResourceType+":"+params.ResourceID)
		}
		debuglog.Printf("checker: ALLOW (specific %s:%s)", params.ResourceType, params.ResourceID)
		return ToolCheckResult{Allowed: true}
	}

	// 3. Try fallback checks.
	for _, fb := range params.FallbackChecks {
		fbResult, fbErr := spicedb.CheckPermission(ctx, c.client, fb.ResourceType, fb.ResourceID, fb.Permission, fb.CaveatContext)
		if fbErr != nil {
			continue
		}
		if fbResult.Allowed {
			if c.checkNeedsApproval(ctx, fb.ResourceType, fb.ResourceID, fb.Permission, fb.CaveatContext) {
				return c.requestApproval(toolName, toolInput, "fallback "+fb.ResourceType+":"+fb.ResourceID)
			}
			debuglog.Printf("checker: ALLOW (fallback %s:%s)", fb.ResourceType, fb.ResourceID)
			return ToolCheckResult{Allowed: true}
		}
	}

	reason := result.Reason
	if reason == "" {
		reason = "no permission"
	}
	debuglog.Printf("checker: DENY %s:%s (%s)", params.ResourceType, params.ResourceID, reason)
	return ToolCheckResult{Allowed: false, Reason: reason}
}

// requestApproval asks the user for approval via the approver channel.
// If no approver is set, auto-denies.
func (c *Checker) requestApproval(toolName string, toolInput json.RawMessage, source string) ToolCheckResult {
	if c.approver == nil {
		debuglog.Printf("checker: DENY (needs approval, no approver, %s)", source)
		return ToolCheckResult{Allowed: false, Reason: "requires approval"}
	}

	debuglog.Printf("checker: requesting approval for %s (%s)", toolName, source)
	respCh := make(chan bool, 1)
	c.approver.Requests <- ApprovalRequest{
		ToolName:  toolName,
		ToolInput: toolInput,
		Response:  respCh,
	}

	approved := <-respCh
	if approved {
		debuglog.Printf("checker: ALLOW (user approved, %s)", source)
		return ToolCheckResult{Allowed: true}
	}
	debuglog.Printf("checker: DENY (user denied, %s)", source)
	return ToolCheckResult{Allowed: false, Reason: "denied by user"}
}

func (c *Checker) checkNeedsApproval(ctx context.Context, resourceType, resourceID, permission string, caveatContext map[string]string) bool {
	approvalPerm := permission + "_needs_approval"
	if resourceType == "tool_category" {
		approvalPerm = "needs_approval"
	}
	result, err := spicedb.CheckPermission(ctx, c.client, resourceType, resourceID, approvalPerm, caveatContext)
	if err != nil {
		debuglog.Printf("checker: approval check error for %s:%s#%s: %v", resourceType, resourceID, approvalPerm, err)
		return false
	}
	return result.Allowed
}
