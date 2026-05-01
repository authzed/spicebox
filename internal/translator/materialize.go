package translator

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/authzed/spicebox/internal/debuglog"
)

// MaterializeOptions bounds the snapshot work.
type MaterializeOptions struct {
	// MaxFiles caps the total number of files in a single snapshot. If
	// exceeded, the snapshot is abandoned (not partially applied) and a
	// warning is returned.
	MaxFiles int
}

// DefaultMaterializeOptions returns production defaults.
func DefaultMaterializeOptions() MaterializeOptions {
	return MaterializeOptions{MaxFiles: 10000}
}

// Materialize expands any FilePermission with SnapshotExisting=true into an
// explicit paths-kind exclusion covering every existing file in scope. The
// input is not mutated; a new PermissionSet is returned. Warnings describe
// non-fatal issues (e.g., max-files exceeded); in those cases the specific
// permission retains SnapshotExisting so the caller can surface it to the
// user instead of silently proceeding with a partial snapshot.
func Materialize(ctx context.Context, ps *PermissionSet, cwd string, opts MaterializeOptions) (*PermissionSet, []string, error) {
	if ps == nil {
		return nil, nil, nil
	}
	if opts.MaxFiles <= 0 {
		opts = DefaultMaterializeOptions()
	}

	out := *ps
	out.FilePermissions = make([]FilePermission, len(ps.FilePermissions))
	copy(out.FilePermissions, ps.FilePermissions)

	var warnings []string

	for i := range out.FilePermissions {
		fp := &out.FilePermissions[i]
		if !fp.SnapshotExisting {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, warnings, err
		}

		root := fp.Path
		if root == "" {
			root = cwd
		}

		paths, exceeded, err := walkSnapshot(root, fp.Suffix, fp.BasenamePrefix, opts.MaxFiles)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("snapshot of %s failed: %v", root, err))
			continue
		}
		if exceeded {
			warnings = append(warnings, fmt.Sprintf("snapshot of %s exceeded MaxFiles=%d; exclusion NOT applied", root, opts.MaxFiles))
			continue
		}

		debuglog.Printf("Materialize: snapshotted %d files under %s", len(paths), root)
		fp.SnapshotExisting = false
		fp.Exclusions = append(fp.Exclusions, FileExclusion{
			Kind:   "paths",
			Paths:  paths,
			Reason: fmt.Sprintf("snapshot of existing files under %s at session start", root),
		})
	}

	return &out, warnings, nil
}

// walkSnapshot enumerates regular files under root, honoring suffix and
// basename-prefix inclusion filters. Returns (paths, exceeded, err). If the
// total number of matching files would exceed max, it short-circuits with
// exceeded=true and an empty slice.
func walkSnapshot(root, suffix, basenamePrefix string, max int) ([]string, bool, error) {
	var paths []string
	exceeded := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		base := filepath.Base(path)
		if suffix != "" && !strings.HasSuffix(base, suffix) {
			return nil
		}
		if basenamePrefix != "" && !strings.HasPrefix(base, basenamePrefix) {
			return nil
		}
		if len(paths) >= max {
			exceeded = true
			return filepath.SkipAll
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, false, err
	}
	if exceeded {
		return nil, true, nil
	}
	return paths, false, nil
}
