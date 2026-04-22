package hookserver

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	authzed "github.com/authzed/authzed-go/v1"
	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/toolmap"
)

// Handler handles PreToolUse hook requests from Claude Code.
type Handler struct {
	client          *authzed.Client
	cwd             string
	serverNames     []string
	bypassToolCalls bool
	grantHandler    *GrantHandler
	commandFilePath string
}

// NewHandler creates a new hook request handler.
// serverNames are the configured MCP server names, used to resolve
// mismatches between config server names and actual tool name segments.
func NewHandler(client *authzed.Client, cwd string, serverNames []string, grantHandler *GrantHandler, commandFilePath string) *Handler {
	return &Handler{client: client, cwd: cwd, serverNames: serverNames, grantHandler: grantHandler, commandFilePath: commandFilePath}
}

// SetBypassToolCalls configures whether all tool calls should be allowed
// without checking SpiceDB.
func (h *Handler) SetBypassToolCalls(bypass bool) {
	h.bypassToolCalls = bypass
}

// checkNeedsApproval performs a follow-up permission check to determine if a
// granted permission requires user confirmation. Returns true if approval is needed.
func (h *Handler) checkNeedsApproval(ctx context.Context, resourceType, resourceID, permission string, caveatContext map[string]string) bool {
	approvalPerm := permission + "_needs_approval"
	if resourceType == "tool_category" {
		approvalPerm = "needs_approval"
	}
	result, err := spicedb.CheckPermission(ctx, h.client, resourceType, resourceID, approvalPerm, caveatContext)
	if err != nil {
		debuglog.Printf("hookserver: approval check error for %s:%s#%s: %v", resourceType, resourceID, approvalPerm, err)
		return false
	}
	return result.Allowed
}

// ServeHTTP handles POST /check requests.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req HookRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		debuglog.Printf("hookserver: failed to decode request: %v", err)
		respondJSON(w, NewDenyResponse("failed to parse hook request"))
		return
	}

	debuglog.Printf("hookserver: tool=%q input=%s", req.ToolName, string(req.ToolInput))

	if h.bypassToolCalls {
		debuglog.Printf("hookserver: ALLOW (bypass-toolcalls) %s", req.ToolName)
		respondJSON(w, NewAllowResponse())
		return
	}

	// Always allow access to SECUREAGENTS.md in the cwd, but defer to Claude
	// Code's default confirmation prompt (return empty response = no opinion).
	if req.ToolName == "Write" || req.ToolName == "Edit" || req.ToolName == "Read" {
		if targetPath := extractFilePath(req.ToolName, req.ToolInput); targetPath != "" {
			secureAgentsPath := filepath.Join(h.cwd, "SECUREAGENTS.md")
			if filepath.Clean(targetPath) == filepath.Clean(secureAgentsPath) {
				debuglog.Printf("hookserver: SECUREAGENTS.md access (%s) — deferring to user confirmation", req.ToolName)
				respondJSON(w, HookResponse{})
				return
			}
		}
	}

	// Write-protect the command file.
	if h.commandFilePath != "" && (req.ToolName == "Write" || req.ToolName == "Edit") {
		if targetPath := extractFilePath(req.ToolName, req.ToolInput); targetPath != "" {
			if filepath.Clean(targetPath) == filepath.Clean(h.commandFilePath) {
				debuglog.Printf("hookserver: DENY write to command file %s", h.commandFilePath)
				respondJSON(w, NewDenyResponse("cannot modify spicebox-grant command file"))
				return
			}
		}
	}

	// Handle grant-related Bash calls (prepare auto-allow, confirm interception).
	if h.grantHandler != nil && req.ToolName == "Bash" {
		if cmd := extractBashCommand(req.ToolInput); cmd != "" {
			// Auto-allow Bash calls to /grant/prepare (no side effects).
			if isSafeGrantPrepareCmd(cmd) {
				debuglog.Printf("hookserver: ALLOW grant prepare call")
				respondJSON(w, NewAllowResponse())
				return
			}

			// Intercept grant-confirm Bash calls.
			if signedGrant := extractGrantConfirmTokenFromCmd(cmd); signedGrant != "" {
				_, err := verifyGrant(h.grantHandler.SigningKey(), signedGrant, grantMaxAgeSec)
				if err != nil {
					debuglog.Printf("hookserver: DENY grant confirm — bad signature: %v", err)
					respondJSON(w, NewDenyResponse("invalid grant signature: "+err.Error()))
					return
				}
				hash := hashToken(signedGrant)
				if err := h.grantHandler.Pending().Add(hash); err != nil {
					debuglog.Printf("hookserver: DENY grant confirm — pending set full: %v", err)
					respondJSON(w, NewDenyResponse(err.Error()))
					return
				}
				debuglog.Printf("hookserver: grant confirm blessed (hash=%s), deferring to user", hash[:12])
				respondJSON(w, HookResponse{})
				return
			}
		}
	}

	// Allow Claude Code internal/meta tools that don't access files,
	// network, or external systems.
	if isInternalTool(req.ToolName) {
		debuglog.Printf("hookserver: ALLOW internal tool %q", req.ToolName)
		respondJSON(w, NewAllowResponse())
		return
	}

	params, err := toolmap.MapToolCall(req.ToolName, req.ToolInput, h.cwd)
	if err != nil {
		debuglog.Printf("hookserver: failed to parse tool input for %q: %v", req.ToolName, err)
		respondJSON(w, NewDenyResponse("failed to parse tool input: "+err.Error()))
		return
	}

	// For MCP tools, add alternate fallback checks with different server name
	// segments. The config may list "linear" but the actual tool name is
	// "mcp__linear-server__get_issue", or vice versa. We try both directions.
	if strings.HasPrefix(req.ToolName, "mcp__") {
		for _, alt := range alternateToolNames(req.ToolName, h.serverNames) {
			debuglog.Printf("hookserver: adding alternate fallbacks for %q", alt)
			altParams, altErr := toolmap.MapToolCall(alt, req.ToolInput, h.cwd)
			if altErr != nil {
				continue
			}
			// Add the exact-tool check as a fallback.
			params.FallbackChecks = append(params.FallbackChecks, &toolmap.CheckParams{
				ResourceType:  altParams.ResourceType,
				ResourceID:    altParams.ResourceID,
				Permission:    altParams.Permission,
				CaveatContext: altParams.CaveatContext,
			})
			// Add all its fallbacks too (prefix, param-prefix).
			params.FallbackChecks = append(params.FallbackChecks, altParams.FallbackChecks...)
		}
	}

	ctx := context.Background()

	// 1. Check blanket tool category permission. Skip for resource-backed
	// categories so exclusions on the resource check are not bypassed.
	if params.Category != "" && !categoryHasResource(params.Category) {
		result, err := spicedb.CheckPermission(ctx, h.client, "tool_category", params.Category, "use", nil)
		if err != nil {
			debuglog.Printf("hookserver: blanket check error for %q: %v", params.Category, err)
		} else if result.Allowed {
			if h.checkNeedsApproval(ctx, "tool_category", params.Category, "use", nil) {
				debuglog.Printf("hookserver: ALLOW with approval (blanket %q)", params.Category)
				respondJSON(w, HookResponse{})
				return
			}
			debuglog.Printf("hookserver: ALLOW (blanket %q)", params.Category)
			respondJSON(w, NewAllowResponse())
			return
		}
	}

	// 2. Check specific resource permission with caveat context.
	result, err := spicedb.CheckPermission(ctx, h.client, params.ResourceType, params.ResourceID, params.Permission, params.CaveatContext)
	if err != nil {
		debuglog.Printf("hookserver: specific check error: %v", err)
		respondJSON(w, NewDenyResponse("permission check failed: "+err.Error()))
		return
	}

	if result.Allowed {
		// Check if this specific permission requires approval.
		if h.checkNeedsApproval(ctx, params.ResourceType, params.ResourceID, params.Permission, params.CaveatContext) {
			debuglog.Printf("hookserver: ALLOW with approval (specific %s:%s)", params.ResourceType, params.ResourceID)
			respondJSON(w, HookResponse{})
			return
		}
		debuglog.Printf("hookserver: ALLOW (specific %s:%s)", params.ResourceType, params.ResourceID)
		respondJSON(w, NewAllowResponse())
		return
	}
	debuglog.Printf("hookserver: specific check %s:%s → %s", params.ResourceType, params.ResourceID, result.Reason)

	// 3. Try fallback checks (e.g., tool-name prefix, parameter-value prefix).
	for _, fb := range params.FallbackChecks {
		fbResult, fbErr := spicedb.CheckPermission(ctx, h.client, fb.ResourceType, fb.ResourceID, fb.Permission, fb.CaveatContext)
		if fbErr != nil {
			debuglog.Printf("hookserver: fallback %s:%s error: %v", fb.ResourceType, fb.ResourceID, fbErr)
			continue
		}
		if fbResult.Allowed {
			// Check if this fallback permission requires approval.
			if h.checkNeedsApproval(ctx, fb.ResourceType, fb.ResourceID, fb.Permission, fb.CaveatContext) {
				debuglog.Printf("hookserver: ALLOW with approval (fallback %s:%s)", fb.ResourceType, fb.ResourceID)
				respondJSON(w, HookResponse{})
				return
			}
			debuglog.Printf("hookserver: ALLOW (fallback %s:%s)", fb.ResourceType, fb.ResourceID)
			respondJSON(w, NewAllowResponse())
			return
		}
		debuglog.Printf("hookserver: fallback %s:%s → %s", fb.ResourceType, fb.ResourceID, fbResult.Reason)
	}

	reason := "denied: " + req.ToolName
	if result.Reason != "" {
		reason += " (" + result.Reason + ")"
	}
	debuglog.Printf("hookserver: DENY %s", reason)
	respondJSON(w, NewDenyResponse(reason))
}

func respondJSON(w http.ResponseWriter, resp HookResponse) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		debuglog.Printf("hookserver: failed to write response: %v", err)
	}
}

// alternateToolNames returns alternate versions of an MCP tool name where the
// server segment is replaced by a known server name that matches via substring.
// extractFilePath pulls the file path from a Write or Edit tool input.
func extractFilePath(toolName string, toolInput json.RawMessage) string {
	var input map[string]interface{}
	if err := json.Unmarshal(toolInput, &input); err != nil {
		return ""
	}
	key := "file_path"
	if toolName == "NotebookEdit" {
		key = "notebook_path"
	}
	if v, ok := input[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// internalTools are Claude Code meta tools that have no side effects and are
// safe to allow unconditionally. Tools with proper toolmap categories (Skill,
// TaskCreate, ToolSearch, etc.) go through normal permission checks instead.
var internalTools = map[string]bool{
	"EnterPlanMode":   true,
	"ExitPlanMode":    true,
	"AskUserQuestion": true,
}

func isInternalTool(name string) bool {
	return internalTools[name]
}

// extractBashCommand returns the command string from a Bash tool input.
func extractBashCommand(toolInput json.RawMessage) string {
	var input struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(toolInput, &input); err != nil {
		return ""
	}
	return input.Command
}

// extractGrantConfirmTokenFromCmd extracts the signed_grant token from a
// Bash command string, returning "" if the command is not a safe grant
// confirm curl or contains no token.
func extractGrantConfirmTokenFromCmd(cmd string) string {
	if !isSafeGrantConfirmCmd(cmd) {
		return ""
	}

	idx := strings.Index(cmd, `"signed_grant"`)
	if idx == -1 {
		return ""
	}

	rest := cmd[idx+len(`"signed_grant"`):]
	rest = strings.TrimLeft(rest, ": \t")
	if len(rest) == 0 || rest[0] != '"' {
		return ""
	}

	rest = rest[1:]
	endIdx := strings.Index(rest, `"`)
	if endIdx == -1 {
		return ""
	}

	return rest[:endIdx]
}

// safeGrantEndpointRe builds a regex that matches only a curl command to a
// local grant endpoint with no shell metacharacters that could chain commands.
// The command must start with "curl" and target http://127.0.0.1:<port>/<endpoint>.
// Heredoc payloads (<<'PAYLOAD' ... PAYLOAD) are allowed because single-quoted
// heredocs have no shell expansion and the data is passed via --data-binary @-.
func safeGrantEndpointRe(endpoint string) *regexp.Regexp {
	return regexp.MustCompile(
		`(?s)^\s*curl\s+` +
			`[^;|&$` + "`" + `]*` +
			`http://127\.0\.0\.1:\d+` + regexp.QuoteMeta(endpoint) + `\b` +
			`[^;|&$` + "`" + `]*$`,
	)
}

var (
	safeGrantPrepareRe = safeGrantEndpointRe("/grant/prepare")
	safeGrantConfirmRe = safeGrantEndpointRe("/grant/confirm")
)

func isSafeGrantPrepareCmd(cmd string) bool {
	return safeGrantPrepareRe.MatchString(cmd)
}

func isSafeGrantConfirmCmd(cmd string) bool {
	return safeGrantConfirmRe.MatchString(cmd)
}

// categoryHasResource reports whether a blanket category's enforcement is also
// routed through a concrete resource definition (file_resource, bash_resource,
// web_resource, mcp_tool). When true, the hook server must rely on the
// resource-level check so exclusions apply.
func categoryHasResource(cat string) bool {
	switch cat {
	case "file_read", "file_write", "bash", "web_fetch", "mcp":
		return true
	}
	return false
}

func alternateToolNames(toolName string, serverNames []string) []string {
	parts := strings.SplitN(toolName, "__", 3)
	if len(parts) < 3 || parts[0] != "mcp" {
		return nil
	}
	serverPart := parts[1]

	var alternates []string
	for _, known := range serverNames {
		if known == serverPart {
			continue
		}
		if strings.Contains(strings.ToLower(known), strings.ToLower(serverPart)) ||
			strings.Contains(strings.ToLower(serverPart), strings.ToLower(known)) {
			alternates = append(alternates, parts[0]+"__"+known+"__"+parts[2])
		}
	}
	return alternates
}
