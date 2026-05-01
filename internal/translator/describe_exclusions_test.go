package translator_test

import (
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestDescribe_NestedFileExclusions(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", BasenamePrefix: ".env"},
				{Kind: "paths", Paths: []string{"/project/a.go", "/project/b.go", "/project/c.go"}, Reason: "snapshot"},
			},
		}},
	}
	descs := translator.Describe(ps)
	if len(descs) != 1 {
		t.Fatalf("descs len=%d", len(descs))
	}
	d := descs[0]
	if len(d.Exclusions) != 2 {
		t.Fatalf("exclusions len=%d", len(d.Exclusions))
	}
	if !strings.Contains(strings.ToLower(d.Exclusions[0].Description), ".env") {
		t.Errorf("exclusion[0]=%+v", d.Exclusions[0])
	}
	if !d.Exclusions[1].Collapsed || d.Exclusions[1].Count != 3 {
		t.Errorf("expected collapsed count=3, got %+v", d.Exclusions[1])
	}
}

func TestDescribe_BashExclusion(t *testing.T) {
	ps := &translator.PermissionSet{
		BashPermissions: []translator.BashPermission{{
			Prefix: "npm",
			Exclusions: []translator.BashExclusion{{Prefix: "npm publish"}},
		}},
	}
	descs := translator.Describe(ps)
	if len(descs[0].Exclusions) != 1 || !strings.Contains(descs[0].Exclusions[0].Description, "npm publish") {
		t.Errorf("bash exclusion desc: %+v", descs[0].Exclusions)
	}
}

func TestFilterPermissions_PreservesExclusions(t *testing.T) {
	ps := &translator.PermissionSet{
		FilePermissions: []translator.FilePermission{{
			Path:   "/project/",
			Access: "write",
			Exclusions: []translator.FileExclusion{
				{Kind: "pattern", BasenamePrefix: ".env"},
			},
		}},
	}
	descs := translator.Describe(ps)
	filtered := translator.FilterPermissions(ps, descs)
	if len(filtered.FilePermissions) != 1 {
		t.Fatalf("filtered file perms=%d", len(filtered.FilePermissions))
	}
	if len(filtered.FilePermissions[0].Exclusions) != 1 {
		t.Error("exclusions dropped during filter")
	}
}
