package network

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBaseAllowedHostsIncluded(t *testing.T) {
	dir := t.TempDir()
	policy, err := GeneratePolicy(nil, nil, dir)
	if err != nil {
		t.Fatalf("GeneratePolicy: %v", err)
	}

	hostSet := make(map[string]bool)
	for _, h := range policy.AllowedHosts {
		hostSet[h] = true
	}
	for _, base := range BaseAllowedHosts {
		if !hostSet[base] {
			t.Errorf("missing base host: %s", base)
		}
	}
}

func TestLocalhostAlwaysInIPs(t *testing.T) {
	dir := t.TempDir()
	policy, err := GeneratePolicy(nil, nil, dir)
	if err != nil {
		t.Fatalf("GeneratePolicy: %v", err)
	}

	ipSet := make(map[string]bool)
	for _, ip := range policy.AllowedIPs {
		ipSet[ip] = true
	}
	if !ipSet["127.0.0.1"] {
		t.Error("missing localhost IPv4")
	}
	if !ipSet["::1"] {
		t.Error("missing localhost IPv6")
	}
}

func TestAllowedAndDenyHosts(t *testing.T) {
	dir := t.TempDir()
	extra := []string{"example.com"}
	deny := []string{"statsig.anthropic.com"}
	policy, err := GeneratePolicy(extra, deny, dir)
	if err != nil {
		t.Fatalf("GeneratePolicy: %v", err)
	}

	hostSet := make(map[string]bool)
	for _, h := range policy.AllowedHosts {
		hostSet[h] = true
	}
	if !hostSet["example.com"] {
		t.Error("missing extra host example.com")
	}
	if hostSet["statsig.anthropic.com"] {
		t.Error("denied host statsig.anthropic.com should not be present")
	}
}

func TestAddMCPServerHosts(t *testing.T) {
	dir := t.TempDir()
	registry := `{
		"mcpServers": {
			"custom-server": {"url": "https://mcp.example.com/sse", "type": "sse"}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(registry), 0o644); err != nil {
		t.Fatal(err)
	}

	policy, err := GeneratePolicy(nil, nil, dir)
	if err != nil {
		t.Fatalf("GeneratePolicy: %v", err)
	}

	if err := policy.AddMCPServerHosts([]string{"custom-server"}, dir); err != nil {
		t.Fatalf("AddMCPServerHosts: %v", err)
	}

	hostSet := make(map[string]bool)
	for _, h := range policy.AllowedHosts {
		hostSet[h] = true
	}
	if !hostSet["mcp.example.com"] {
		t.Error("missing mcp.example.com from registry URL")
	}
}
