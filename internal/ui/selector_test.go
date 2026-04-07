package ui

import (
	"testing"

	"github.com/authzed/spicebox/internal/translator"
)

func TestPermissionSetToItems(t *testing.T) {
	t.Run("blanket permission", func(t *testing.T) {
		ps := &translator.PermissionSet{
			BlanketPermissions: []translator.BlanketPermission{
				{Category: "file_read"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		it := items[0]
		if it.Label != "Blanket: file_read" {
			t.Errorf("label = %q, want %q", it.Label, "Blanket: file_read")
		}
		if !it.Enabled {
			t.Error("expected Enabled = true")
		}
		if it.Category != "blanket" {
			t.Errorf("category = %q, want %q", it.Category, "blanket")
		}
		if it.Index != 0 {
			t.Errorf("index = %d, want 0", it.Index)
		}
	})

	t.Run("file permission read no suffix", func(t *testing.T) {
		ps := &translator.PermissionSet{
			FilePermissions: []translator.FilePermission{
				{Path: "/home/user/project", Access: "read"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		if items[0].Label != "File read: /home/user/project" {
			t.Errorf("label = %q, want %q", items[0].Label, "File read: /home/user/project")
		}
		if items[0].Category != "file" {
			t.Errorf("category = %q, want %q", items[0].Category, "file")
		}
	})

	t.Run("file permission write with suffix", func(t *testing.T) {
		ps := &translator.PermissionSet{
			FilePermissions: []translator.FilePermission{
				{Path: "/src", Access: "write", Suffix: ".go"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		if items[0].Label != "File write: /src (*.go)" {
			t.Errorf("label = %q, want %q", items[0].Label, "File write: /src (*.go)")
		}
	})

	t.Run("bash permission", func(t *testing.T) {
		ps := &translator.PermissionSet{
			BashPermissions: []translator.BashPermission{
				{Prefix: "go test"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		if items[0].Label != "Bash: go test" {
			t.Errorf("label = %q, want %q", items[0].Label, "Bash: go test")
		}
		if items[0].Category != "bash" {
			t.Errorf("category = %q, want %q", items[0].Category, "bash")
		}
	})

	t.Run("web permission", func(t *testing.T) {
		ps := &translator.PermissionSet{
			WebPermissions: []translator.WebPermission{
				{Domain: "github.com"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		if items[0].Label != "Web: github.com" {
			t.Errorf("label = %q, want %q", items[0].Label, "Web: github.com")
		}
		if items[0].Category != "web" {
			t.Errorf("category = %q, want %q", items[0].Category, "web")
		}
	})

	t.Run("mcp exact tool", func(t *testing.T) {
		ps := &translator.PermissionSet{
			MCPPermissions: []translator.MCPPermission{
				{ToolName: "mcp__server__tool"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		if items[0].Label != "MCP: mcp__server__tool" {
			t.Errorf("label = %q, want %q", items[0].Label, "MCP: mcp__server__tool")
		}
		if items[0].Category != "mcp" {
			t.Errorf("category = %q, want %q", items[0].Category, "mcp")
		}
	})

	t.Run("mcp prefix", func(t *testing.T) {
		ps := &translator.PermissionSet{
			MCPPermissions: []translator.MCPPermission{
				{ToolPrefix: "mcp__server__"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		if items[0].Label != "MCP: mcp__server__* (prefix)" {
			t.Errorf("label = %q, want %q", items[0].Label, "MCP: mcp__server__* (prefix)")
		}
	})

	t.Run("mcp with parameter", func(t *testing.T) {
		ps := &translator.PermissionSet{
			MCPPermissions: []translator.MCPPermission{
				{ToolName: "mcp__server__tool", ParameterName: "param", ParameterValue: "value"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(items))
		}
		want := "MCP: mcp__server__tool [param=value*]"
		if items[0].Label != want {
			t.Errorf("label = %q, want %q", items[0].Label, want)
		}
	})

	t.Run("requires approval propagates", func(t *testing.T) {
		ps := &translator.PermissionSet{
			BlanketPermissions: []translator.BlanketPermission{
				{Category: "file_read", RequiresApproval: boolPtr(true)},
			},
			BashPermissions: []translator.BashPermission{
				{Prefix: "rm", RequiresApproval: boolPtr(false)},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 2 {
			t.Fatalf("expected 2 items, got %d", len(items))
		}
		if !items[0].RequiresApproval {
			t.Error("blanket item: expected RequiresApproval = true")
		}
		if items[1].RequiresApproval {
			t.Error("bash item: expected RequiresApproval = false")
		}
	})

	t.Run("requires approval nil treated as false", func(t *testing.T) {
		ps := &translator.PermissionSet{
			BlanketPermissions: []translator.BlanketPermission{
				{Category: "file_read", RequiresApproval: nil},
			},
		}
		items := PermissionSetToItems(ps)
		if items[0].RequiresApproval {
			t.Error("expected RequiresApproval = false when source is nil")
		}
	})

	t.Run("order blanket file bash web mcp", func(t *testing.T) {
		ps := &translator.PermissionSet{
			BlanketPermissions: []translator.BlanketPermission{{Category: "file_read"}},
			FilePermissions:    []translator.FilePermission{{Path: "/a", Access: "read"}},
			BashPermissions:    []translator.BashPermission{{Prefix: "ls"}},
			WebPermissions:     []translator.WebPermission{{Domain: "example.com"}},
			MCPPermissions:     []translator.MCPPermission{{ToolName: "tool"}},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 5 {
			t.Fatalf("expected 5 items, got %d", len(items))
		}
		wantCategories := []string{"blanket", "file", "bash", "web", "mcp"}
		for i, want := range wantCategories {
			if items[i].Category != want {
				t.Errorf("items[%d].Category = %q, want %q", i, items[i].Category, want)
			}
		}
	})

	t.Run("multiple items have correct indices", func(t *testing.T) {
		ps := &translator.PermissionSet{
			FilePermissions: []translator.FilePermission{
				{Path: "/a", Access: "read"},
				{Path: "/b", Access: "write"},
			},
		}
		items := PermissionSetToItems(ps)
		if len(items) != 2 {
			t.Fatalf("expected 2 items, got %d", len(items))
		}
		if items[0].Index != 0 {
			t.Errorf("items[0].Index = %d, want 0", items[0].Index)
		}
		if items[1].Index != 1 {
			t.Errorf("items[1].Index = %d, want 1", items[1].Index)
		}
	})

	t.Run("empty permission set", func(t *testing.T) {
		ps := &translator.PermissionSet{}
		items := PermissionSetToItems(ps)
		if len(items) != 0 {
			t.Fatalf("expected 0 items, got %d", len(items))
		}
	})
}

func TestApplySelections(t *testing.T) {
	fullPS := &translator.PermissionSet{
		BlanketPermissions: []translator.BlanketPermission{
			{Category: "file_read", RequiresApproval: boolPtr(false)},
		},
		FilePermissions: []translator.FilePermission{
			{Path: "/src", Access: "write", Suffix: ".go", RequiresApproval: boolPtr(false)},
		},
		BashPermissions: []translator.BashPermission{
			{Prefix: "go test", RequiresApproval: boolPtr(false)},
		},
		WebPermissions: []translator.WebPermission{
			{Domain: "github.com", RequiresApproval: boolPtr(false)},
		},
		MCPPermissions: []translator.MCPPermission{
			{ToolName: "mcp__server__tool", RequiresApproval: boolPtr(false)},
		},
	}

	t.Run("all enabled", func(t *testing.T) {
		items := []PermissionItem{
			{Enabled: true, Category: "blanket", Index: 0},
			{Enabled: true, Category: "file", Index: 0},
			{Enabled: true, Category: "bash", Index: 0},
			{Enabled: true, Category: "web", Index: 0},
			{Enabled: true, Category: "mcp", Index: 0},
		}
		result := ApplySelections(fullPS, items)
		if len(result.BlanketPermissions) != 1 {
			t.Errorf("blanket: got %d, want 1", len(result.BlanketPermissions))
		}
		if len(result.FilePermissions) != 1 {
			t.Errorf("file: got %d, want 1", len(result.FilePermissions))
		}
		if len(result.BashPermissions) != 1 {
			t.Errorf("bash: got %d, want 1", len(result.BashPermissions))
		}
		if len(result.WebPermissions) != 1 {
			t.Errorf("web: got %d, want 1", len(result.WebPermissions))
		}
		if len(result.MCPPermissions) != 1 {
			t.Errorf("mcp: got %d, want 1", len(result.MCPPermissions))
		}
	})

	t.Run("some disabled", func(t *testing.T) {
		items := []PermissionItem{
			{Enabled: true, Category: "blanket", Index: 0},
			{Enabled: false, Category: "file", Index: 0},
			{Enabled: true, Category: "bash", Index: 0},
			{Enabled: false, Category: "web", Index: 0},
			{Enabled: false, Category: "mcp", Index: 0},
		}
		result := ApplySelections(fullPS, items)
		if len(result.BlanketPermissions) != 1 {
			t.Errorf("blanket: got %d, want 1", len(result.BlanketPermissions))
		}
		if len(result.FilePermissions) != 0 {
			t.Errorf("file: got %d, want 0", len(result.FilePermissions))
		}
		if len(result.BashPermissions) != 1 {
			t.Errorf("bash: got %d, want 1", len(result.BashPermissions))
		}
		if len(result.WebPermissions) != 0 {
			t.Errorf("web: got %d, want 0", len(result.WebPermissions))
		}
		if len(result.MCPPermissions) != 0 {
			t.Errorf("mcp: got %d, want 0", len(result.MCPPermissions))
		}
	})

	t.Run("approval toggle changes RequiresApproval", func(t *testing.T) {
		items := []PermissionItem{
			{Enabled: true, RequiresApproval: true, Category: "blanket", Index: 0},
			{Enabled: true, RequiresApproval: true, Category: "file", Index: 0},
			{Enabled: true, RequiresApproval: false, Category: "bash", Index: 0},
		}
		result := ApplySelections(fullPS, items)

		if result.BlanketPermissions[0].RequiresApproval == nil || !*result.BlanketPermissions[0].RequiresApproval {
			t.Error("blanket: expected RequiresApproval = true")
		}
		if result.FilePermissions[0].RequiresApproval == nil || !*result.FilePermissions[0].RequiresApproval {
			t.Error("file: expected RequiresApproval = true")
		}
		if result.BashPermissions[0].RequiresApproval == nil || *result.BashPermissions[0].RequiresApproval {
			t.Error("bash: expected RequiresApproval = false")
		}
	})

	t.Run("empty selection returns empty PermissionSet", func(t *testing.T) {
		items := []PermissionItem{}
		result := ApplySelections(fullPS, items)
		if len(result.BlanketPermissions) != 0 {
			t.Errorf("blanket: got %d, want 0", len(result.BlanketPermissions))
		}
		if len(result.FilePermissions) != 0 {
			t.Errorf("file: got %d, want 0", len(result.FilePermissions))
		}
		if len(result.BashPermissions) != 0 {
			t.Errorf("bash: got %d, want 0", len(result.BashPermissions))
		}
		if len(result.WebPermissions) != 0 {
			t.Errorf("web: got %d, want 0", len(result.WebPermissions))
		}
		if len(result.MCPPermissions) != 0 {
			t.Errorf("mcp: got %d, want 0", len(result.MCPPermissions))
		}
	})

	t.Run("all disabled returns empty PermissionSet", func(t *testing.T) {
		items := []PermissionItem{
			{Enabled: false, Category: "blanket", Index: 0},
			{Enabled: false, Category: "file", Index: 0},
			{Enabled: false, Category: "bash", Index: 0},
			{Enabled: false, Category: "web", Index: 0},
			{Enabled: false, Category: "mcp", Index: 0},
		}
		result := ApplySelections(fullPS, items)
		total := len(result.BlanketPermissions) + len(result.FilePermissions) +
			len(result.BashPermissions) + len(result.WebPermissions) + len(result.MCPPermissions)
		if total != 0 {
			t.Errorf("expected 0 total permissions, got %d", total)
		}
	})

	t.Run("preserves original permission data", func(t *testing.T) {
		items := []PermissionItem{
			{Enabled: true, RequiresApproval: false, Category: "file", Index: 0},
		}
		result := ApplySelections(fullPS, items)
		fp := result.FilePermissions[0]
		if fp.Path != "/src" {
			t.Errorf("path = %q, want %q", fp.Path, "/src")
		}
		if fp.Access != "write" {
			t.Errorf("access = %q, want %q", fp.Access, "write")
		}
		if fp.Suffix != ".go" {
			t.Errorf("suffix = %q, want %q", fp.Suffix, ".go")
		}
	})
}
