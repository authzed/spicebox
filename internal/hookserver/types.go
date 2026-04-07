package hookserver

import "encoding/json"

// HookRequest is the JSON body sent by Claude Code for PreToolUse hooks.
type HookRequest struct {
	SessionID string          `json:"session_id"`
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
}

// HookResponse is the JSON response returned to Claude Code.
type HookResponse struct {
	HookSpecificOutput *HookSpecificOutput `json:"hookSpecificOutput,omitempty"`
}

// HookSpecificOutput contains the hook event details.
type HookSpecificOutput struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

// PermissionDecision constants.
const (
	DecisionAllow = "allow"
	DecisionDeny  = "deny"
)

// NewAllowResponse creates an allow response.
func NewAllowResponse() HookResponse {
	return HookResponse{
		HookSpecificOutput: &HookSpecificOutput{
			HookEventName:      "PreToolUse",
			PermissionDecision: DecisionAllow,
		},
	}
}

// NewDenyResponse creates a deny response with a reason.
func NewDenyResponse(reason string) HookResponse {
	return HookResponse{
		HookSpecificOutput: &HookSpecificOutput{
			HookEventName:            "PreToolUse",
			PermissionDecision:       DecisionDeny,
			PermissionDecisionReason: reason,
		},
	}
}
