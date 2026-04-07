package lifecycle

import (
	"os"
	"os/exec"
)

// ClaudeCmd builds the exec.Cmd for launching Claude Code.
func ClaudeCmd(args ...string) *exec.Cmd {
	cmd := exec.Command("claude", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd
}
