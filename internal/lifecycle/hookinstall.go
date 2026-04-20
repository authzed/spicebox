package lifecycle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// InstallHooksConfig reads an existing Claude Code settings JSON file (or creates one)
// and merges in the SpiceBox PreToolUse HTTP hook configuration. Existing hooks in
// the PreToolUse array are preserved; if a prior SpiceBox entry (matched by hookURL)
// is present, it is replaced in-place to avoid duplicates on repeated installs.
func InstallHooksConfig(path string, hookURL string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}

	var settings map[string]any
	existing, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(existing, &settings); err != nil {
			settings = make(map[string]any)
		}
	} else {
		settings = make(map[string]any)
	}

	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		hooks = make(map[string]any)
	}

	spiceboxBundle := map[string]any{
		"matcher": "*",
		"hooks": []map[string]any{
			{
				"type":    "http",
				"url":     hookURL,
				"timeout": 5000,
			},
		},
	}

	// Merge: keep existing PreToolUse bundles, drop any prior SpiceBox bundle
	// (identified by our hookURL) to prevent duplicates, then append ours last
	// so existing guards run first and SpiceBox gets the final say.
	var existingPreToolUse []any
	switch v := hooks["PreToolUse"].(type) {
	case []any:
		existingPreToolUse = v
	case []map[string]any:
		for _, entry := range v {
			existingPreToolUse = append(existingPreToolUse, entry)
		}
	}

	merged := make([]any, 0, len(existingPreToolUse)+1)
	for _, entry := range existingPreToolUse {
		if bundleContainsHookURL(entry, hookURL) {
			continue
		}
		merged = append(merged, entry)
	}
	merged = append(merged, spiceboxBundle)
	hooks["PreToolUse"] = merged
	settings["hooks"] = hooks

	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}

	return os.WriteFile(path, data, 0o644)
}

// bundleContainsHookURL returns true if the given PreToolUse bundle entry
// contains an HTTP hook matching hookURL.
func bundleContainsHookURL(entry any, hookURL string) bool {
	entryMap, ok := entry.(map[string]any)
	if !ok {
		return false
	}
	innerHooks, ok := entryMap["hooks"].([]any)
	if !ok {
		return false
	}
	for _, h := range innerHooks {
		hMap, ok := h.(map[string]any)
		if !ok {
			continue
		}
		if hMap["url"] == hookURL {
			return true
		}
	}
	return false
}

// UninstallHooksConfig removes the SpiceBox hook entry (identified by hookURL)
// from a Claude Code settings JSON file. Other hooks and settings are preserved.
func UninstallHooksConfig(path string, hookURL string) error {
	existing, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}

	var settings map[string]any
	if err := json.Unmarshal(existing, &settings); err != nil {
		return fmt.Errorf("parse settings: %w", err)
	}

	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		return nil // no hooks key, nothing to uninstall
	}

	preToolUse, ok := hooks["PreToolUse"].([]any)
	if !ok {
		return nil // no PreToolUse key, nothing to uninstall
	}

	var kept []any
	for _, entry := range preToolUse {
		entryMap, ok := entry.(map[string]any)
		if !ok {
			kept = append(kept, entry)
			continue
		}
		innerHooks, ok := entryMap["hooks"].([]any)
		if !ok {
			kept = append(kept, entry)
			continue
		}
		isOurs := false
		for _, h := range innerHooks {
			hMap, ok := h.(map[string]any)
			if !ok {
				continue
			}
			if hMap["url"] == hookURL {
				isOurs = true
				break
			}
		}
		if !isOurs {
			kept = append(kept, entry)
		}
	}

	if len(kept) == 0 {
		delete(hooks, "PreToolUse")
	} else {
		hooks["PreToolUse"] = kept
	}

	if len(hooks) == 0 {
		delete(settings, "hooks")
	}

	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}

	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	return nil
}

// HooksConfigSnippet returns the JSON snippet users should add to their
// Claude Code settings to connect to a SpiceBox hook server.
func HooksConfigSnippet(hookURL string) string {
	return fmt.Sprintf(`{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "http",
            "url": %q,
            "timeout": 5000
          }
        ]
      }
    ]
  }
}`, hookURL)
}
