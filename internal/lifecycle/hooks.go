package lifecycle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const settingsFile = ".claude/settings.local.json"

// HookConfig manages the .claude/settings.local.json file for hook configuration.
type HookConfig struct {
	settingsPath string
	backup       []byte // original contents, if file existed
	hadFile      bool
}

// NewHookConfig creates a HookConfig targeting the given directory.
func NewHookConfig(dir string) *HookConfig {
	return &HookConfig{
		settingsPath: filepath.Join(dir, settingsFile),
	}
}

// Install writes the PreToolUse hook into settings.local.json.
// If the file exists, its contents are backed up for later restoration.
func (h *HookConfig) Install(hookURL string) error {
	// Ensure .claude directory exists.
	if err := os.MkdirAll(filepath.Dir(h.settingsPath), 0o755); err != nil {
		return fmt.Errorf("create .claude dir: %w", err)
	}

	// Back up existing file if present.
	existing, err := os.ReadFile(h.settingsPath)
	if err == nil {
		h.backup = existing
		h.hadFile = true
	}

	// Build or merge settings.
	var settings map[string]any
	if h.hadFile {
		if err := json.Unmarshal(existing, &settings); err != nil {
			settings = make(map[string]any)
		}
	} else {
		settings = make(map[string]any)
	}

	// Set hooks.PreToolUse to use our HTTP hook server.
	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		hooks = make(map[string]any)
	}
	hooks["PreToolUse"] = []map[string]any{
		{
			"matcher": "*",
			"hooks": []map[string]any{
				{
					"type":    "http",
					"url":     hookURL,
					"timeout": 5000,
				},
			},
		},
	}
	settings["hooks"] = hooks

	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}

	if err := os.WriteFile(h.settingsPath, data, 0o644); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}

	return nil
}

// Restore restores the original settings.local.json or removes it if it didn't exist.
func (h *HookConfig) Restore() error {
	if h.hadFile {
		if err := os.WriteFile(h.settingsPath, h.backup, 0o644); err != nil {
			return fmt.Errorf("restore settings: %w", err)
		}
	} else {
		if err := os.Remove(h.settingsPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove settings: %w", err)
		}
	}
	return nil
}
