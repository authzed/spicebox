package toolkits

import (
	"strings"
	"testing"
)

func TestMatchKeyword(t *testing.T) {
	all := []*Toolkit{
		{Name: "kubectl", Triggers: []string{"kubectl", "kubernetes", "k8s"}},
		{Name: "docker", Triggers: []string{"docker", "dockerfile", "container"}},
		{Name: "git", Triggers: []string{"git"}},
	}

	tests := []struct {
		desc string
		want []string
	}{
		{"allow read-only kubectl commands", []string{"kubectl"}},
		{"allow k8s and docker operations", []string{"kubectl", "docker"}},
		{"allow all git commands", []string{"git"}},
		{"allow container management", []string{"docker"}},
		{"allow everything", nil},
		// Word boundary: "github" should NOT match "git" trigger
		{"allow github CLI", nil},
		// Word boundary: "gitops" should NOT match "git" trigger
		{"allow gitops tools", nil},
		// "k8s" as a word matches
		{"allow k8s read access", []string{"kubectl"}},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			got := MatchKeyword(tt.desc, all)
			gotNames := make([]string, len(got))
			for i, tk := range got {
				gotNames[i] = tk.Name
			}
			if len(got) != len(tt.want) {
				t.Errorf("MatchKeyword(%q) = %v, want %v", tt.desc, gotNames, tt.want)
				return
			}
			for i := range tt.want {
				if gotNames[i] != tt.want[i] {
					t.Errorf("MatchKeyword(%q)[%d] = %q, want %q", tt.desc, i, gotNames[i], tt.want[i])
				}
			}
		})
	}
}

func TestBuildIdentifyToolkitsPrompt(t *testing.T) {
	all := []*Toolkit{
		{Name: "kubectl", Description: "Kubernetes CLI"},
		{Name: "docker", Description: "Docker container management"},
	}
	prompt := BuildIdentifyToolkitsPrompt("manage my containers", all)
	if !strings.Contains(prompt, "kubectl") {
		t.Error("prompt should list kubectl")
	}
	if !strings.Contains(prompt, "docker") {
		t.Error("prompt should list docker")
	}
	if !strings.Contains(prompt, "manage my containers") {
		t.Error("prompt should include user description")
	}
}
