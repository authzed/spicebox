package network

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"github.com/authzed/spicebox/internal/debuglog"
)

// NetworkPolicy holds resolved network access rules for a sandbox session.
type NetworkPolicy struct {
	AllowedHosts []string            // hostnames before resolution
	AllowedIPs   []string            // resolved IPs
	IPToHosts    map[string][]string // reverse map: IP → hostnames that resolved to it
	HostReasons  map[string]string   // hostname → why it's allowed (e.g. "Claude API", "MCP: linear-server")
}

// BaseAllowedHosts are domains every session needs (Claude API + Agent SDK).
// MCP server hosts are added separately via AddMCPServerHosts.
var BaseAllowedHosts = []string{
	"api.anthropic.com",
	"statsig.anthropic.com",
}

// GeneratePolicy builds a NetworkPolicy from base hosts, extra allowed hosts,
// and denied hosts. It resolves all hostnames to IPs via DNS.
func GeneratePolicy(extraHosts, denyHosts []string, projectRoot string) (*NetworkPolicy, error) {
	deny := make(map[string]bool)
	for _, h := range denyHosts {
		deny[h] = true
	}

	hosts := make(map[string]bool)
	for _, h := range BaseAllowedHosts {
		if !deny[h] {
			hosts[h] = true
		}
	}
	for _, h := range extraHosts {
		if !deny[h] {
			hosts[h] = true
		}
	}

	policy := &NetworkPolicy{
		HostReasons: make(map[string]string),
	}
	for _, h := range BaseAllowedHosts {
		if hosts[h] {
			policy.HostReasons[h] = "Claude API"
		}
	}
	for _, h := range extraHosts {
		if hosts[h] {
			if _, ok := policy.HostReasons[h]; !ok {
				policy.HostReasons[h] = "user-specified"
			}
		}
	}
	for h := range hosts {
		policy.AllowedHosts = append(policy.AllowedHosts, h)
	}

	resolveIPs(policy)
	return policy, nil
}

// AddMCPServerHosts discovers MCP server domains from MCP config files,
// resolves them, and adds to the policy.
func (p *NetworkPolicy) AddMCPServerHosts(mcpNames []string, projectRoot string) error {
	hosts := make(map[string]bool)
	for _, h := range p.AllowedHosts {
		hosts[h] = true
	}
	if p.HostReasons == nil {
		p.HostReasons = make(map[string]string)
	}

	// Extract hosts from MCP registry configs
	registry := loadMCPRegistry(projectRoot)
	if registry != nil {
		for _, name := range mcpNames {
			cfg, ok := registry[name]
			if !ok {
				continue
			}
			var serverCfg struct {
				URL string `json:"url"`
			}
			if err := json.Unmarshal(cfg, &serverCfg); err == nil && serverCfg.URL != "" {
				if parsed, err := url.Parse(serverCfg.URL); err == nil && parsed.Host != "" {
					host := parsed.Hostname()
					if !hosts[host] {
						hosts[host] = true
						p.HostReasons[host] = "MCP: " + name
						debuglog.Printf("network-policy: %s -> %s (config)", name, host)
					}
				}
			}
		}
	}

	p.AllowedHosts = nil
	for h := range hosts {
		p.AllowedHosts = append(p.AllowedHosts, h)
	}

	resolveIPs(p)
	return nil
}

func resolveIPs(p *NetworkPolicy) {
	ips := make(map[string]bool)
	ips["127.0.0.1"] = true
	ips["::1"] = true
	ipToHosts := make(map[string][]string)

	type dnsResult struct {
		host  string
		addrs []string
	}

	var wg sync.WaitGroup
	results := make(chan dnsResult, len(p.AllowedHosts))

	for _, host := range p.AllowedHosts {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			addrs, err := net.LookupHost(h)
			if err != nil {
				debuglog.Printf("network-policy: failed to resolve %s: %v", h, err)
				return
			}
			results <- dnsResult{host: h, addrs: addrs}
		}(host)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	for r := range results {
		for _, addr := range r.addrs {
			ips[addr] = true
			ipToHosts[addr] = append(ipToHosts[addr], r.host)
		}
	}

	p.AllowedIPs = nil
	for ip := range ips {
		p.AllowedIPs = append(p.AllowedIPs, ip)
	}
	p.IPToHosts = ipToHosts
}

func loadMCPRegistry(projectRoot string) map[string]json.RawMessage {
	candidates := []string{
		filepath.Join(projectRoot, ".mcp.json"),
		filepath.Join(projectRoot, ".claude", "mcp.json"),
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var registry struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		}
		if err := json.Unmarshal(data, &registry); err != nil {
			var flat map[string]json.RawMessage
			if err2 := json.Unmarshal(data, &flat); err2 != nil {
				continue
			}
			return flat
		}
		return registry.MCPServers
	}
	debuglog.Printf("network-policy: no MCP registry found in %s", projectRoot)
	return nil
}

// Describe returns a human-readable summary of the policy for logging.
func (p *NetworkPolicy) Describe() string {
	return fmt.Sprintf("%d hosts, %d IPs", len(p.AllowedHosts), len(p.AllowedIPs))
}
