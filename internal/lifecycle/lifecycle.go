package lifecycle

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	authzed "github.com/authzed/authzed-go/v1"
	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/hookserver"
	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/translator"
)

// StepFunc is called with progress updates during startup.
type StepFunc func(step string)

// Orchestrator manages the full lifecycle of a SpiceBox session.
type Orchestrator struct {
	cwd              string
	spiceServer      *spicedb.Server
	hookServer       *hookserver.Server
	hookConfig       *HookConfig
	cleaned          int32
	sessionToken     string
	signingKey       []byte
	initialPerms     *translator.PermissionSet // stored for sandbox compatibility checks
	sandboxActive    bool
	mcpInfo          *translator.MCPInfo      // MCP server context for grant translations
}

// NewOrchestrator creates a new Orchestrator for the given working directory.
func NewOrchestrator(cwd string) *Orchestrator {
	return &Orchestrator{
		cwd:        cwd,
		hookConfig: NewHookConfig(cwd),
	}
}

// GenerateGrantTokens creates random session token and signing key for the grant flow.
func (o *Orchestrator) GenerateGrantTokens() error {
	token := make([]byte, 32)
	if _, err := cryptorand.Read(token); err != nil {
		return fmt.Errorf("generate session token: %w", err)
	}
	o.sessionToken = hex.EncodeToString(token)

	key := make([]byte, 32)
	if _, err := cryptorand.Read(key); err != nil {
		return fmt.Errorf("generate signing key: %w", err)
	}
	o.signingKey = key
	return nil
}

// randomHexPrefix returns a short random hex string for use as a relationship prefix.
func randomHexPrefix() string {
	b := make([]byte, 4)
	cryptorand.Read(b)
	return hex.EncodeToString(b)
}

// StartSpiceDB launches the embedded SpiceDB server and writes the schema.
func (o *Orchestrator) StartSpiceDB(ctx context.Context, onStep StepFunc) (*authzed.Client, error) {
	onStep("Starting SpiceDB...")
	srv, err := spicedb.StartServer(ctx)
	if err != nil {
		return nil, fmt.Errorf("start spicedb: %w", err)
	}
	o.spiceServer = srv
	onStep("SpiceDB ready")
	return srv.Client, nil
}

// WritePermissions translates a PermissionSet and writes relationships to SpiceDB.
func (o *Orchestrator) WritePermissions(ctx context.Context, client *authzed.Client, ps *translator.PermissionSet, onStep StepFunc) error {
	o.initialPerms = ps
	onStep("Writing permissions to SpiceDB...")

	// Log the full PermissionSet as JSON for debugging.
	if psJSON, err := json.MarshalIndent(ps, "  ", "  "); err == nil {
		debuglog.Printf("WritePermissions: PermissionSet:\n  %s", string(psJSON))
	}

	rels := translator.PermissionSetToRelationships(ps)
	debuglog.Printf("WritePermissions: converted to %d relationships", len(rels))
	if err := spicedb.WriteRelationships(ctx, client, rels); err != nil {
		return fmt.Errorf("write relationships: %w", err)
	}
	onStep(fmt.Sprintf("Wrote %d relationships", len(rels)))
	return nil
}

// StartHookServer launches the HTTP hook server.
// serverNames are the configured MCP server names, passed to the handler for
// server-name mismatch resolution at check time.
func (o *Orchestrator) StartHookServer(client *authzed.Client, serverNames []string, onStep StepFunc) (int, error) {
	onStep("Starting hook server...")

	var opts []hookserver.ServerOption
	if o.signingKey != nil {
		translateFn := func(ctx context.Context, prompt string) (*translator.TranslateResult, error) {
			if o.mcpInfo != nil {
				return translator.Translate(ctx, prompt, o.cwd, o.mcpInfo, nil)
			}
			return translator.TranslateSimple(ctx, prompt, o.cwd, nil)
		}
		writeRelsFn := func(ctx context.Context, ps *translator.PermissionSet) error {
			prefix := fmt.Sprintf("g-%s", randomHexPrefix())
			rels := translator.PermissionSetToRelationshipsWithPrefix(ps, prefix)
			return spicedb.WriteRelationships(ctx, client, rels)
		}
		var sandboxCheckFn hookserver.SandboxCheckFn
		if o.sandboxActive && o.initialPerms != nil {
			sandboxCheckFn = buildSandboxCheckFn(o.cwd, o.initialPerms)
		}
		var exclusionCheckFn hookserver.ExclusionCheckFn
		if o.initialPerms != nil {
			exclusionCheckFn = buildExclusionCheckFn(o.initialPerms)
		}
		opts = append(opts, hookserver.WithGrant(o.sessionToken, o.signingKey, translateFn, writeRelsFn, sandboxCheckFn, exclusionCheckFn))
	}

	srv, err := hookserver.Start(client, o.cwd, serverNames, opts...)
	if err != nil {
		return 0, fmt.Errorf("start hook server: %w", err)
	}
	o.hookServer = srv
	onStep(fmt.Sprintf("Hook server listening on port %d", srv.Port))
	return srv.Port, nil
}

// InstallHooks writes the Claude Code hook configuration.
func (o *Orchestrator) InstallHooks(port int, onStep StepFunc) error {
	onStep("Configuring Claude Code hooks...")
	hookURL := fmt.Sprintf("http://localhost:%d/check", port)
	if err := o.hookConfig.Install(hookURL); err != nil {
		return fmt.Errorf("install hooks: %w", err)
	}

	if o.sessionToken != "" {
		onStep("Installing /spicebox-grant command...")
		if err := InstallCommandFile(o.cwd, port, o.sessionToken); err != nil {
			return fmt.Errorf("install command file: %w", err)
		}
	}

	onStep("Hooks configured")
	return nil
}

// Cleanup tears down all resources. Safe to call multiple times.
func (o *Orchestrator) Cleanup() {
	if !atomic.CompareAndSwapInt32(&o.cleaned, 0, 1) {
		return
	}

	// Remove command file.
	UninstallCommandFile(o.cwd)

	// Restore hook config.
	if o.hookConfig != nil {
		if err := o.hookConfig.Restore(); err != nil {
			debuglog.Printf("cleanup: failed to restore hook config: %v", err)
		}
	}

	// Stop hook server.
	if o.hookServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := o.hookServer.Stop(ctx); err != nil {
			debuglog.Printf("cleanup: failed to stop hook server: %v", err)
		}
	}

	// Stop SpiceDB.
	if o.spiceServer != nil {
		o.spiceServer.Stop()
	}
}

// HookServerPort returns the port the hook server is listening on, or 0 if not started.
func (o *Orchestrator) HookServerPort() int {
	if o.hookServer != nil {
		return o.hookServer.Port
	}
	return 0
}

// SetMCPInfo stores the MCP server info for use by the grant flow's translator.
func (o *Orchestrator) SetMCPInfo(info *translator.MCPInfo) {
	o.mcpInfo = info
}

// SetSandboxActive marks that an OS-level sandbox is in effect.
// This enables sandbox compatibility warnings in /spicebox-grant.
func (o *Orchestrator) SetSandboxActive() {
	o.sandboxActive = true
}

// buildSandboxCheckFn creates a function that checks whether a new PermissionSet
// would be blocked by the OS sandbox profile derived from the initial permissions.
// The sandbox profile is generated once at startup and cannot be changed.
func buildSandboxCheckFn(cwd string, initialPerms *translator.PermissionSet) hookserver.SandboxCheckFn {
	// Determine what the sandbox allows.
	hasBlanketRead := hasBlanketCategory(initialPerms, "file_read")
	hasBlanketWrite := hasBlanketCategory(initialPerms, "file_write")

	// Collect explicitly allowed paths from the initial permissions.
	allowedReadPaths := make(map[string]bool)
	allowedWritePaths := make(map[string]bool)
	for _, fp := range initialPerms.FilePermissions {
		path := fp.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		allowedReadPaths[path] = true
		if fp.Access == "write" {
			allowedWritePaths[path] = true
		}
	}

	return func(ps *translator.PermissionSet) []string {
		var warnings []string

		for _, fp := range ps.FilePermissions {
			path := fp.Path
			if !filepath.IsAbs(path) {
				path = filepath.Join(cwd, path)
			}

			// Check if the path is under CWD (always allowed by sandbox).
			if isSubpath(path, cwd) {
				continue
			}

			// Check read access.
			if hasBlanketRead || hasBlanketWrite {
				// Blanket read is in sandbox — all reads allowed.
			} else if !isUnderAnyPath(path, allowedReadPaths) {
				warnings = append(warnings, fmt.Sprintf(
					"read access to %q will be blocked by the OS sandbox (path was not in the original permissions; restart SpiceBox to include it)", fp.Path))
				continue
			}

			// Check write access.
			if fp.Access == "write" {
				if hasBlanketWrite {
					// Blanket write is in sandbox — all writes allowed.
				} else if !isUnderAnyPath(path, allowedWritePaths) {
					warnings = append(warnings, fmt.Sprintf(
						"write access to %q will be blocked by the OS sandbox (path was not in the original permissions; restart SpiceBox to include it)", fp.Path))
				}
			}
		}

		return warnings
	}
}

// buildExclusionCheckFn creates a function that checks whether a grant's
// PermissionSet would conflict with the session's exclusion rules.
func buildExclusionCheckFn(initialPerms *translator.PermissionSet) hookserver.ExclusionCheckFn {
	return func(ps *translator.PermissionSet) []string {
		return translator.CheckExclusionConflicts(initialPerms, ps)
	}
}

func hasBlanketCategory(ps *translator.PermissionSet, category string) bool {
	for _, bp := range ps.BlanketPermissions {
		if bp.Category == category {
			return true
		}
	}
	return false
}

// isSubpath checks if child is under parent.
func isSubpath(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return !strings.HasPrefix(rel, "..")
}

// isUnderAnyPath checks if path is under any of the allowed paths.
func isUnderAnyPath(path string, allowed map[string]bool) bool {
	for p := range allowed {
		if isSubpath(path, p) {
			return true
		}
	}
	return false
}
