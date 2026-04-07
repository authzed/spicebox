// Package sandbox provides OS-level sandboxing for the Claude subprocess.
// It defines an interface so platform-specific implementations (macOS, Linux)
// can be swapped in.
package sandbox

import (
	"os/exec"
	"runtime"

	"github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/translator"
)

// Sandbox wraps a command in an OS-level sandbox derived from a PermissionSet.
type Sandbox interface {
	// GenerateProfile produces a human-readable sandbox profile string
	// from the given permissions and working directory.
	GenerateProfile(ps *translator.PermissionSet, cwd string, netPolicy *network.NetworkPolicy, bypass network.BypassPerms) string

	// WrapCommand modifies the exec.Cmd so that it runs under the sandbox.
	// The profile string (from GenerateProfile) is passed in.
	WrapCommand(cmd *exec.Cmd, profile string) error

	// Name returns a short name for the sandbox type (e.g. "macOS sandbox-exec").
	Name() string

	// SystemPromptSnippet returns the text to append to the agent's system prompt
	// describing the sandbox. Return "" if no snippet should be added.
	SystemPromptSnippet() string
}

// New returns the appropriate Sandbox for the current OS, or nil if
// no sandbox is available on this platform.
func New() Sandbox {
	switch runtime.GOOS {
	case "darwin":
		return &darwinSandbox{}
	case "linux":
		return &linuxSandbox{}
	default:
		return nil
	}
}
