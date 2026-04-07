package sandbox

import (
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/translator"
)

func TestLinuxSandbox_BasicProfile(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	for _, expected := range []string{
		"--unshare-user",
		"--unshare-all",
		"--share-net",
		"--uid\n0",
		"--gid\n0",
		"--new-session",
		"--die-with-parent",
		"--disable-userns",
		"--proc\n/proc",
		"--dev\n/dev",
		"--tmpfs\n/tmp",
		"--tmpfs\n/run",
	} {
		if !strings.Contains(profile, expected) {
			t.Errorf("expected profile to contain %q", expected)
		}
	}
}

func TestLinuxSandbox_SystemPathsReadOnly(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	for _, p := range []string{"/usr", "/etc", "/bin", "/sbin", "/opt", "/lib", "/lib64"} {
		expected := "--ro-bind-try\n" + p + "\n" + p
		if !strings.Contains(profile, expected) {
			t.Errorf("expected ro-bind-try for %s", p)
		}
	}
}

func TestLinuxSandbox_WorkingDirWritable(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{}
	profile := sb.GenerateProfile(ps, "/home/user/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "--bind\n/home/user/project\n/home/user/project") {
		t.Error("expected writable bind for working directory")
	}
	if !strings.Contains(profile, "--chdir\n/home/user/project") {
		t.Error("expected chdir to working directory")
	}
}

func TestLinuxSandbox_BlanketWrite(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_write"},
		},
	}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "--bind\n/\n/") {
		t.Error("expected blanket write to bind / read-write")
	}
}

func TestLinuxSandbox_BlanketRead(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_read"},
		},
	}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "--ro-bind\n/\n/") {
		t.Error("expected blanket read to ro-bind /")
	}
	// Working dir should still be writable.
	if !strings.Contains(profile, "--bind\n/tmp/project\n/tmp/project") {
		t.Error("expected writable bind for working directory even with blanket read")
	}
}

func TestLinuxSandbox_SpecificFilePaths(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "/var/data", Access: "read"},
			{Path: "/opt/output", Access: "write"},
		},
	}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "--ro-bind\n/var/data\n/var/data") {
		t.Error("expected ro-bind for read path /var/data")
	}
	if !strings.Contains(profile, "--bind\n/opt/output\n/opt/output") {
		t.Error("expected bind for write path /opt/output")
	}
}

func TestLinuxSandbox_RelativePathsResolved(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{
			{Path: "subdir", Access: "read"},
		},
	}
	profile := sb.GenerateProfile(ps, "/home/user/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "--ro-bind\n/home/user/project/subdir\n/home/user/project/subdir") {
		t.Error("expected relative path resolved to absolute")
	}
}

func TestLinuxSandbox_BlanketReadWithWritePaths(t *testing.T) {
	sb := &linuxSandbox{}
	ps := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_read"},
		},
		FilePermissions: []translator.FilePermission{
			{Path: "/opt/output", Access: "write"},
		},
	}
	profile := sb.GenerateProfile(ps, "/tmp/project", nil, network.BypassPerms{})

	if !strings.Contains(profile, "--ro-bind\n/\n/") {
		t.Error("expected blanket read")
	}
	if !strings.Contains(profile, "--bind\n/opt/output\n/opt/output") {
		t.Error("expected explicit write path bound writable")
	}
}

func TestLinuxSandbox_Name(t *testing.T) {
	sb := &linuxSandbox{}
	if sb.Name() != "Linux bubblewrap" {
		t.Errorf("unexpected name: %s", sb.Name())
	}
}

func TestLinuxSandbox_SystemPromptSnippet(t *testing.T) {
	sb := &linuxSandbox{}
	snippet := sb.SystemPromptSnippet()
	if !strings.Contains(snippet, "bwrap") {
		t.Error("expected snippet to mention bwrap")
	}
}
