package toolkits

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// MatchKeyword returns toolkits whose triggers match words in the description.
// Uses case-insensitive word-boundary matching.
func MatchKeyword(desc string, all []*Toolkit) []*Toolkit {
	var matched []*Toolkit
	seen := make(map[string]bool)

	for _, tk := range all {
		for _, trigger := range tk.Triggers {
			if seen[tk.Name] {
				break
			}
			pattern := `(?i)\b` + regexp.QuoteMeta(trigger) + `\b`
			re, err := regexp.Compile(pattern)
			if err != nil {
				continue
			}
			if re.MatchString(desc) {
				matched = append(matched, tk)
				seen[tk.Name] = true
			}
		}
	}
	return matched
}

// BuildIdentifyToolkitsPrompt builds a prompt asking Claude which toolkits are relevant.
func BuildIdentifyToolkitsPrompt(description string, all []*Toolkit) string {
	var b strings.Builder
	b.WriteString(`You are analyzing a user's permission description to identify which CLI tool toolkits are relevant.

Available toolkits:
`)
	for _, tk := range all {
		fmt.Fprintf(&b, "- %s: %s\n", tk.Name, tk.Description)
	}
	b.WriteString(`
The user's description is:
` + description + `

Return a JSON object with a single key "toolkits" containing an array of toolkit names from the available list above that are relevant. Use the EXACT names as listed. Only include toolkits that the user explicitly or implicitly references. If none are relevant, return an empty array.

CRITICAL: Your response must be ONLY valid JSON. No prose, no explanations, no markdown fences.

Example: {"toolkits": ["kubectl", "docker"]}`)
	return b.String()
}

// MatchLLM calls Claude to identify relevant toolkits when keyword matching finds nothing.
func MatchLLM(ctx context.Context, desc string, all []*Toolkit) ([]*Toolkit, error) {
	prompt := BuildIdentifyToolkitsPrompt(desc, all)

	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--output-format", "text", "--no-session-persistence", "--allowedTools", "")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("claude CLI (identify toolkits): %w\nstderr: %s", err, stderr.String())
	}

	raw := strings.TrimSpace(stdout.String())
	// Strip code fences if present.
	if strings.HasPrefix(raw, "```") {
		if i := strings.Index(raw, "\n"); i != -1 {
			raw = raw[i+1:]
		}
		if i := strings.LastIndex(raw, "```"); i != -1 {
			raw = raw[:i]
		}
		raw = strings.TrimSpace(raw)
	}

	var result struct {
		Toolkits []string `json:"toolkits"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, fmt.Errorf("parse toolkit identification JSON: %w\nraw: %s", err, raw)
	}

	// Filter to known toolkit names.
	nameMap := make(map[string]*Toolkit)
	for _, tk := range all {
		nameMap[tk.Name] = tk
	}
	var matched []*Toolkit
	for _, name := range result.Toolkits {
		if tk, ok := nameMap[name]; ok {
			matched = append(matched, tk)
		}
	}
	return matched, nil
}

// Match finds relevant toolkits: keyword matching first, LLM fallback if no matches.
func Match(ctx context.Context, desc string, all []*Toolkit) ([]*Toolkit, error) {
	matched := MatchKeyword(desc, all)
	if len(matched) > 0 {
		return matched, nil
	}
	return MatchLLM(ctx, desc, all)
}
