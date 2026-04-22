package translator_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestMaterialize_SnapshotExistingFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go", "c.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "d.go"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:             dir,
			Access:           "write",
			SnapshotExisting: true,
		}},
	}

	out, warnings, err := translator.Materialize(context.Background(), ps, dir, translator.MaterializeOptions{MaxFiles: 100})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if out.FilePermissions[0].SnapshotExisting {
		t.Error("SnapshotExisting should be cleared after materialization")
	}
	if len(out.FilePermissions[0].Exclusions) != 1 {
		t.Fatalf("expected 1 exclusion entry, got %d", len(out.FilePermissions[0].Exclusions))
	}
	ex := out.FilePermissions[0].Exclusions[0]
	if ex.Kind != "paths" {
		t.Errorf("kind=%q", ex.Kind)
	}
	sort.Strings(ex.Paths)
	want := []string{
		filepath.Join(dir, "a.go"),
		filepath.Join(dir, "b.go"),
		filepath.Join(dir, "c.txt"),
		filepath.Join(sub, "d.go"),
	}
	sort.Strings(want)
	if len(ex.Paths) != len(want) {
		t.Fatalf("paths len=%d want=%d (paths=%v)", len(ex.Paths), len(want), ex.Paths)
	}
	for i := range want {
		if ex.Paths[i] != want[i] {
			t.Errorf("paths[%d]=%q want=%q", i, ex.Paths[i], want[i])
		}
	}
}

func TestMaterialize_MaxFilesExceeded(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(filepath.Join(dir, "f"+string(rune('0'+i))+".go"), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:             dir,
			Access:           "write",
			SnapshotExisting: true,
		}},
	}
	out, warnings, err := translator.Materialize(context.Background(), ps, dir, translator.MaterializeOptions{MaxFiles: 3})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(warnings) == 0 {
		t.Error("expected a warning when MaxFiles exceeded")
	}
	if len(out.FilePermissions[0].Exclusions) != 0 {
		t.Error("expected no exclusions when MaxFiles exceeded — partial snapshots are unsafe")
	}
	if !out.FilePermissions[0].SnapshotExisting {
		t.Error("SnapshotExisting should remain set when materialization aborted")
	}
}

func TestMaterialize_NoFlag_NoOp(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "read",
		}},
	}
	out, warnings, err := translator.Materialize(context.Background(), ps, "/project/", translator.MaterializeOptions{MaxFiles: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings=%v", warnings)
	}
	if len(out.FilePermissions[0].Exclusions) != 0 {
		t.Error("no-op case should not add exclusions")
	}
}

func TestMaterialize_HonorsSuffixAndBasenamePrefix(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "keep.go"), []byte{}, 0o644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte{}, 0o644)
	os.WriteFile(filepath.Join(dir, "note.txt"), []byte{}, 0o644)

	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:             dir,
			Suffix:           ".go",
			Access:           "write",
			SnapshotExisting: true,
		}},
	}
	out, _, err := translator.Materialize(context.Background(), ps, dir, translator.MaterializeOptions{MaxFiles: 100})
	if err != nil {
		t.Fatal(err)
	}
	ex := out.FilePermissions[0].Exclusions[0]
	if len(ex.Paths) != 1 || filepath.Base(ex.Paths[0]) != "keep.go" {
		t.Errorf("expected only keep.go in snapshot, got %v", ex.Paths)
	}
}
