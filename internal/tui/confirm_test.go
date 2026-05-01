package tui

import (
	"strings"
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestConfirm_RendersNestedExclusions(t *testing.T) {
	descs := []translator.PermissionDescription{
		{
			Label:       "file:write:/project/",
			Description: "Read & write files under /project/",
			Kind:        "file",
			Exclusions: []translator.ExclusionDescription{
				{Description: "files matching: basename starts with .env"},
				{Description: "5 excluded paths", Collapsed: true, Count: 5, Reason: "snapshot"},
			},
		},
	}
	m := newConfirmModel(descs, nil, "", "")
	m.termWidth = 120
	out := m.View()
	if !strings.Contains(out, "↳ except") {
		t.Errorf("view missing exclusion indicator; output:\n%s", out)
	}
	if !strings.Contains(out, ".env") {
		t.Error("view missing pattern exclusion")
	}
	if !strings.Contains(out, "5 excluded paths") {
		t.Error("view missing collapsed-path exclusion")
	}
	if !strings.Contains(out, "snapshot") {
		t.Error("view missing reason for collapsed exclusion")
	}
}
