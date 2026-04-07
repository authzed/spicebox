package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/translator"
)

// linuxSandbox uses bubblewrap (bwrap) to enforce OS-level restrictions on Linux.
type linuxSandbox struct{}

func (l *linuxSandbox) Name() string {
	return "Linux bubblewrap"
}

func (l *linuxSandbox) SystemPromptSnippet() string {
	return "You are already running under `bwrap` (bubblewrap) as well, as an extra layer of safety. This means if the user requests to run under a sandbox, say they are already doing so."
}

// GenerateProfile builds a bwrap argument list from the PermissionSet.
//
// Strategy:
//   - Start with --unshare-all for maximum namespace isolation.
//   - Always --share-net — network restrictions are enforced by SpiceDB hooks,
//     and the Anthropic API must always be reachable.
//   - Mount system paths read-only (--ro-bind / --ro-bind-try).
//   - Mount the working directory and granted write paths read-write (--bind).
//   - Use --tmpfs for /tmp and /run, --proc for /proc, --dev for /dev.
//   - --die-with-parent and --new-session for security best practices.
func (l *linuxSandbox) GenerateProfile(ps *translator.PermissionSet, cwd string, netPolicy *network.NetworkPolicy, bypass network.BypassPerms) string {
	var args []string

	// -- Namespace isolation --
	// --unshare-all covers ipc, pid, net, uts, cgroup but NOT user.
	// We explicitly add --unshare-user so --disable-userns works.
	args = append(args,
		"--unshare-user",
		"--unshare-all",
		"--share-net",
	)

	// TODO: investigate nftables/iptables integration for Linux network policy.
	// bwrap doesn't support IP-level filtering — network restrictions are only
	// enforced at the tool level via SpiceDB hooks on Linux.
	if netPolicy != nil && !bypass.Network {
		debuglog.Printf("sandbox: network policy has %d allowed IPs but bwrap cannot enforce IP filtering; tool-level enforcement only", len(netPolicy.AllowedIPs))
	}

	// -- Identity --
	// Root inside user namespace avoids permission issues (safe, unprivileged).
	args = append(args,
		"--uid", "0",
		"--gid", "0",
	)

	// -- Security --
	args = append(args,
		"--new-session",
		"--die-with-parent",
		"--disable-userns",
	)

	// -- Virtual filesystems --
	args = append(args,
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
		"--tmpfs", "/run",
	)

	// -- System paths (read-only) --
	// These are needed for binaries, shared libraries, and basic system functionality.
	systemPaths := []string{
		"/usr",
		"/etc",
		"/bin",
		"/sbin",
		"/opt",
	}
	for _, p := range systemPaths {
		args = append(args, "--ro-bind-try", p, p)
	}

	// Lib paths vary by distro — use --ro-bind-try so missing ones are skipped.
	libPaths := []string{
		"/lib",
		"/lib64",
		"/lib32",
	}
	for _, p := range libPaths {
		args = append(args, "--ro-bind-try", p, p)
	}

	// Symlinks for merged-usr distros where /bin -> usr/bin etc.
	// The --ro-bind-try above handles the case where these are real directories.
	// If they're symlinks on the host, the ro-bind-try will follow them.

	// -- Home directory paths --
	home, _ := os.UserHomeDir()

	if home != "" {
		// Create an isolated /root or home dir inside the sandbox.
		args = append(args, "--dir", home)

		// Claude state and config dirs — need read/write access.
		claudeDirs := []string{
			filepath.Join(home, ".claude"),
		}
		for _, p := range claudeDirs {
			args = append(args, "--bind-try", p, p)
		}

		// Tooling config dirs — read/write for caches.
		toolingDirs := []string{
			filepath.Join(home, ".config"),
			filepath.Join(home, ".local"),
			filepath.Join(home, ".npm"),
			filepath.Join(home, ".cache"),
		}
		for _, p := range toolingDirs {
			args = append(args, "--bind-try", p, p)
		}

		// Additional read-only home paths.
		readOnlyHomeDirs := []string{
			filepath.Join(home, ".nvm"),
			filepath.Join(home, ".node"),
		}
		for _, p := range readOnlyHomeDirs {
			args = append(args, "--ro-bind-try", p, p)
		}
	}

	// -- File permissions from PermissionSet --
	if bypass.Filesystem {
		args = append(args, "--bind", "/", "/")
	} else {
		hasBlanketRead := hasBlanketCategory(ps, "file_read")
		hasBlanketWrite := hasBlanketCategory(ps, "file_write")

		if hasBlanketWrite {
			// Blanket write implies blanket read — bind the entire filesystem.
			// We re-bind / as read-write. The earlier ro-binds will be superseded
			// by this broader mount.
			args = append(args, "--bind", "/", "/")
		} else if hasBlanketRead {
			// Blanket read — bind the entire filesystem read-only.
			args = append(args, "--ro-bind", "/", "/")
			// Still need the working directory writable.
			args = append(args, "--bind", cwd, cwd)
			// And explicitly granted write paths.
			for _, fp := range ps.FilePermissions {
				if fp.Access != "write" {
					continue
				}
				path := fp.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(cwd, path)
				}
				args = append(args, "--bind", path, path)
			}
		} else {
			// Scoped access — working directory is always readable and writable.
			args = append(args, "--bind", cwd, cwd)

			// Explicitly granted read paths.
			for _, fp := range ps.FilePermissions {
				path := fp.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(cwd, path)
				}
				if fp.Access == "write" {
					args = append(args, "--bind", path, path)
				} else {
					args = append(args, "--ro-bind", path, path)
				}
			}
		}
	}

	// -- Process control --
	args = append(args, "--chdir", cwd)

	// -- Environment --
	// Don't clear env — Claude Code and child tools need PATH, HOME, TERM, etc.
	// The host environment is inherited by default. SpiceDB hooks handle
	// tool-level restrictions rather than environment stripping.

	return strings.Join(args, "\n")
}

// WrapCommand rewrites the command to run under bwrap.
// It writes the profile args to a temp file and uses --args FD to pass them,
// avoiding ARG_MAX issues with long argument lists.
func (l *linuxSandbox) WrapCommand(cmd *exec.Cmd, profile string) error {
	// Write the profile args to a temp file for --args FD.
	f, err := os.CreateTemp("", "spicebox-bwrap-*.args")
	if err != nil {
		return fmt.Errorf("create bwrap args temp file: %w", err)
	}

	// bwrap --args FD expects null-separated arguments.
	argLines := strings.Split(profile, "\n")
	var nullSep []byte
	for _, arg := range argLines {
		if arg == "" {
			continue
		}
		nullSep = append(nullSep, []byte(arg)...)
		nullSep = append(nullSep, 0)
	}

	if _, err := f.Write(nullSep); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("write bwrap args: %w", err)
	}

	// Re-open the file read-only so we can pass it as an FD.
	_ = f.Close()
	argsFile, err := os.Open(f.Name())
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("reopen bwrap args file: %w", err)
	}

	// We need to pass this FD to bwrap. ExtraFiles[0] becomes FD 3.
	if cmd.ExtraFiles == nil {
		cmd.ExtraFiles = []*os.File{}
	}
	fdIndex := len(cmd.ExtraFiles) + 3 // FDs start at 3 after stdin/stdout/stderr
	cmd.ExtraFiles = append(cmd.ExtraFiles, argsFile)

	// Rewrite the command: bwrap --args <FD> -- <original command...>
	originalArgs := cmd.Args

	cmd.Path, err = exec.LookPath("bwrap")
	if err != nil {
		_ = argsFile.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("bwrap not found in PATH: %w", err)
	}

	cmd.Args = append(
		[]string{"bwrap", "--args", fmt.Sprintf("%d", fdIndex), "--"},
		originalArgs...,
	)

	return nil
}
