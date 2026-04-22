package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/authzed/spicebox/internal/config"
	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/hookserver"
	"github.com/authzed/spicebox/internal/lifecycle"
	"github.com/authzed/spicebox/internal/netproxy"
	networkpkg "github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/proxy"
	"github.com/authzed/spicebox/internal/spicedb"
	"github.com/authzed/spicebox/internal/toolkits"
	"github.com/authzed/spicebox/internal/translator"
	"github.com/authzed/spicebox/internal/tui"
	"github.com/authzed/spicebox/internal/ui"
	"golang.org/x/term"
)

// Build-time variables set by goreleaser via ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	arg := os.Args[1]

	switch {
	case arg == "claude":
		runClaude()
	case arg == "claude-agent":
		runClaudeAgent(os.Args[2:])
	case arg == "serve-claude":
		runServeClaude(os.Args[2:])
	case arg == "toolkits":
		runToolkits(os.Args[2:])
	case arg == "version" || arg == "--version" || arg == "-v":
		printVersion()
	case arg == "help" || arg == "--help" || arg == "-h":
		printUsage()
	case strings.HasSuffix(arg, ".spicebox.yaml") || strings.HasSuffix(arg, ".spicebox.yml"):
		runFromConfig(arg)
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", arg)
		printUsage()
		os.Exit(1)
	}
}

func runClaude() {
	m := tui.NewModel()
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("SpiceBox — fine-grained permissions and sandboxing for AI coding and personal agents")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  spicebox <command> [flags]")
	fmt.Println("  spicebox <config.spicebox.yaml>")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  claude         Launch Claude Code with SpiceDB-backed permission control (TUI)")
	fmt.Println("  claude-agent   Wrap any agent built with the Claude Agent SDK")
	fmt.Println("  serve-claude   Run SpiceDB + hook server as a sidecar (no Claude subprocess)")
	fmt.Println("  toolkits       List and inspect available CLI tool knowledge files")
	fmt.Println("  version        Print version information")
	fmt.Println("  help           Show this help message")
	fmt.Println()
	fmt.Println("Examples:")
	fmt.Println("  spicebox claude")
	fmt.Println("  spicebox claude-agent --permissions 'read and write Go files' -- my-agent --flag")
	fmt.Println("  spicebox claude-agent --save myagent.spicebox.yaml -- my-agent")
	fmt.Println("  spicebox myagent.spicebox.yaml")
	fmt.Println("  spicebox serve-claude --port 9090 --permissions 'read Go files, run tests'")
	fmt.Println("  spicebox serve-claude --install-hooks .claude/settings.local.json")
	fmt.Println()
	fmt.Println("Run 'spicebox <command> --help' for command-specific flags.")
}

func printVersion() {
	v := version
	c := commit

	// If not set by ldflags, try to get from Go module debug info.
	if v == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			if info.Main.Version != "" && info.Main.Version != "(devel)" {
				v = info.Main.Version
			}
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" && len(setting.Value) >= 7 {
					c = setting.Value[:7]
				}
				if setting.Key == "vcs.time" {
					date = setting.Value
				}
				if setting.Key == "vcs.modified" && setting.Value == "true" {
					c += "-dirty"
				}
			}
		}
	} else if len(c) > 7 {
		c = c[:7]
	}

	fmt.Printf("spicebox %s (commit: %s, built: %s)\n", v, c, date)
}

func runToolkits(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: spicebox toolkits <list|show> [name]")
		os.Exit(1)
	}

	all, err := toolkits.LoadAll(toolkits.UserToolkitsDir())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading toolkits: %v\n", err)
		os.Exit(1)
	}

	switch args[0] {
	case "list":
		for _, tk := range all {
			fmt.Printf("%-12s [%s]  %s\n", tk.Name, tk.Source, tk.Description)
		}
	case "show":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: spicebox toolkits show <name>")
			os.Exit(1)
		}
		name := args[1]
		for _, tk := range all {
			if tk.Name == name {
				fmt.Printf("---\nname: %s\ntriggers: %s\ndescription: %s\nsource: %s\n---\n\n%s\n", tk.Name, strings.Join(tk.Triggers, ", "), tk.Description, tk.Source, tk.Body)
				return
			}
		}
		fmt.Fprintf(os.Stderr, "Toolkit %q not found\n", name)
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "Unknown toolkits subcommand: %s\n", args[0])
		os.Exit(1)
	}
}

func printClaudeAgentUsage() {
	fmt.Fprintln(os.Stderr, "Usage: spicebox claude-agent [flags] -- command [args...]")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Flags:")
	fmt.Fprintln(os.Stderr, "  --permissions TEXT        Permission description (prompted if omitted)")
	fmt.Fprintln(os.Stderr, "  --permissions-file PATH   File containing permission description")
	fmt.Fprintln(os.Stderr, "  --upstream URL            Upstream API URL (default: https://api.anthropic.com)")
	fmt.Fprintln(os.Stderr, "  --non-interactive         No prompts; requires --permissions or --permissions-file")
	fmt.Fprintln(os.Stderr, "  --save PATH               Save config to a .spicebox.yaml file after setup")
	fmt.Fprintln(os.Stderr, "  --allowed-hosts HOSTS       Comma-separated additional allowed hostnames")
	fmt.Fprintln(os.Stderr, "  --deny-hosts HOSTS           Comma-separated hostnames to remove from defaults")
	fmt.Fprintln(os.Stderr, "  --allow-mcp-network          Auto-discover MCP server domains and allow their IPs")
	fmt.Fprintln(os.Stderr, "  --dangerous-bypass-perms X   Bypass enforcement (comma-separated: network,filesystem,toolcalls)")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Config file:")
	fmt.Fprintln(os.Stderr, "  Use --save to generate a .spicebox.yaml, then run it directly:")
	fmt.Fprintln(os.Stderr, "    spicebox myagent.spicebox.yaml")
}

// runFromConfig loads a .spicebox.yaml and delegates to the appropriate runner.
func runFromConfig(path string) {
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		os.Exit(1)
	}

	// Build args as if the user had typed the claude-agent command.
	var args []string
	if cfg.Permissions != "" {
		args = append(args, "--permissions", cfg.Permissions)
	}
	if cfg.Upstream != "" {
		args = append(args, "--upstream", cfg.Upstream)
	}
	if cfg.NonInteractive {
		args = append(args, "--non-interactive")
	}
	args = append(args, "--")
	args = append(args, cfg.Command...)

	switch cfg.Type {
	case "claude-agent-sdk":
		runClaudeAgent(args)
	default:
		fmt.Fprintf(os.Stderr, "Unsupported agent type: %s\n", cfg.Type)
		os.Exit(1)
	}
}

// bufferedWriter captures output until released, then passes through.
type bufferedWriter struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	target   io.Writer
	released bool
}

func newBufferedWriter(target io.Writer) *bufferedWriter {
	return &bufferedWriter{target: target}
}

func (w *bufferedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.released {
		return w.target.Write(p)
	}
	return w.buf.Write(p)
}

// Release flushes buffered content and switches to pass-through.
func (w *bufferedWriter) Release() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.target.Write(w.buf.Bytes()); err != nil {
		debuglog.Printf("bufferedWriter.Release: %v", err)
	}
	w.buf.Reset()
	w.released = true
}

func runClaudeAgent(args []string) {
	// Parse flags manually to support -- separator.
	var permissions, permissionsFile, upstream, savePath string
	var dangerousBypassPerms string
	var nonInteractive bool
	var noToolkits bool
	var forceToolkitNames []string
	upstream = "https://api.anthropic.com"

	var cmdArgs []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--help" || args[i] == "-h":
			printClaudeAgentUsage()
			os.Exit(0)
		case args[i] == "--":
			cmdArgs = args[i+1:]
			i = len(args) // break
		case args[i] == "--permissions" && i+1 < len(args):
			i++
			permissions = args[i]
		case strings.HasPrefix(args[i], "--permissions="):
			permissions = strings.TrimPrefix(args[i], "--permissions=")
		case args[i] == "--permissions-file" && i+1 < len(args):
			i++
			permissionsFile = args[i]
		case strings.HasPrefix(args[i], "--permissions-file="):
			permissionsFile = strings.TrimPrefix(args[i], "--permissions-file=")
		case args[i] == "--upstream" && i+1 < len(args):
			i++
			upstream = args[i]
		case strings.HasPrefix(args[i], "--upstream="):
			upstream = strings.TrimPrefix(args[i], "--upstream=")
		case args[i] == "--save" && i+1 < len(args):
			i++
			savePath = args[i]
		case strings.HasPrefix(args[i], "--save="):
			savePath = strings.TrimPrefix(args[i], "--save=")
		case args[i] == "--non-interactive":
			nonInteractive = true
		case args[i] == "--allowed-hosts" && i+1 < len(args),
			args[i] == "--deny-hosts" && i+1 < len(args):
			i++ // consume value; network policy flags ignored in agent mode
		case strings.HasPrefix(args[i], "--allowed-hosts="),
			strings.HasPrefix(args[i], "--deny-hosts="):
			// network policy flags ignored in agent mode
		case args[i] == "--allow-mcp-network":
			// network policy flags ignored in agent mode
		case args[i] == "--dangerous-bypass-perms" && i+1 < len(args):
			i++
			dangerousBypassPerms = args[i]
		case strings.HasPrefix(args[i], "--dangerous-bypass-perms="):
			dangerousBypassPerms = strings.TrimPrefix(args[i], "--dangerous-bypass-perms=")
		case args[i] == "--no-toolkits":
			noToolkits = true
		case args[i] == "--toolkit" && i+1 < len(args):
			i++
			forceToolkitNames = append(forceToolkitNames, args[i])
		case strings.HasPrefix(args[i], "--toolkit="):
			forceToolkitNames = append(forceToolkitNames, strings.TrimPrefix(args[i], "--toolkit="))
		default:
			// First non-flag argument starts the command.
			cmdArgs = args[i:]
			i = len(args)
		}
	}

	if len(cmdArgs) == 0 {
		printClaudeAgentUsage()
		os.Exit(1)
	}

	permDesc := permissions
	if permDesc == "" && permissionsFile != "" {
		data, err := os.ReadFile(permissionsFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading permissions file: %v\n", err)
			os.Exit(1)
		}
		permDesc = string(data)
	}
	if permDesc == "" {
		if nonInteractive {
			fmt.Fprintln(os.Stderr, "Error: --permissions or --permissions-file is required in non-interactive mode")
			os.Exit(1)
		}
		// Show TUI prompt for permission input.
		entered, err := ui.PromptPermissions("")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		permDesc = entered
	}

	interactive := !nonInteractive && term.IsTerminal(int(os.Stderr.Fd()))

	cwd, _ := os.Getwd()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var cleaned int32

	cleanup := func(srv *spicedb.Server, proxySrv *proxy.Server) {
		if !atomic.CompareAndSwapInt32(&cleaned, 0, 1) {
			return
		}
		if proxySrv != nil {
			shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer shutCancel()
			if err := proxySrv.Stop(shutCtx); err != nil {
				debuglog.Printf("cleanup: failed to stop proxy: %v", err)
			}
		}
		if srv != nil {
			srv.Stop()
		}
	}

	// --- Step 1: Start SpiceDB ---
	var spiceSrv *spicedb.Server
	{
		spin := startStep(interactive, "Starting SpiceDB...")
		var err error
		spiceSrv, err = spicedb.StartServer(ctx)
		if err != nil {
			finishStep(spin, interactive, "", "SpiceDB failed: "+err.Error())
			os.Exit(1)
		}
		finishStep(spin, interactive, "SpiceDB ready", "")
	}

	// --- Step 2: Start proxy, launch agent, wait for tools ---
	toolsCh := make(chan []proxy.ToolDef, 1)
	permsDoneCh := make(chan error, 1)

	var approver *proxy.Approver
	if interactive {
		approver = proxy.NewApprover()
	}

	onToolsDiscovered := func(tools []proxy.ToolDef) error {
		toolsCh <- tools
		return <-permsDoneCh
	}

	proxySrv, err := proxy.Start(proxy.Config{
		Client:            spiceSrv.Client,
		CWD:               cwd,
		Upstream:          upstream,
		Approver:          approver,
		OnToolsDiscovered: onToolsDiscovered,
	})
	if err != nil {
		cleanup(spiceSrv, nil)
		fmt.Fprintf(os.Stderr, "Error starting proxy: %v\n", err)
		os.Exit(1)
	}

	// Handle signals.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cleanup(spiceSrv, proxySrv)
		os.Exit(0)
	}()

	// Launch child process with buffered output during setup.
	ui.LogStep(fmt.Sprintf("Launching agent: %s", strings.Join(cmdArgs, " ")))

	stdoutBuf := newBufferedWriter(os.Stdout)
	stderrBuf := newBufferedWriter(os.Stderr)

	child := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...)
	child.Stdout = stdoutBuf
	child.Stderr = stderrBuf
	child.Env = append(os.Environ(), "ANTHROPIC_BASE_URL="+proxySrv.BaseURL())

	if err := child.Start(); err != nil {
		cleanup(spiceSrv, proxySrv)
		fmt.Fprintf(os.Stderr, "Error starting command: %v\n", err)
		os.Exit(1)
	}

	// Wait for tools from the agent's first API call.
	var tools []proxy.ToolDef
	{
		spin := startStep(interactive, "Waiting for agent's first API call...")
		tools = <-toolsCh
		finishStep(spin, interactive, fmt.Sprintf("Discovered %d tools from agent", len(tools)), "")
	}

	for _, t := range tools {
		detail := t.Name
		if t.Description != "" {
			detail += " — " + t.Description
		}
		ui.LogInfo("• " + detail)
	}

	// --- Step 3: Translate permissions ---
	fmt.Fprintf(os.Stderr, "\n")
	ui.LogInfo(fmt.Sprintf("Permission request: %q", permDesc))
	fmt.Fprintf(os.Stderr, "\n")

	var toolList strings.Builder
	for _, t := range tools {
		fmt.Fprintf(&toolList, "- %s", t.Name)
		if t.Description != "" {
			fmt.Fprintf(&toolList, ": %s", t.Description)
		}
		toolList.WriteByte('\n')
	}
	augmented := permDesc
	if toolList.Len() > 0 {
		augmented += "\n\nAvailable tools in this agent:\n" + toolList.String()
	}

	// Load and match toolkits.
	var tkContexts []translator.ToolkitContext
	if !noToolkits {
		allToolkits, tkErr := toolkits.LoadAll(toolkits.UserToolkitsDir())
		if tkErr != nil {
			ui.LogWarn("Failed to load toolkits: " + tkErr.Error())
		} else {
			var matched []*toolkits.Toolkit
			if len(forceToolkitNames) > 0 {
				nameMap := make(map[string]*toolkits.Toolkit)
				for _, tk := range allToolkits {
					nameMap[tk.Name] = tk
				}
				for _, name := range forceToolkitNames {
					if tk, ok := nameMap[name]; ok {
						matched = append(matched, tk)
					} else {
						ui.LogWarn("Unknown toolkit: " + name)
					}
				}
			} else {
				matched, _ = toolkits.Match(ctx, permDesc, allToolkits)
			}
			for _, tk := range matched {
				tkContexts = append(tkContexts, translator.ToolkitContext{Name: tk.Name, Body: tk.Body})
			}
			if len(matched) > 0 {
				names := make([]string, len(matched))
				for i, tk := range matched {
					names[i] = tk.Name
				}
				ui.LogInfo("Matched toolkits: " + strings.Join(names, ", "))
			}
		}
	}

	var result *translator.TranslateResult
	{
		spin := startStep(interactive, "Translating permissions...")
		result, err = translator.TranslateSimple(ctx, augmented, cwd, tkContexts)
		if err != nil {
			finishStep(spin, interactive, "", "Translation failed: "+err.Error())
			permsDoneCh <- fmt.Errorf("translate: %w", err)
			if err := child.Wait(); err != nil {
				debuglog.Printf("child.Wait: %v", err)
			}
			cleanup(spiceSrv, proxySrv)
			os.Exit(1)
		}
		finishStep(spin, interactive, "Permissions translated", "")
	}

	if psJSON, err := json.MarshalIndent(result.Permissions, "  ", "  "); err == nil {
		debuglog.Printf("Translated permissions:\n  %s", string(psJSON))
	}

	// --- Step 4: Permission selection ---
	ps := result.Permissions
	items := ui.PermissionSetToItems(ps)

	if interactive && len(items) > 0 {
		fmt.Fprintf(os.Stderr, "\n")
		selected, err := ui.SelectPermissions(items)
		if err != nil {
			permsDoneCh <- fmt.Errorf("cancelled")
			if err := child.Process.Kill(); err != nil {
				debuglog.Printf("child.Kill: %v", err)
			}
			if err := child.Wait(); err != nil {
				debuglog.Printf("child.Wait: %v", err)
			}
			cleanup(spiceSrv, proxySrv)
			fmt.Fprintln(os.Stderr, "Cancelled.")
			os.Exit(1)
		}
		ps = ui.ApplySelections(ps, selected)
	} else {
		for _, item := range items {
			ui.LogInfo("✓ " + item.Label)
		}
	}

	// --- Step 4.5: Save config if --save was specified ---
	if savePath != "" {
		cfg := &config.SpiceboxConfig{
			Type:        "claude-agent-sdk",
			Permissions: permDesc,
			Command:     cmdArgs,
		}
		if upstream != "https://api.anthropic.com" {
			cfg.Upstream = upstream
		}
		if nonInteractive {
			cfg.NonInteractive = true
		}
		if err := config.Save(savePath, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to save config: %v\n", err)
		} else {
			ui.LogStep(fmt.Sprintf("Saved config to %s", savePath))
		}
	}

	// Materialize snapshot-existing file permissions (walks the filesystem to
	// convert snapshot_existing=true into an explicit paths-kind exclusion).
	materializedPS, materializeWarnings, err := translator.Materialize(ctx, ps, cwd, translator.DefaultMaterializeOptions())
	if err != nil {
		permsDoneCh <- fmt.Errorf("materialize permissions: %w", err)
		if waitErr := child.Wait(); waitErr != nil {
			debuglog.Printf("child.Wait: %v", waitErr)
		}
		cleanup(spiceSrv, proxySrv)
		fmt.Fprintf(os.Stderr, "Error materializing permissions: %v\n", err)
		os.Exit(1)
	}
	ps = materializedPS
	for _, w := range materializeWarnings {
		ui.LogWarn(w)
	}

	// --- Step 5: Write relationships to SpiceDB ---
	rels := translator.PermissionSetToRelationships(ps)
	for _, r := range rels {
		subject := "session:current"
		if r.SubjectType != "" {
			subject = r.SubjectType + ":" + r.SubjectID
		}
		if r.CaveatName != "" {
			debuglog.Printf("  %s:%s#%s@%s [%s %v]",
				r.ResourceType, r.ResourceID, r.Relation, subject, r.CaveatName, r.CaveatContext)
		} else {
			debuglog.Printf("  %s:%s#%s@%s",
				r.ResourceType, r.ResourceID, r.Relation, subject)
		}
	}
	if err := spicedb.WriteRelationships(ctx, spiceSrv.Client, rels); err != nil {
		permsDoneCh <- fmt.Errorf("write relationships: %w", err)
		if waitErr := child.Wait(); waitErr != nil {
			debuglog.Printf("child.Wait: %v", waitErr)
		}
		cleanup(spiceSrv, proxySrv)
		fmt.Fprintf(os.Stderr, "Error writing relationships: %v\n", err)
		os.Exit(1)
	}

	ui.LogStep(fmt.Sprintf("Wrote %d permission relationships — agent running", len(rels)))

	// --- Parse bypass perms ---
	bypass, err := networkpkg.ParseBypassPerms(dangerousBypassPerms)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		cleanup(spiceSrv, proxySrv)
		os.Exit(1)
	}

	if bypass.ToolCalls {
		debuglog.Printf("WARNING: --dangerous-bypass-perms=toolcalls in agent mode is not yet implemented")
	}

	// --- Network policy ---
	// Network policy enforcement is not supported in agent mode: the child
	// process is already running so we cannot retroactively set HTTPS_PROXY.
	// The network filtering proxy is used in `claude` and `serve-claude` modes.
	if !bypass.Network {
		ui.LogWarn("Network policy is not enforced in agent mode (not yet supported)")
	}

	fmt.Fprintf(os.Stderr, "\n")

	// Unblock the proxy and release buffered agent output.
	permsDoneCh <- nil
	stdoutBuf.Release()
	stderrBuf.Release()

	// --- Wait for child to finish ---
	err = child.Wait()
	cleanup(spiceSrv, proxySrv)

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "Error running command: %v\n", err)
		os.Exit(1)
	}
}

func printServeClaudeUsage() {
	fmt.Fprintln(os.Stderr, "Usage: spicebox serve-claude [flags]")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Run the SpiceDB engine and hook server as a standalone sidecar.")
	fmt.Fprintln(os.Stderr, "Claude Code connects to it via an HTTP hook in your settings.")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Flags:")
	fmt.Fprintln(os.Stderr, "  --port PORT                Listen port for the hook server (default: 9090)")
	fmt.Fprintln(os.Stderr, "  --permissions TEXT          Permission description")
	fmt.Fprintln(os.Stderr, "  --permissions-file PATH    File containing permission description")
	fmt.Fprintln(os.Stderr, "  --install-hooks PATH       Write hook config into the given settings JSON file")
	fmt.Fprintln(os.Stderr, "  --allowed-hosts HOSTS       Comma-separated additional allowed hostnames")
	fmt.Fprintln(os.Stderr, "  --deny-hosts HOSTS           Comma-separated hostnames to remove from defaults")
	fmt.Fprintln(os.Stderr, "  --allow-mcp-network          Auto-discover MCP server domains and allow their IPs")
	fmt.Fprintln(os.Stderr, "  --dangerous-bypass-perms X   Bypass enforcement (comma-separated: network,filesystem,toolcalls)")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "If --permissions is omitted, an interactive prompt is shown.")
	fmt.Fprintln(os.Stderr, "If --install-hooks is omitted, the required JSON snippet is printed for you to add manually.")
}

func runServeClaude(args []string) {
	var permissions, permissionsFile, installHooksPath string
	var allowedHosts, denyHosts, dangerousBypassPerms string
	var allowMCPNetwork bool
	var noToolkits bool
	var forceToolkitNames []string
	port := 9090

	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--help" || args[i] == "-h":
			printServeClaudeUsage()
			os.Exit(0)
		case args[i] == "--port" && i+1 < len(args):
			i++
			if _, err := fmt.Sscanf(args[i], "%d", &port); err != nil {
				fmt.Fprintf(os.Stderr, "Invalid port: %s\n", args[i])
				os.Exit(1)
			}
		case strings.HasPrefix(args[i], "--port="):
			val := strings.TrimPrefix(args[i], "--port=")
			if _, err := fmt.Sscanf(val, "%d", &port); err != nil {
				fmt.Fprintf(os.Stderr, "Invalid port: %s\n", val)
				os.Exit(1)
			}
		case args[i] == "--permissions" && i+1 < len(args):
			i++
			permissions = args[i]
		case strings.HasPrefix(args[i], "--permissions="):
			permissions = strings.TrimPrefix(args[i], "--permissions=")
		case args[i] == "--permissions-file" && i+1 < len(args):
			i++
			permissionsFile = args[i]
		case strings.HasPrefix(args[i], "--permissions-file="):
			permissionsFile = strings.TrimPrefix(args[i], "--permissions-file=")
		case args[i] == "--install-hooks" && i+1 < len(args):
			i++
			installHooksPath = args[i]
		case strings.HasPrefix(args[i], "--install-hooks="):
			installHooksPath = strings.TrimPrefix(args[i], "--install-hooks=")
		case args[i] == "--allowed-hosts" && i+1 < len(args):
			i++
			allowedHosts = args[i]
		case strings.HasPrefix(args[i], "--allowed-hosts="):
			allowedHosts = strings.TrimPrefix(args[i], "--allowed-hosts=")
		case args[i] == "--deny-hosts" && i+1 < len(args):
			i++
			denyHosts = args[i]
		case strings.HasPrefix(args[i], "--deny-hosts="):
			denyHosts = strings.TrimPrefix(args[i], "--deny-hosts=")
		case args[i] == "--allow-mcp-network":
			allowMCPNetwork = true
		case args[i] == "--dangerous-bypass-perms" && i+1 < len(args):
			i++
			dangerousBypassPerms = args[i]
		case strings.HasPrefix(args[i], "--dangerous-bypass-perms="):
			dangerousBypassPerms = strings.TrimPrefix(args[i], "--dangerous-bypass-perms=")
		case args[i] == "--no-toolkits":
			noToolkits = true
		case args[i] == "--toolkit" && i+1 < len(args):
			i++
			forceToolkitNames = append(forceToolkitNames, args[i])
		case strings.HasPrefix(args[i], "--toolkit="):
			forceToolkitNames = append(forceToolkitNames, strings.TrimPrefix(args[i], "--toolkit="))
		default:
			fmt.Fprintf(os.Stderr, "Unknown flag: %s\n\n", args[i])
			printServeClaudeUsage()
			os.Exit(1)
		}
	}

	// Resolve permission description.
	permDesc := permissions
	if permDesc == "" && permissionsFile != "" {
		data, err := os.ReadFile(permissionsFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading permissions file: %v\n", err)
			os.Exit(1)
		}
		permDesc = string(data)
	}
	if permDesc == "" {
		entered, err := ui.PromptPermissions("")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		permDesc = entered
	}

	interactive := term.IsTerminal(int(os.Stderr.Fd()))
	cwd, _ := os.Getwd()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// --- Step 1: Start SpiceDB ---
	var spiceSrv *spicedb.Server
	{
		spin := startStep(interactive, "Starting SpiceDB...")
		var err error
		spiceSrv, err = spicedb.StartServer(ctx)
		if err != nil {
			finishStep(spin, interactive, "", "SpiceDB failed: "+err.Error())
			os.Exit(1)
		}
		finishStep(spin, interactive, "SpiceDB ready", "")
	}

	// --- Step 2: Translate permissions ---
	fmt.Fprintf(os.Stderr, "\n")
	ui.LogInfo(fmt.Sprintf("Permission request: %q", permDesc))
	fmt.Fprintf(os.Stderr, "\n")

	// Load and match toolkits.
	var tkContexts []translator.ToolkitContext
	if !noToolkits {
		allToolkits, tkErr := toolkits.LoadAll(toolkits.UserToolkitsDir())
		if tkErr != nil {
			ui.LogWarn("Failed to load toolkits: " + tkErr.Error())
		} else {
			var matched []*toolkits.Toolkit
			if len(forceToolkitNames) > 0 {
				nameMap := make(map[string]*toolkits.Toolkit)
				for _, tk := range allToolkits {
					nameMap[tk.Name] = tk
				}
				for _, name := range forceToolkitNames {
					if tk, ok := nameMap[name]; ok {
						matched = append(matched, tk)
					} else {
						ui.LogWarn("Unknown toolkit: " + name)
					}
				}
			} else {
				matched, _ = toolkits.Match(ctx, permDesc, allToolkits)
			}
			for _, tk := range matched {
				tkContexts = append(tkContexts, translator.ToolkitContext{Name: tk.Name, Body: tk.Body})
			}
			if len(matched) > 0 {
				names := make([]string, len(matched))
				for i, tk := range matched {
					names[i] = tk.Name
				}
				ui.LogInfo("Matched toolkits: " + strings.Join(names, ", "))
			}
		}
	}

	var result *translator.TranslateResult
	{
		spin := startStep(interactive, "Translating permissions...")
		var err error
		result, err = translator.TranslateSimple(ctx, permDesc, cwd, tkContexts)
		if err != nil {
			finishStep(spin, interactive, "", "Translation failed: "+err.Error())
			spiceSrv.Stop()
			os.Exit(1)
		}
		finishStep(spin, interactive, "Permissions translated", "")
	}

	if psJSON, err := json.MarshalIndent(result.Permissions, "  ", "  "); err == nil {
		debuglog.Printf("Translated permissions:\n  %s", string(psJSON))
	}

	// --- Step 3: Permission selection ---
	ps := result.Permissions
	items := ui.PermissionSetToItems(ps)

	if interactive && len(items) > 0 {
		fmt.Fprintf(os.Stderr, "\n")
		selected, err := ui.SelectPermissions(items)
		if err != nil {
			spiceSrv.Stop()
			fmt.Fprintln(os.Stderr, "Cancelled.")
			os.Exit(1)
		}
		ps = ui.ApplySelections(ps, selected)
	} else {
		for _, item := range items {
			ui.LogInfo("✓ " + item.Label)
		}
	}

	// Materialize snapshot-existing file permissions.
	materializedPS, materializeWarnings, err := translator.Materialize(ctx, ps, cwd, translator.DefaultMaterializeOptions())
	if err != nil {
		spiceSrv.Stop()
		fmt.Fprintf(os.Stderr, "Error materializing permissions: %v\n", err)
		os.Exit(1)
	}
	ps = materializedPS
	for _, w := range materializeWarnings {
		ui.LogWarn(w)
	}

	// --- Step 4: Write relationships to SpiceDB ---
	rels := translator.PermissionSetToRelationships(ps)
	if err := spicedb.WriteRelationships(ctx, spiceSrv.Client, rels); err != nil {
		spiceSrv.Stop()
		fmt.Fprintf(os.Stderr, "Error writing relationships: %v\n", err)
		os.Exit(1)
	}
	ui.LogStep(fmt.Sprintf("Wrote %d permission relationships", len(rels)))

	// --- Parse bypass perms ---
	bypass, err := networkpkg.ParseBypassPerms(dangerousBypassPerms)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		spiceSrv.Stop()
		os.Exit(1)
	}

	// --- Build network policy ---
	var netPolicy *networkpkg.NetworkPolicy
	if !bypass.Network {
		var extra, deny []string
		if allowedHosts != "" {
			extra = strings.Split(allowedHosts, ",")
		}
		if denyHosts != "" {
			deny = strings.Split(denyHosts, ",")
		}
		var policyErr error
		netPolicy, policyErr = networkpkg.GeneratePolicy(extra, deny, cwd)
		if policyErr != nil {
			ui.LogWarn("Network policy generation failed: " + policyErr.Error())
		} else if allowMCPNetwork {
			mcpInfo := translator.DiscoverMCPs(cwd)
			if len(mcpInfo.ServerNames) > 0 {
				if mcpErr := netPolicy.AddMCPServerHosts(mcpInfo.ServerNames, cwd); mcpErr != nil {
					ui.LogWarn("MCP network resolution failed: " + mcpErr.Error())
				}
				ui.LogStep(fmt.Sprintf("Network policy: %s (including %d MCP servers)", netPolicy.Describe(), len(mcpInfo.ServerNames)))
			} else {
				ui.LogStep(fmt.Sprintf("Network policy: %s", netPolicy.Describe()))
			}
		} else {
			ui.LogStep(fmt.Sprintf("Network policy: %s", netPolicy.Describe()))
		}
	}

	// --- Step 5a: Start filtering network proxy ---
	var filterProxy *netproxy.Server
	if netPolicy != nil {
		var proxyErr error
		filterProxy, proxyErr = netproxy.Start(netPolicy.AllowedHosts, netPolicy.HostReasons)
		if proxyErr != nil {
			ui.LogWarn("Network proxy failed to start: " + proxyErr.Error())
		} else {
			ui.LogStep(fmt.Sprintf("Network filtering proxy on %s", filterProxy.URL()))
		}
	}

	// --- Step 5b: Start hook server on fixed port ---
	hookSrv, err := hookserver.StartOnPort(spiceSrv.Client, cwd, nil, port, hookserver.WithBypassToolCalls(bypass.ToolCalls))
	if err != nil {
		if filterProxy != nil {
			filterProxy.Stop()
		}
		spiceSrv.Stop()
		fmt.Fprintf(os.Stderr, "Error starting hook server: %v\n", err)
		os.Exit(1)
	}

	hookURL := fmt.Sprintf("http://localhost:%d/check", hookSrv.Port)

	// --- Step 6: Install hooks or print config snippet ---
	hooksJSON := lifecycle.HooksConfigSnippet(hookURL)

	if installHooksPath != "" {
		if err := lifecycle.InstallHooksConfig(installHooksPath, hookURL); err != nil {
			fmt.Fprintf(os.Stderr, "Error installing hooks: %v\n", err)
			fmt.Fprintf(os.Stderr, "\nYou can add this manually instead:\n\n%s\n", hooksJSON)
		} else {
			ui.LogStep(fmt.Sprintf("Hooks installed into %s", installHooksPath))
		}
	} else {
		fmt.Fprintf(os.Stderr, "\n")
		ui.LogStep("Add this to your Claude Code settings to connect:")
		fmt.Fprintf(os.Stderr, "\n%s\n\n", hooksJSON)
		ui.LogInfo("Settings locations: .claude/settings.json, .claude/settings.local.json, or ~/.claude/settings.json")
		ui.LogInfo("Or re-run with: --install-hooks .claude/settings.local.json")
	}

	fmt.Fprintf(os.Stderr, "\n")
	ui.LogStep(fmt.Sprintf("Hook server listening on %s", hookURL))
	if filterProxy != nil {
		ui.LogStep(fmt.Sprintf("Network filtering proxy on %s", filterProxy.URL()))
		ui.LogInfo("Set these env vars on your Claude Code process:")
		ui.LogInfo(fmt.Sprintf("  HTTPS_PROXY=%s HTTP_PROXY=%s", filterProxy.URL(), filterProxy.URL()))
	}
	ui.LogInfo("Press Ctrl+C to stop")
	fmt.Fprintf(os.Stderr, "\n")

	// Block until signal.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	fmt.Fprintf(os.Stderr, "\nShutting down...\n")
	if filterProxy != nil {
		filterProxy.Stop()
	}
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shutCancel()
	if err := hookSrv.Stop(shutCtx); err != nil {
		debuglog.Printf("shutdown: failed to stop hook server: %v", err)
	}
	spiceSrv.Stop()

	// If we installed hooks, try to clean up.
	if installHooksPath != "" {
		if err := lifecycle.UninstallHooksConfig(installHooksPath, hookURL); err != nil {
			ui.LogWarn(fmt.Sprintf("Failed to remove hooks from %s: %v", installHooksPath, err))
		} else {
			ui.LogStep(fmt.Sprintf("Removed hooks from %s", installHooksPath))
		}
	}
}

// startStep begins a spinner (interactive) or logs a step (non-interactive).
func startStep(interactive bool, msg string) *ui.Spinner {
	if interactive {
		return ui.StartSpinner(msg)
	}
	ui.LogStep(msg)
	return nil
}

// finishStep completes a step with success or failure message.
func finishStep(spin *ui.Spinner, interactive bool, successMsg, failMsg string) {
	if interactive && spin != nil {
		if failMsg != "" {
			spin.StopFail(failMsg)
		} else {
			spin.Stop(successMsg)
		}
	} else if !interactive {
		if failMsg != "" {
			fmt.Fprintf(os.Stderr, "  ✗ %s\n", failMsg)
		} else if successMsg != "" {
			ui.LogStep(successMsg)
		}
	}
}
