package config

import (
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// SpiceboxConfig is the top-level structure of a .spicebox.yaml file.
type SpiceboxConfig struct {
	// Type identifies the agent type. Currently only "claude-agent-sdk" is supported.
	Type string `yaml:"type"`

	// Permissions is the natural-language permission description.
	Permissions string `yaml:"permissions"`

	// Command is the agent command and arguments to run.
	Command []string `yaml:"command"`

	// Upstream is the upstream Anthropic API URL (optional, defaults to https://api.anthropic.com).
	Upstream string `yaml:"upstream,omitempty"`

	// NonInteractive disables interactive prompts when true.
	NonInteractive bool `yaml:"non_interactive,omitempty"`
}

// Load reads and parses a .spicebox.yaml file.
func Load(path string) (*SpiceboxConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg SpiceboxConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if cfg.Type == "" {
		return nil, fmt.Errorf("config missing required field: type")
	}
	if cfg.Type != "claude-agent-sdk" {
		return nil, fmt.Errorf("unsupported agent type: %q (supported: claude-agent-sdk)", cfg.Type)
	}
	if len(cfg.Command) == 0 {
		return nil, fmt.Errorf("config missing required field: command")
	}

	return &cfg, nil
}

// Save writes a SpiceboxConfig to a YAML file.
func Save(path string, cfg *SpiceboxConfig) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	// Add a header comment.
	var out strings.Builder
	out.WriteString("# SpiceBox agent configuration\n")
	out.WriteString("# Run with: spicebox " + path + "\n\n")
	out.Write(data)

	return os.WriteFile(path, []byte(out.String()), 0o644)
}
