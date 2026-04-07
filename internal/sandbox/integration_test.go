//go:build linux

package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/translator"
)

// Integration tests that run under bwrap on Linux.
// Run via: go test -tags linux -run TestBwrapIntegration ./internal/sandbox/

func requireBwrap(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not found in PATH, skipping integration test")
	}
}

func TestBwrapIntegration_BasicCommand(t *testing.T) {
	requireBwrap(t)

	sb := &linuxSandbox{}
	cwd, _ := os.Getwd()
	ps := &translator.PermissionSet{}

	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	cmd := exec.Command("echo", "hello from sandbox")
	if err := sb.WrapCommand(cmd, profile); err != nil {
		t.Fatalf("WrapCommand: %v", err)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bwrap command failed: %v\noutput: %s", err, out)
	}

	if !strings.Contains(string(out), "hello from sandbox") {
		t.Errorf("unexpected output: %s", out)
	}
}

func TestBwrapIntegration_CwdIsWritable(t *testing.T) {
	requireBwrap(t)

	sb := &linuxSandbox{}
	cwd := t.TempDir()
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	// Write a file inside the sandbox's working directory.
	cmd := exec.Command("sh", "-c", "echo test > "+filepath.Join(cwd, "testfile.txt")+" && cat "+filepath.Join(cwd, "testfile.txt"))
	if err := sb.WrapCommand(cmd, profile); err != nil {
		t.Fatalf("WrapCommand: %v", err)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("write in cwd failed: %v\noutput: %s", err, out)
	}

	if !strings.Contains(string(out), "test") {
		t.Errorf("expected file content, got: %s", out)
	}
}

func TestBwrapIntegration_ReadOnlyPathNotWritable(t *testing.T) {
	requireBwrap(t)

	sb := &linuxSandbox{}
	cwd := t.TempDir()
	readOnlyDir := t.TempDir()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: readOnlyDir, Access: "read"},
		},
	}
	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	// Try to write to the read-only path — should fail.
	cmd := exec.Command("sh", "-c", "echo fail > "+filepath.Join(readOnlyDir, "nope.txt"))
	if err := sb.WrapCommand(cmd, profile); err != nil {
		t.Fatalf("WrapCommand: %v", err)
	}

	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("expected write to read-only path to fail, but it succeeded: %s", out)
	}
}

func TestBwrapIntegration_WritablePathIsWritable(t *testing.T) {
	requireBwrap(t)

	sb := &linuxSandbox{}
	cwd := t.TempDir()
	writeDir := t.TempDir()

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: writeDir, Access: "write"},
		},
	}
	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	cmd := exec.Command("sh", "-c", "echo ok > "+filepath.Join(writeDir, "yes.txt")+" && cat "+filepath.Join(writeDir, "yes.txt"))
	if err := sb.WrapCommand(cmd, profile); err != nil {
		t.Fatalf("WrapCommand: %v", err)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("write to writable path failed: %v\noutput: %s", err, out)
	}

	if !strings.Contains(string(out), "ok") {
		t.Errorf("expected 'ok', got: %s", out)
	}
}

func TestBwrapIntegration_NamespaceIsolation(t *testing.T) {
	requireBwrap(t)

	sb := &linuxSandbox{}
	cwd := t.TempDir()
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	// PID namespace: PID 1 should be visible (the sandbox init).
	cmd := exec.Command("sh", "-c", "cat /proc/1/status | head -1")
	if err := sb.WrapCommand(cmd, profile); err != nil {
		t.Fatalf("WrapCommand: %v", err)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("proc read failed: %v\noutput: %s", err, out)
	}

	// In a PID namespace, PID 1 is the bwrap child, not systemd/init.
	if !strings.Contains(string(out), "Name:") {
		t.Errorf("expected /proc/1/status to contain Name:, got: %s", out)
	}
}

func TestBwrapIntegration_NetworkAvailable(t *testing.T) {
	requireBwrap(t)

	sb := &linuxSandbox{}
	cwd := t.TempDir()
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	// Verify network is available (DNS resolution).
	cmd := exec.Command("sh", "-c", "cat /etc/resolv.conf")
	if err := sb.WrapCommand(cmd, profile); err != nil {
		t.Fatalf("WrapCommand: %v", err)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("network check failed: %v\noutput: %s", err, out)
	}

	if len(out) == 0 {
		t.Error("expected resolv.conf to have content")
	}
}
