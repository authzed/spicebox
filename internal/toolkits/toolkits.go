package toolkits

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed builtins/*.md
var builtinFS embed.FS

// Toolkit represents a CLI tool knowledge document.
type Toolkit struct {
	Name        string   `yaml:"name"`
	Triggers    []string `yaml:"triggers"`
	Description string   `yaml:"description"`
	Body        string   `yaml:"-"` // markdown content, frontmatter stripped
	Source      string   `yaml:"-"` // "builtin" or "user"
}

// ParseToolkit parses a markdown file with YAML frontmatter into a Toolkit.
func ParseToolkit(content string) (*Toolkit, error) {
	content = strings.TrimSpace(content)
	if !strings.HasPrefix(content, "---") {
		return nil, fmt.Errorf("missing YAML frontmatter (must start with ---)")
	}

	// Split on second "---"
	rest := content[3:]
	frontmatterRaw, bodyRaw, found := strings.Cut(rest, "\n---")
	if !found {
		return nil, fmt.Errorf("missing closing --- for frontmatter")
	}

	frontmatter := strings.TrimSpace(frontmatterRaw)
	body := strings.TrimSpace(bodyRaw)

	var tk Toolkit
	if err := yaml.Unmarshal([]byte(frontmatter), &tk); err != nil {
		return nil, fmt.Errorf("parse frontmatter: %w", err)
	}
	if tk.Name == "" {
		return nil, fmt.Errorf("toolkit missing required 'name' field")
	}

	tk.Body = body
	return &tk, nil
}

// LoadBuiltins loads all built-in toolkit definitions from the embedded filesystem.
func LoadBuiltins() ([]*Toolkit, error) {
	var result []*Toolkit
	entries, err := fs.ReadDir(builtinFS, "builtins")
	if err != nil {
		return nil, fmt.Errorf("read builtins dir: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		data, err := fs.ReadFile(builtinFS, "builtins/"+entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		tk, err := ParseToolkit(string(data))
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", entry.Name(), err)
		}
		tk.Source = "builtin"
		result = append(result, tk)
	}
	return result, nil
}

// LoadUserToolkits loads toolkit definitions from a user directory.
// Returns an empty slice (not an error) if the directory doesn't exist.
func LoadUserToolkits(dir string) ([]*Toolkit, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read user toolkits dir: %w", err)
	}
	var result []*Toolkit
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		tk, err := ParseToolkit(string(data))
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", entry.Name(), err)
		}
		tk.Source = "user"
		result = append(result, tk)
	}
	return result, nil
}

// UserToolkitsDir returns the default user toolkits directory.
func UserToolkitsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".spicebox", "toolkits")
}

// LoadAll loads built-in and user-defined toolkits, with user overrides.
// User toolkits with the same name as a builtin replace the builtin.
func LoadAll(userDir string) ([]*Toolkit, error) {
	builtins, err := LoadBuiltins()
	if err != nil {
		return nil, err
	}
	users, err := LoadUserToolkits(userDir)
	if err != nil {
		return nil, err
	}

	// Index user toolkits by name for override lookup.
	userByName := make(map[string]*Toolkit)
	for _, tk := range users {
		userByName[tk.Name] = tk
	}

	// Start with builtins, replacing any that have user overrides.
	var result []*Toolkit
	seen := make(map[string]bool)
	for _, tk := range builtins {
		if override, ok := userByName[tk.Name]; ok {
			result = append(result, override)
		} else {
			result = append(result, tk)
		}
		seen[tk.Name] = true
	}
	// Add user toolkits that don't override builtins.
	for _, tk := range users {
		if !seen[tk.Name] {
			result = append(result, tk)
		}
	}
	return result, nil
}
