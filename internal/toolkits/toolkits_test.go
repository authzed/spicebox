package toolkits

import (
	"os"
	"testing"
)

func TestParseToolkit(t *testing.T) {
	input := `---
name: kubectl
triggers:
  - kubectl
  - kubernetes
  - k8s
description: Kubernetes CLI for cluster management
---

## Prerequisites

All kubectl operations require read access to ~/.kube/config.
`
	tk, err := ParseToolkit(input)
	if err != nil {
		t.Fatalf("ParseToolkit: %v", err)
	}
	if tk.Name != "kubectl" {
		t.Errorf("Name = %q, want %q", tk.Name, "kubectl")
	}
	if len(tk.Triggers) != 3 || tk.Triggers[0] != "kubectl" || tk.Triggers[1] != "kubernetes" || tk.Triggers[2] != "k8s" {
		t.Errorf("Triggers = %v, want [kubectl kubernetes k8s]", tk.Triggers)
	}
	if tk.Description != "Kubernetes CLI for cluster management" {
		t.Errorf("Description = %q", tk.Description)
	}
	if tk.Body == "" || tk.Body[0:3] != "## " {
		t.Errorf("Body should start with markdown content, got %q", tk.Body[:20])
	}
}

func TestParseToolkit_NoFrontmatter(t *testing.T) {
	_, err := ParseToolkit("just some markdown")
	if err == nil {
		t.Fatal("expected error for missing frontmatter")
	}
}

func TestParseToolkit_MissingName(t *testing.T) {
	input := `---
description: no name field
triggers:
  - foo
---

body
`
	_, err := ParseToolkit(input)
	if err == nil {
		t.Fatal("expected error for missing name")
	}
}

func TestBuiltinsAreValid(t *testing.T) {
	loaded, err := LoadBuiltins()
	if err != nil {
		t.Fatalf("LoadBuiltins: %v", err)
	}
	if len(loaded) != 3 {
		t.Fatalf("expected 3 builtins, got %d", len(loaded))
	}
	names := map[string]bool{}
	for _, tk := range loaded {
		if tk.Name == "" {
			t.Error("builtin has empty name")
		}
		if len(tk.Triggers) == 0 {
			t.Errorf("builtin %q has no triggers", tk.Name)
		}
		if tk.Body == "" {
			t.Errorf("builtin %q has empty body", tk.Name)
		}
		if tk.Source != "builtin" {
			t.Errorf("builtin %q has source %q, want %q", tk.Name, tk.Source, "builtin")
		}
		names[tk.Name] = true
	}
	for _, expected := range []string{"kubectl", "docker", "git"} {
		if !names[expected] {
			t.Errorf("missing builtin %q", expected)
		}
	}
}

func TestLoadUserToolkits(t *testing.T) {
	dir := t.TempDir()
	content := `---
name: myctl
triggers:
  - myctl
description: My custom tool
---

Body here.
`
	if err := os.WriteFile(dir+"/myctl.md", []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	// Also write a non-md file that should be ignored.
	if err := os.WriteFile(dir+"/notes.txt", []byte("ignore me"), 0644); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadUserToolkits(dir)
	if err != nil {
		t.Fatalf("LoadUserToolkits: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("expected 1 user toolkit, got %d", len(loaded))
	}
	if loaded[0].Name != "myctl" {
		t.Errorf("Name = %q, want %q", loaded[0].Name, "myctl")
	}
	if loaded[0].Source != "user" {
		t.Errorf("Source = %q, want %q", loaded[0].Source, "user")
	}
}

func TestLoadUserToolkits_DirNotExist(t *testing.T) {
	loaded, err := LoadUserToolkits("/nonexistent/path")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(loaded) != 0 {
		t.Fatalf("expected 0 toolkits, got %d", len(loaded))
	}
}

func TestLoadAll_UserOverridesBuiltin(t *testing.T) {
	dir := t.TempDir()
	content := `---
name: kubectl
triggers:
  - kubectl
description: My custom kubectl
---

Custom body.
`
	if err := os.WriteFile(dir+"/kubectl.md", []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	all, err := LoadAll(dir)
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	for _, tk := range all {
		if tk.Name == "kubectl" {
			if tk.Source != "user" {
				t.Errorf("expected user override, got source=%q", tk.Source)
			}
			if tk.Body != "Custom body." {
				t.Errorf("expected custom body, got %q", tk.Body)
			}
			return
		}
	}
	t.Fatal("kubectl toolkit not found")
}

func TestLoadAll_UserDisablesBuiltin(t *testing.T) {
	dir := t.TempDir()
	content := `---
name: kubectl
triggers:
  - kubectl
description: disabled
---
`
	if err := os.WriteFile(dir+"/kubectl.md", []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	all, err := LoadAll(dir)
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	for _, tk := range all {
		if tk.Name == "kubectl" {
			if tk.Body != "" {
				t.Errorf("expected empty body for disabled kubectl, got %q", tk.Body)
			}
			if tk.Source != "user" {
				t.Errorf("expected user source, got %q", tk.Source)
			}
			return
		}
	}
	t.Fatal("kubectl toolkit not found")
}
