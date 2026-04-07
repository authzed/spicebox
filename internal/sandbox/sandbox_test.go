package sandbox

import (
	"fmt"
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/translator"
)

func TestDarwinSandbox_NilPolicyAllowsAllNetwork(t *testing.T) {
	sb := &darwinSandbox{}
	// Even with no tools, network must be allowed for Anthropic API.
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "(deny default)") {
		t.Error("expected deny default")
	}
	if !strings.Contains(profile, "(allow network*)") {
		t.Error("expected network always allowed for Anthropic API")
	}
}

func TestDarwinSandbox_BlanketWrite_AllowsAllWrites(t *testing.T) {
	sb := &darwinSandbox{}
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_write"},
		},
	}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "(allow file-write*)") {
		t.Error("expected blanket file write")
	}
}

func TestDarwinSandbox_SpecificFilePaths(t *testing.T) {
	sb := &darwinSandbox{}
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/var/data", Access: "read"},
			{Path: "/opt/output", Access: "write"},
		},
	}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, `(subpath "/var/data")`) {
		t.Error("expected /var/data read path")
	}
	if !strings.Contains(profile, `(subpath "/opt/output")`) {
		t.Error("expected /opt/output write path")
	}
}

func TestDarwinSandbox_PseudoTTY(t *testing.T) {
	sb := &darwinSandbox{}
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "(allow pseudo-tty)") {
		t.Error("expected pseudo-tty permission")
	}
	if !strings.Contains(profile, "(allow process-info* (target same-sandbox))") {
		t.Error("expected process-info permission")
	}
	if !strings.Contains(profile, `(literal "/dev/ptmx")`) {
		t.Error("expected /dev/ptmx device node")
	}
}

func TestDarwinSandbox_AncestorLiterals(t *testing.T) {
	sb := &darwinSandbox{}
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, "/Users/testuser/projects/myapp", nil, network.BypassPerms{})

	for _, ancestor := range []string{"/Users", "/Users/testuser", "/Users/testuser/projects"} {
		if !strings.Contains(profile, fmt.Sprintf(`(allow file-read* (literal %q))`, ancestor)) {
			t.Errorf("expected ancestor literal for %s", ancestor)
		}
	}
}

func TestNew_ReturnsDarwinOnDarwin(t *testing.T) {
	sb := New()
	if sb == nil {
		t.Fatal("expected non-nil sandbox on darwin")
	}
	if sb.Name() != "macOS sandbox-exec" {
		t.Errorf("unexpected name: %s", sb.Name())
	}
}

func TestDarwinProfileNetworkRestricted(t *testing.T) {
	sb := &darwinSandbox{}
	ps := &translator.PermissionSet{}
	policy := &network.NetworkPolicy{
		AllowedHosts: []string{"api.anthropic.com", "statsig.anthropic.com"},
		HostReasons:  map[string]string{"api.anthropic.com": "Claude API", "statsig.anthropic.com": "Claude API"},
	}
	profile := sb.GenerateProfile(ps, "/tmp/test", policy, network.BypassPerms{})

	if strings.Contains(profile, "(allow network*)\n") {
		t.Error("profile should NOT contain blanket (allow network*)")
	}
	if !strings.Contains(profile, `(remote ip "localhost:*")`) {
		t.Error("profile should allow localhost")
	}
	if !strings.Contains(profile, "filtering forward proxy") {
		t.Error("profile should mention the filtering proxy")
	}
	// Verify host annotations include hostname and reason
	if !strings.Contains(profile, ";   api.anthropic.com (Claude API)") {
		t.Error("profile should list allowed hosts with reasons")
	}
	if !strings.Contains(profile, ";   statsig.anthropic.com (Claude API)") {
		t.Error("profile should list all allowed hosts")
	}
}

func TestDarwinProfileNetworkBypassed(t *testing.T) {
	sb := &darwinSandbox{}
	ps := &translator.PermissionSet{}
	policy := &network.NetworkPolicy{
		AllowedIPs: []string{"127.0.0.1"},
	}
	bypass := network.BypassPerms{Network: true}
	profile := sb.GenerateProfile(ps, "/tmp/test", policy, bypass)

	if !strings.Contains(profile, "(allow network*)") {
		t.Error("bypassed profile should contain blanket (allow network*)")
	}
}

func TestDarwinProfileFilesystemBypassed(t *testing.T) {
	sb := &darwinSandbox{}
	ps := &translator.PermissionSet{}
	bypass := network.BypassPerms{Filesystem: true}
	profile := sb.GenerateProfile(ps, "/tmp/test", nil, bypass)

	if !strings.Contains(profile, "FILESYSTEM BYPASS") {
		t.Error("bypassed profile should contain filesystem bypass comment")
	}
}

func TestDarwinSandbox_NoWritePerms_DeniesProjectWrites(t *testing.T) {
	sb := &darwinSandbox{}
	// Policy: read all files, bash allowed, but NO write permissions at all.
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_read"},
			{Category: "bash"},
		},
	}
	cwd := "/Users/test/project"
	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	// Should NOT allow writes to the working directory.
	if strings.Contains(profile, fmt.Sprintf("(allow file-write* (subpath %q))", cwd)) {
		t.Error("sandbox should NOT allow writes to CWD when no write permissions are granted")
	}

	// Should still allow writes to .claude/ for settings.
	if !strings.Contains(profile, fmt.Sprintf("(allow file-write* (subpath %q))", cwd+"/.claude")) {
		t.Error("sandbox should allow writes to .claude/ even when no write permissions are granted")
	}

	// Should contain the denial comment.
	if !strings.Contains(profile, "no write permissions granted") {
		t.Error("sandbox should contain comment about denied writes")
	}
}

func TestDarwinSandbox_ScopedWritePerms_OnlyGrantedPaths(t *testing.T) {
	sb := &darwinSandbox{}
	// Policy: write only under src/, read everything.
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_read"},
		},
		FilePermissions: []translator.FilePermission{
			{Path: "/Users/test/project/src", Access: "write"},
		},
	}
	cwd := "/Users/test/project"
	profile := sb.GenerateProfile(ps, cwd, nil, network.BypassPerms{})

	// Should allow writes to the explicitly granted path.
	if !strings.Contains(profile, "(allow file-write* (subpath \"/Users/test/project/src\"))") {
		t.Error("sandbox should allow writes to granted path")
	}

	// Should NOT have a blanket CWD write rule.
	// Count occurrences of the CWD write rule — only .claude/ should match.
	cwdWriteRule := fmt.Sprintf("(allow file-write* (subpath %q))", cwd)
	if strings.Contains(profile, cwdWriteRule) {
		t.Error("sandbox should NOT allow blanket writes to CWD when only specific paths are granted")
	}
}
