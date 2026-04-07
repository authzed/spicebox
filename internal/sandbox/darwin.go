package sandbox

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/translator"
)

// darwinSandbox uses macOS sandbox-exec to enforce OS-level restrictions.
type darwinSandbox struct{}

func (d *darwinSandbox) Name() string {
	return "macOS sandbox-exec"
}

func (d *darwinSandbox) SystemPromptSnippet() string {
	return "You are already running under `sandbox-exec` as well, as an extra layer of safety. This means if the user requests to run under a sandbox, say they are already doing so."
}

// GenerateProfile builds a .sb sandbox profile from the PermissionSet.
//
// Strategy:
//   - Start with (deny default) for maximum restriction.
//   - Always allow the basics needed for any process to run (dyld, system libs, etc.).
//   - Network: denied unless tools are requested (blanket web_fetch, web_search,
//     mcp, bash, or specific WebPermissions).
//   - File read/write: derived from FilePermissions + BlanketPermissions.
//   - Process execution: always allowed for the claude binary itself; bash
//     permissions don't map cleanly to sandbox-exec (process-exec is too coarse),
//     so we allow process-exec broadly when bash is permitted.
func (d *darwinSandbox) GenerateProfile(ps *translator.PermissionSet, cwd string, netPolicy *network.NetworkPolicy, bypass network.BypassPerms) string {
	var b strings.Builder

	b.WriteString("; sandbox-exec profile — deny everything by default, then allow only what's needed\n")
	b.WriteString("(version 1)\n")
	b.WriteString("(deny default)\n\n")

	// -- Process primitives --
	b.WriteString("; Allow executing binaries — needed for node, claude, and child tools (git, etc.)\n")
	b.WriteString("(allow process-exec)\n")
	b.WriteString("; Allow forking — node spawns worker threads and child processes\n")
	b.WriteString("(allow process-fork)\n")
	b.WriteString("; Allow inspecting own-sandbox processes — node needs getpid, waitpid, etc.\n")
	b.WriteString("(allow process-info* (target same-sandbox))\n")
	b.WriteString("; Allow sending signals within sandbox — for SIGTERM/SIGINT to children\n")
	b.WriteString("(allow signal (target same-sandbox))\n")
	b.WriteString("; Allow task port access within sandbox — required by node's libuv for process mgmt\n")
	b.WriteString("(allow mach-priv-task-port (target same-sandbox))\n")
	b.WriteString("; Allow pseudo-TTY allocation — claude's interactive TUI needs a PTY\n")
	b.WriteString("(allow pseudo-tty)\n\n")

	b.WriteString("; Allow reading kernel parameters — node checks CPU count, page size, etc.\n")
	b.WriteString("(allow sysctl-read)\n")
	b.WriteString("; Allow Mach port lookups — required for macOS IPC (XPC, security framework, DNS)\n")
	b.WriteString("(allow mach-lookup)\n")
	b.WriteString("; Allow registering Mach ports — node's IPC channels need this\n")
	b.WriteString("(allow mach-register)\n")
	b.WriteString("; Allow system socket operations — needed for network socket creation\n")
	b.WriteString("(allow system-socket)\n")
	b.WriteString("; Allow POSIX shared memory — node/V8 uses shm for garbage collection coordination\n")
	b.WriteString("(allow ipc-posix-shm-read-data)\n")
	b.WriteString("(allow ipc-posix-shm-write-data)\n")
	b.WriteString("(allow ipc-posix-shm-write-create)\n")
	b.WriteString("; Allow reading macOS user preferences — node and plutil read plist defaults on startup\n")
	b.WriteString("(allow user-preference-read)\n\n")

	// -- Device nodes for TTY, PTY, and I/O --
	b.WriteString("; Read/write to terminal devices — required for interactive I/O and PTY proxying\n")
	b.WriteString("(allow file-read* file-write*\n")
	b.WriteString("    (subpath \"/dev/fd\")\n")
	b.WriteString("    (literal \"/dev/stdout\")\n")
	b.WriteString("    (literal \"/dev/stderr\")\n")
	b.WriteString("    (literal \"/dev/null\")\n")
	b.WriteString("    (literal \"/dev/tty\")\n")
	b.WriteString("    (literal \"/dev/ptmx\")\n")
	b.WriteString("    (literal \"/dev/dtracehelper\")\n")
	b.WriteString("    (regex #\"^/dev/tty\")\n")
	b.WriteString("    (regex #\"^/dev/ttys\")\n")
	b.WriteString("    (regex #\"^/dev/pty\"))\n")
	b.WriteString("; Read-only device nodes — /dev/urandom for crypto, /dev/zero for memory allocation\n")
	b.WriteString("(allow file-read*\n")
	b.WriteString("    (literal \"/dev/zero\")\n")
	b.WriteString("    (literal \"/dev/autofs_nowait\")\n")
	b.WriteString("    (literal \"/dev/urandom\")\n")
	b.WriteString("    (literal \"/dev/random\"))\n")
	b.WriteString("; Terminal ioctl — needed for setting raw mode, getting window size (TIOCGWINSZ)\n")
	b.WriteString("(allow file-ioctl\n")
	b.WriteString("    (literal \"/dev/dtracehelper\")\n")
	b.WriteString("    (literal \"/dev/tty\")\n")
	b.WriteString("    (literal \"/dev/ptmx\")\n")
	b.WriteString("    (regex #\"^/dev/tty\")\n")
	b.WriteString("    (regex #\"^/dev/ttys\")\n")
	b.WriteString("    (regex #\"^/dev/pty\"))\n\n")

	// -- System read paths: always needed --
	b.WriteString("; Root directory — dyld and path resolution need to stat \"/\"\n")
	b.WriteString("(allow file-read* (literal \"/\"))\n\n")

	home, _ := os.UserHomeDir()

	b.WriteString("; System paths — dyld, shared libraries, frameworks, shell utilities\n")
	systemReadPaths := []string{
		"/usr",
		"/System",
		"/Library",
		"/private",
		"/dev",
		"/etc",
		"/var",
		"/tmp",
		"/bin",
		"/sbin",
		"/opt",
	}
	for _, p := range systemReadPaths {
		fmt.Fprintf(&b, "(allow file-read* (subpath %q))\n", p)
	}

	if home != "" {
		fmt.Fprintf(&b, "; Claude state and config dirs (any %s/.claude* variant)\n", home)
		fmt.Fprintf(&b, "(allow file-read* (regex #\"^%s/\\.claude\"))\n", home)
		fmt.Fprintf(&b, "; Git config — needed for plugin marketplace cloning\n")
		fmt.Fprintf(&b, "(allow file-read* (literal %q))\n", filepath.Join(home, ".gitconfig"))
		fmt.Fprintf(&b, "; Node/tooling config dirs under %s\n", home)
		homeReadPaths := []string{
			filepath.Join(home, ".config"),
			filepath.Join(home, ".local"),
			filepath.Join(home, ".npm"),
			filepath.Join(home, ".node"),
			filepath.Join(home, ".nvm"),
		}
		for _, p := range homeReadPaths {
			fmt.Fprintf(&b, "(allow file-read* (subpath %q))\n", p)
		}
		b.WriteString("; User library — Keychains (API key), Preferences, Caches\n")
		fmt.Fprintf(&b, "(allow file-read* (subpath %q))\n", filepath.Join(home, "Library"))

		// Plugin marketplace source directories may be outside ~/.claude/.
		// Read known_marketplaces.json to discover them.
		for _, path := range discoverMarketplaceSourcePaths(home) {
			fmt.Fprintf(&b, "; Plugin marketplace source directory\n")
			fmt.Fprintf(&b, "(allow file-read* (subpath %q))\n", path)
		}
	}
	b.WriteString("\n")

	// -- System write paths: always needed for temp files, caches --
	b.WriteString("; Temp dirs — node, child processes, and OS APIs write scratch files here\n")
	b.WriteString("(allow file-read* file-write*\n")
	b.WriteString("    (subpath \"/tmp\")\n")
	b.WriteString("    (subpath \"/private/tmp\")\n")
	b.WriteString("    (subpath \"/var/folders\")\n")
	b.WriteString("    (subpath \"/private/var/folders\"))\n")
	if home != "" {
		b.WriteString("; Claude session state, history, and telemetry writes\n")
		fmt.Fprintf(&b, "(allow file-write* (regex #\"^%s/\\.claude\"))\n", home)
		b.WriteString("; Tooling config/cache writes\n")
		homeCachePaths := []string{
			filepath.Join(home, ".config"),
			filepath.Join(home, ".local"),
			filepath.Join(home, ".npm"),
		}
		for _, p := range homeCachePaths {
			fmt.Fprintf(&b, "(allow file-write* (subpath %q))\n", p)
		}
		b.WriteString("; CLI cache writes — MCP server logs, etc.\n")
		fmt.Fprintf(&b, "(allow file-write* (subpath %q))\n", filepath.Join(home, "Library", "Caches"))
	}
	b.WriteString("\n")

	// -- Network --
	if bypass.Network || netPolicy == nil {
		b.WriteString("; Network — unrestricted (bypass or no policy)\n")
		b.WriteString("(allow network*)\n")
	} else {
		b.WriteString("; Network — restricted to localhost only\n")
		b.WriteString("; Outbound traffic is routed through a filtering forward proxy (HTTPS_PROXY)\n")
		b.WriteString("; that only allows connections to the following hosts:\n")
		for _, h := range netPolicy.AllowedHosts {
			if reason, ok := netPolicy.HostReasons[h]; ok {
				fmt.Fprintf(&b, ";   %s (%s)\n", h, reason)
			} else {
				fmt.Fprintf(&b, ";   %s\n", h)
			}
		}
		b.WriteString(";\n")
		b.WriteString("; Loopback — hook server, SpiceDB, filtering proxy, local MCP servers\n")
		b.WriteString("(allow network* (local ip \"localhost:*\"))\n")
		b.WriteString("(allow network* (remote ip \"localhost:*\"))\n")
		b.WriteString("; Unix domain sockets for system IPC\n")
		b.WriteString("(allow network* (remote unix-socket))\n")
		b.WriteString("(allow network* (local unix-socket))\n")
	}
	b.WriteString("\n")

	if bypass.Filesystem {
		b.WriteString("; FILESYSTEM BYPASS — all file access allowed\n")
		b.WriteString("(allow file-read*)\n")
		b.WriteString("(allow file-write*)\n\n")
	} else {
		// -- File read permissions --
		hasBlanketRead := hasBlanketCategory(ps, "file_read")
		hasBlanketWrite := hasBlanketCategory(ps, "file_write")

		if hasBlanketRead || hasBlanketWrite {
			b.WriteString("; PROJECT FILE READ — blanket: user granted read access to all files\n")
			b.WriteString("(allow file-read*)\n\n")
		} else {
			b.WriteString("; PROJECT FILE READ — scoped to working directory and explicitly granted paths\n")
			b.WriteString("; Working directory — always readable so Claude can see project files\n")
			fmt.Fprintf(&b, "(allow file-read* (subpath %q))\n", cwd)
			for _, fp := range ps.FilePermissions {
				path := fp.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(cwd, path)
				}
				b.WriteString("; Explicitly granted path\n")
				fmt.Fprintf(&b, "(allow file-read* (subpath %q))\n", path)
			}
			ancestors := ancestorLiterals(cwd)
			for _, fp := range ps.FilePermissions {
				path := fp.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(cwd, path)
				}
				ancestors = mergeStringSet(ancestors, ancestorLiterals(path))
			}
			if len(ancestors) > 0 {
				b.WriteString("; Ancestor directories — dyld/node need to lstat each parent for path resolution\n")
				for _, a := range ancestors {
					fmt.Fprintf(&b, "(allow file-read* (literal %q))\n", a)
				}
			}
			b.WriteString("\n")
		}

		// -- File write permissions --
		hasAnyWritePerm := hasBlanketWrite || hasWriteFilePermissions(ps)

		if hasBlanketWrite {
			b.WriteString("; PROJECT FILE WRITE — blanket: user granted write access to all files\n")
			b.WriteString("(allow file-write*)\n\n")
		} else if hasAnyWritePerm {
			b.WriteString("; PROJECT FILE WRITE — scoped to explicitly granted paths only\n")
			for _, fp := range ps.FilePermissions {
				if fp.Access != "write" {
					continue
				}
				path := fp.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(cwd, path)
				}
				b.WriteString("; Explicitly granted write path\n")
				fmt.Fprintf(&b, "(allow file-write* (subpath %q))\n", path)
			}
			b.WriteString("; Working directory .claude/ — settings and hook state\n")
			fmt.Fprintf(&b, "(allow file-write* (subpath %q))\n", filepath.Join(cwd, ".claude"))
			b.WriteString("\n")
		} else {
			b.WriteString("; PROJECT FILE WRITE — denied: no write permissions granted\n")
			b.WriteString("; Only system/temp paths (above) are writable. The working directory is read-only.\n")
			b.WriteString("; This prevents bash commands from writing files even when bash is allowed.\n")
			b.WriteString("; Allow .claude/ for settings and hook state\n")
			fmt.Fprintf(&b, "(allow file-write* (subpath %q))\n", filepath.Join(cwd, ".claude"))
			b.WriteString("\n")
		}
	}

	return b.String()
}

// WrapCommand rewrites the command to run under sandbox-exec.
// It writes the profile to a temp file and prepends sandbox-exec -f <profile>.
func (d *darwinSandbox) WrapCommand(cmd *exec.Cmd, profile string) error {
	// Write profile to a temp file.
	f, err := os.CreateTemp("", "spicebox-sandbox-*.sb")
	if err != nil {
		return fmt.Errorf("create sandbox profile temp file: %w", err)
	}
	if _, err := f.WriteString(profile); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("write sandbox profile: %w", err)
	}
	_ = f.Close()

	// Rewrite the command: sandbox-exec -f <profile> <original command...>
	originalPath := cmd.Path
	originalArgs := cmd.Args // Args[0] is the program name

	cmd.Path = "/usr/bin/sandbox-exec"
	cmd.Args = append([]string{"sandbox-exec", "-f", f.Name()}, originalArgs...)
	// Ensure the original binary is still resolvable.
	_ = originalPath

	return nil
}

// discoverMarketplaceSourcePaths reads ~/.claude/plugins/known_marketplaces.json
// and returns source directory paths that are outside ~/.claude/ (e.g., local
// development marketplaces). These need read access in the sandbox so Claude
// Code can load plugins from them.
func discoverMarketplaceSourcePaths(home string) []string {
	data, err := os.ReadFile(filepath.Join(home, ".claude", "plugins", "known_marketplaces.json"))
	if err != nil {
		return nil
	}

	var marketplaces map[string]struct {
		Source struct {
			Source string `json:"source"`
			Path   string `json:"path"`
		} `json:"source"`
		InstallLocation string `json:"installLocation"`
	}
	if err := json.Unmarshal(data, &marketplaces); err != nil {
		return nil
	}

	claudePrefix := filepath.Join(home, ".claude")
	var paths []string
	seen := map[string]bool{}

	for _, m := range marketplaces {
		// Only care about directory-based marketplaces outside ~/.claude/.
		loc := m.InstallLocation
		if loc == "" {
			loc = m.Source.Path
		}
		if loc == "" || strings.HasPrefix(loc, claudePrefix) {
			continue
		}
		if !seen[loc] {
			paths = append(paths, loc)
			seen[loc] = true
		}
	}

	return paths
}

// hasWriteFilePermissions checks if any FilePermission grants write access.
func hasWriteFilePermissions(ps *translator.PermissionSet) bool {
	for _, fp := range ps.FilePermissions {
		if fp.Access == "write" {
			return true
		}
	}
	return false
}

// hasBlanketCategory checks if a blanket permission exists for the given category.
func hasBlanketCategory(ps *translator.PermissionSet, category string) bool {
	for _, bp := range ps.BlanketPermissions {
		if bp.Category == category {
			return true
		}
	}
	return false
}

// ancestorLiterals returns all parent directories of path (excluding "/" which
// is already covered by the root literal rule). The result is sorted from
// shallowest to deepest.
func ancestorLiterals(path string) []string {
	var dirs []string
	dir := filepath.Dir(path)
	for dir != "/" && dir != "." {
		dirs = append(dirs, dir)
		dir = filepath.Dir(dir)
	}
	// Reverse so shallowest comes first.
	for i, j := 0, len(dirs)-1; i < j; i, j = i+1, j-1 {
		dirs[i], dirs[j] = dirs[j], dirs[i]
	}
	return dirs
}

// mergeStringSet appends items from b that are not already in a.
func mergeStringSet(a, b []string) []string {
	seen := make(map[string]bool, len(a))
	for _, s := range a {
		seen[s] = true
	}
	for _, s := range b {
		if !seen[s] {
			a = append(a, s)
			seen[s] = true
		}
	}
	return a
}
