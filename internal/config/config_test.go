package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	original := &SpiceboxConfig{
		Type:        "claude-agent-sdk",
		Permissions: "full",
		Command:     []string{"node", "agent.js"},
	}

	if err := Save(path, original); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if loaded.Type != original.Type {
		t.Errorf("Type = %q, want %q", loaded.Type, original.Type)
	}
	if loaded.Permissions != original.Permissions {
		t.Errorf("Permissions = %q, want %q", loaded.Permissions, original.Permissions)
	}
	if len(loaded.Command) != len(original.Command) {
		t.Fatalf("Command length = %d, want %d", len(loaded.Command), len(original.Command))
	}
	for i := range original.Command {
		if loaded.Command[i] != original.Command[i] {
			t.Errorf("Command[%d] = %q, want %q", i, loaded.Command[i], original.Command[i])
		}
	}
}

func TestLoadMissingType(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	content := []byte("command:\n  - echo\n  - hello\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing type, got nil")
	}
	if want := "config missing required field: type"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestLoadUnsupportedType(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	content := []byte("type: unknown-agent\ncommand:\n  - echo\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for unsupported type, got nil")
	}
	if want := `unsupported agent type: "unknown-agent" (supported: claude-agent-sdk)`; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestLoadMissingCommand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	content := []byte("type: claude-agent-sdk\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing command, got nil")
	}
	if want := "config missing required field: command"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestLoadNonExistentFile(t *testing.T) {
	_, err := Load("/nonexistent/path/config.yaml")
	if err == nil {
		t.Fatal("expected error for non-existent file, got nil")
	}
}

func TestSaveLoadPreservesAllFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	original := &SpiceboxConfig{
		Type:           "claude-agent-sdk",
		Permissions:    "read-only",
		Command:        []string{"python", "-m", "myagent", "--verbose"},
		Upstream:       "https://custom.api.example.com",
		NonInteractive: true,
	}

	if err := Save(path, original); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if loaded.Type != original.Type {
		t.Errorf("Type = %q, want %q", loaded.Type, original.Type)
	}
	if loaded.Permissions != original.Permissions {
		t.Errorf("Permissions = %q, want %q", loaded.Permissions, original.Permissions)
	}
	if len(loaded.Command) != len(original.Command) {
		t.Fatalf("Command length = %d, want %d", len(loaded.Command), len(original.Command))
	}
	for i := range original.Command {
		if loaded.Command[i] != original.Command[i] {
			t.Errorf("Command[%d] = %q, want %q", i, loaded.Command[i], original.Command[i])
		}
	}
	if loaded.Upstream != original.Upstream {
		t.Errorf("Upstream = %q, want %q", loaded.Upstream, original.Upstream)
	}
	if loaded.NonInteractive != original.NonInteractive {
		t.Errorf("NonInteractive = %v, want %v", loaded.NonInteractive, original.NonInteractive)
	}
}
