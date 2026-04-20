package lifecycle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallHooksConfig_CreatesNewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("InstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	assertHookURL(t, got, hookURL)
}

func TestInstallHooksConfig_CreatesParentDirs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".claude", "settings.local.json")

	if err := InstallHooksConfig(path, "http://localhost:9090/check"); err != nil {
		t.Fatalf("InstallHooksConfig: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not created: %v", err)
	}
}

func TestInstallHooksConfig_MergesWithExistingSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	// Write existing settings with other keys.
	existing := map[string]any{
		"permissions": map[string]any{"allow": []string{"Read"}},
		"customKey":   "customValue",
	}
	writeJSON(t, path, existing)

	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("InstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	assertHookURL(t, got, hookURL)

	// Verify existing keys are preserved.
	if got["customKey"] != "customValue" {
		t.Errorf("customKey = %v, want %q", got["customKey"], "customValue")
	}
	if got["permissions"] == nil {
		t.Error("existing permissions key was lost")
	}
}

func TestInstallHooksConfig_PreservesExistingPreToolUseBundles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	// Write existing config with a Fort-style guard hook. This is the
	// regression case: previously InstallHooksConfig would clobber this.
	existing := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []map[string]any{
				{"matcher": "Bash", "hooks": []map[string]any{
					{"type": "command", "command": "/path/to/guard.sh", "timeout": 5000},
				}},
			},
		},
	}
	writeJSON(t, path, existing)

	newURL := "http://localhost:9999/check"
	if err := InstallHooksConfig(path, newURL); err != nil {
		t.Fatalf("InstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	assertHookURL(t, got, newURL)

	// Existing guard must still be present.
	hooks := got["hooks"].(map[string]any)
	preToolUse := hooks["PreToolUse"].([]any)
	if len(preToolUse) != 2 {
		t.Fatalf("PreToolUse has %d entries, want 2 (existing guard + spicebox)", len(preToolUse))
	}

	// The first entry should be the preserved guard.
	guard := preToolUse[0].(map[string]any)
	if guard["matcher"] != "Bash" {
		t.Errorf("first entry matcher = %v, want %q (existing guard should come first)", guard["matcher"], "Bash")
	}
	guardHooks := guard["hooks"].([]any)
	guardHook := guardHooks[0].(map[string]any)
	if guardHook["command"] != "/path/to/guard.sh" {
		t.Errorf("existing guard command = %v, want %q", guardHook["command"], "/path/to/guard.sh")
	}
}

func TestInstallHooksConfig_DedupesOnReinstall(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	// Install twice.
	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("first InstallHooksConfig: %v", err)
	}
	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("second InstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	hooks := got["hooks"].(map[string]any)
	preToolUse := hooks["PreToolUse"].([]any)
	if len(preToolUse) != 1 {
		t.Errorf("PreToolUse has %d entries after reinstall, want 1 (dedup)", len(preToolUse))
	}
}

func TestInstallHooksConfig_ReinstallPreservesOtherBundles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	// First install with an existing guard.
	existing := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []map[string]any{
				{"matcher": "Bash", "hooks": []map[string]any{
					{"type": "command", "command": "/path/to/guard.sh"},
				}},
			},
		},
	}
	writeJSON(t, path, existing)
	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("first InstallHooksConfig: %v", err)
	}

	// Reinstall (simulates SpiceBox restart).
	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("second InstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	hooks := got["hooks"].(map[string]any)
	preToolUse := hooks["PreToolUse"].([]any)
	if len(preToolUse) != 2 {
		t.Fatalf("PreToolUse has %d entries after reinstall, want 2 (guard + single spicebox)", len(preToolUse))
	}
	guard := preToolUse[0].(map[string]any)
	if guard["matcher"] != "Bash" {
		t.Errorf("guard lost after reinstall, got first matcher = %v", guard["matcher"])
	}
}

func TestInstallHooksConfig_InvalidExistingJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	// Write invalid JSON.
	_ = os.WriteFile(path, []byte("{not valid json"), 0o644)

	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("InstallHooksConfig: %v", err)
	}

	// Should have created valid config despite invalid original.
	got := readJSON(t, path)
	assertHookURL(t, got, hookURL)
}

func TestUninstallHooksConfig_RemovesOurHook(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	// Install first.
	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("InstallHooksConfig: %v", err)
	}

	if err := UninstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("UninstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)

	// hooks key should be removed entirely since it's now empty.
	if got["hooks"] != nil {
		t.Errorf("hooks key should be removed, got %v", got["hooks"])
	}
}

func TestUninstallHooksConfig_PreservesOtherHooks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	// Write config with two PreToolUse entries: ours and another.
	existing := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": "Bash",
					"hooks": []any{
						map[string]any{"type": "command", "command": "echo check-bash"},
					},
				},
				map[string]any{
					"matcher": "*",
					"hooks": []any{
						map[string]any{"type": "http", "url": "http://localhost:9090/check"},
					},
				},
			},
		},
	}
	writeJSON(t, path, existing)

	if err := UninstallHooksConfig(path, "http://localhost:9090/check"); err != nil {
		t.Fatalf("UninstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	hooks, ok := got["hooks"].(map[string]any)
	if !ok {
		t.Fatal("hooks key missing after uninstall")
	}

	preToolUse, ok := hooks["PreToolUse"].([]any)
	if !ok {
		t.Fatal("PreToolUse key missing after uninstall")
	}

	if len(preToolUse) != 1 {
		t.Fatalf("PreToolUse has %d entries, want 1", len(preToolUse))
	}

	// The remaining entry should be the Bash command hook.
	entry := preToolUse[0].(map[string]any)
	if entry["matcher"] != "Bash" {
		t.Errorf("remaining entry matcher = %v, want %q", entry["matcher"], "Bash")
	}
}

func TestUninstallHooksConfig_PreservesOtherSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	existing := map[string]any{
		"customKey": "preserved",
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": "*",
					"hooks": []any{
						map[string]any{"type": "http", "url": hookURL},
					},
				},
			},
		},
	}
	writeJSON(t, path, existing)

	if err := UninstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("UninstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	if got["customKey"] != "preserved" {
		t.Errorf("customKey = %v, want %q", got["customKey"], "preserved")
	}
}

func TestUninstallHooksConfig_ErrorOnMissingFile(t *testing.T) {
	err := UninstallHooksConfig("/nonexistent/path/settings.json", "http://localhost:9090/check")
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestUninstallHooksConfig_ErrorOnInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{bad json"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	err := UninstallHooksConfig(path, "http://localhost:9090/check")
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}

	// File should be untouched.
	data, _ := os.ReadFile(path)
	if string(data) != "{bad json" {
		t.Errorf("file was modified, got %q", string(data))
	}
}

func TestUninstallHooksConfig_NoopWhenNoHooksKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	writeJSON(t, path, map[string]any{"customKey": "value"})

	if err := UninstallHooksConfig(path, "http://localhost:9090/check"); err != nil {
		t.Fatalf("UninstallHooksConfig: %v", err)
	}

	got := readJSON(t, path)
	if got["customKey"] != "value" {
		t.Errorf("customKey = %v, want %q", got["customKey"], "value")
	}
}

func TestHooksConfigSnippet(t *testing.T) {
	snippet := HooksConfigSnippet("http://localhost:9090/check")

	var parsed map[string]any
	if err := json.Unmarshal([]byte(snippet), &parsed); err != nil {
		t.Fatalf("snippet is not valid JSON: %v", err)
	}

	assertHookURL(t, parsed, "http://localhost:9090/check")
}

func TestInstallUninstallRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	hookURL := "http://localhost:9090/check"

	// Start with some existing settings.
	original := map[string]any{"apiKey": "secret123"}
	writeJSON(t, path, original)

	// Install hooks.
	if err := InstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("InstallHooksConfig: %v", err)
	}

	// Verify hooks are present.
	mid := readJSON(t, path)
	assertHookURL(t, mid, hookURL)
	if mid["apiKey"] != "secret123" {
		t.Error("apiKey lost after install")
	}

	// Uninstall hooks.
	if err := UninstallHooksConfig(path, hookURL); err != nil {
		t.Fatalf("UninstallHooksConfig: %v", err)
	}

	// Verify hooks are gone but other settings remain.
	final := readJSON(t, path)
	if final["hooks"] != nil {
		t.Errorf("hooks key should be removed after uninstall, got %v", final["hooks"])
	}
	if final["apiKey"] != "secret123" {
		t.Error("apiKey lost after uninstall")
	}
}

// --- helpers ---

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("Unmarshal: %v\ncontents: %s", err, string(data))
	}
	return m
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

// assertHookURL verifies the parsed settings JSON contains a PreToolUse HTTP
// hook pointing at the expected URL. The SpiceBox bundle may now be any entry
// in the array (merge semantics), so scan for a matching URL rather than
// assuming index 0.
func assertHookURL(t *testing.T, settings map[string]any, wantURL string) {
	t.Helper()

	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		t.Fatalf("missing hooks key in %v", settings)
	}

	preToolUse, ok := hooks["PreToolUse"].([]any)
	if !ok {
		t.Fatalf("missing PreToolUse key in hooks")
	}

	if len(preToolUse) == 0 {
		t.Fatal("PreToolUse is empty")
	}

	for _, entry := range preToolUse {
		entryMap, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if entryMap["matcher"] != "*" {
			continue
		}
		innerHooks, ok := entryMap["hooks"].([]any)
		if !ok || len(innerHooks) == 0 {
			continue
		}
		for _, h := range innerHooks {
			hook, ok := h.(map[string]any)
			if !ok {
				continue
			}
			if hook["type"] == "http" && hook["url"] == wantURL {
				if hook["timeout"] != float64(5000) {
					t.Errorf("hook timeout = %v, want %v", hook["timeout"], 5000)
				}
				return // found — all good
			}
		}
	}

	t.Fatalf("no HTTP hook with url=%q found in PreToolUse: %v", wantURL, preToolUse)
}
