package lifecycle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCommandFile(t *testing.T) {
	dir := t.TempDir()
	port := 12345
	token := "abc123"

	err := InstallCommandFile(dir, port, token)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, ".claude", "commands", "spicebox-grant.md")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("command file not created: %v", err)
	}

	s := string(content)
	if !strings.Contains(s, "name: spicebox-grant") {
		t.Error("missing name frontmatter")
	}
	if !strings.Contains(s, "12345") {
		t.Error("port not interpolated")
	}
	if !strings.Contains(s, "abc123") {
		t.Error("token not interpolated")
	}
	if !strings.Contains(s, "/grant/prepare") {
		t.Error("missing prepare endpoint reference")
	}
	if !strings.Contains(s, "/grant/confirm") {
		t.Error("missing confirm endpoint reference")
	}
}

func TestUninstallCommandFile(t *testing.T) {
	dir := t.TempDir()
	InstallCommandFile(dir, 12345, "token")

	path := filepath.Join(dir, ".claude", "commands", "spicebox-grant.md")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatal("setup: file should exist before uninstall")
	}

	UninstallCommandFile(dir)

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("file should be removed after uninstall")
	}
}

func TestUninstallCommandFile_NoFile(t *testing.T) {
	dir := t.TempDir()
	UninstallCommandFile(dir) // Should not panic
}
