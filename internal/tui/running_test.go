package tui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindClaudeBinary_SkipsScripts(t *testing.T) {
	// Create a temp directory structure with a wrapper script and a fake binary.
	tmp := t.TempDir()
	wrapperDir := filepath.Join(tmp, "wrapper")
	binaryDir := filepath.Join(tmp, "real")
	if err := os.MkdirAll(wrapperDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binaryDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Wrapper script (starts with #!).
	if err := os.WriteFile(filepath.Join(wrapperDir, "claude"), []byte("#!/bin/bash\nexec real-claude \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Fake binary (starts with non-shebang bytes).
	if err := os.WriteFile(filepath.Join(binaryDir, "claude"), []byte("\xcf\xfa\xed\xfe binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Set PATH so wrapper comes first.
	t.Setenv("PATH", wrapperDir+string(os.PathListSeparator)+binaryDir)

	got, err := findClaudeBinary()
	if err != nil {
		t.Fatalf("findClaudeBinary() error: %v", err)
	}
	want := filepath.Join(binaryDir, "claude")
	if got != want {
		t.Errorf("findClaudeBinary() = %q, want %q", got, want)
	}
}

func TestFindClaudeBinary_NoBinary(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("PATH", tmp)

	_, err := findClaudeBinary()
	if err == nil {
		t.Fatal("expected error when no claude binary exists")
	}
}