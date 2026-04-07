package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	authzed "github.com/authzed/authzed-go/v1"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/toolkits"
	"github.com/authzed/spicebox/internal/lifecycle"
	"github.com/authzed/spicebox/internal/netproxy"
	"github.com/authzed/spicebox/internal/network"
	"github.com/authzed/spicebox/internal/sandbox"
	"github.com/authzed/spicebox/internal/translator"
)

// Screen states.
type screen int

const (
	screenInput screen = iota
	screenProcessing
	screenConfirm
	screenSetup
	screenRunning
	screenDone
	screenError
)

// Messages.
type (
	submitPermissionsMsg    string
	mcpServersIdentifiedMsg struct {
		servers []string
		err     error
	}
)

type mcpToolsDiscoveredMsg struct {
	tools []translator.MCPTool
	err   error
}
type translationDoneMsg struct {
	result *translator.TranslateResult
	err    error
}
type setupDoneMsg struct {
	err         error
	proxyURL    string
	filterProxy *netproxy.Server
}

// Model is the root Bubble Tea model.
type Model struct {
	screen          screen
	input           inputModel
	processing      processingModel
	confirm         confirmModel
	running         runningModel
	orchestrator    *lifecycle.Orchestrator
	spiceClient     *authzed.Client
	permissions     *translator.PermissionSet
	mcpInfo         *translator.MCPInfo
	sandbox         sandbox.Sandbox
	sandboxProfile  string
	netPolicy       *network.NetworkPolicy
	proxyURL        string // filtering proxy URL for HTTPS_PROXY
	filterProxy     *netproxy.Server
	allToolkits     []*toolkits.Toolkit
	userDescription string
	cwd             string
	err             error
}

// NewModel creates the root model.
func NewModel() Model {
	cwd, _ := os.Getwd()

	// Read SECUREAGENTS.md if it exists in the current directory.
	var initialPrompt string
	if data, err := os.ReadFile(filepath.Join(cwd, "SECUREAGENTS.md")); err == nil {
		initialPrompt = strings.TrimSpace(string(data))
	}

	// Build default network policy for the current working directory.
	netPolicy, _ := network.GeneratePolicy(nil, nil, cwd)

	// Load toolkits at startup for the TUI.
	allToolkits, _ := toolkits.LoadAll(toolkits.UserToolkitsDir())

	return Model{
		screen:       screenInput,
		input:        newInputModel(initialPrompt, cwd),
		processing:   newProcessingModel(),
		running:      newRunningModel(),
		orchestrator: lifecycle.NewOrchestrator(cwd),
		mcpInfo:      translator.DiscoverMCPs(cwd),
		sandbox:      sandbox.New(),
		netPolicy:    netPolicy,
		allToolkits:  allToolkits,
		cwd:          cwd,
	}
}

func (m Model) Init() tea.Cmd {
	return m.input.textarea.Focus()
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if m.screen == screenError {
			return m, tea.Quit
		}
		if msg.String() == "ctrl+c" && m.screen != screenRunning {
			m.stopFilterProxy()
			m.orchestrator.Cleanup()
			return m, tea.Quit
		}

	case submitPermissionsMsg:
		m.screen = screenProcessing
		m.userDescription = string(msg)
		m.processing.prompt = string(msg)

		// If MCP servers are configured, start with server identification.
		if m.mcpInfo != nil && len(m.mcpInfo.ServerNames) > 0 {
			m.processing.AddStep("Identifying referenced MCP servers...")
			return m, tea.Batch(
				m.processing.spinner.Tick,
				m.identifyMCPServers(string(msg)),
			)
		}
		// No MCP servers configured — skip to translation.
		m.processing.AddStep("Translating permissions via Claude...")
		return m, tea.Batch(
			m.processing.spinner.Tick,
			m.translatePermissions(string(msg)),
		)

	case mcpServersIdentifiedMsg:
		if msg.err != nil || len(msg.servers) == 0 {
			// Skip tool discovery, proceed to translation.
			m.processing.AddStep("Translating permissions via Claude...")
			return m, m.translatePermissions(m.userDescription)
		}
		var serverList string
		if len(msg.servers) <= 3 {
			serverList = strings.Join(msg.servers, ", ")
		} else {
			serverList = strings.Join(msg.servers[:3], ", ") + ", ..."
		}
		m.processing.AddStep(fmt.Sprintf("Discovering tools from %d MCP server(s): %s", len(msg.servers), serverList))
		return m, m.discoverMCPTools(msg.servers)

	case mcpToolsDiscoveredMsg:
		if msg.err == nil && len(msg.tools) > 0 {
			m.mcpInfo.DiscoveredTools = msg.tools
		}
		m.processing.AddStep("Translating permissions via Claude...")
		return m, m.translatePermissions(m.userDescription)

	case translationDoneMsg:
		if msg.err != nil {
			m.err = msg.err
			m.screen = screenError
			m.orchestrator.Cleanup()
			return m, nil
		}
		if msg.result.Clarification != "" {
			m.screen = screenInput
			m.input.SetClarification(msg.result.Clarification)
			return m, m.input.textarea.Focus()
		}
		// Show confirmation screen.
		m.permissions = msg.result.Permissions
		descs := translator.Describe(msg.result.Permissions)
		// Generate sandbox profile if available.
		var sandboxProfile string
		var sandboxName string
		if m.sandbox != nil {
			sandboxProfile = m.sandbox.GenerateProfile(msg.result.Permissions, m.cwd, m.netPolicy, network.BypassPerms{})
			sandboxName = m.sandbox.Name()
		}
		m.sandboxProfile = sandboxProfile
		m.confirm = newConfirmModel(descs, msg.result.Warnings, sandboxProfile, sandboxName)
		m.screen = screenConfirm
		return m, nil

	case confirmAcceptedMsg:
		filtered := translator.FilterPermissions(m.permissions, msg.checked)
		m.permissions = filtered
		// Regenerate sandbox profile with filtered permissions.
		if m.sandbox != nil {
			m.sandboxProfile = m.sandbox.GenerateProfile(filtered, m.cwd, m.netPolicy, network.BypassPerms{})
		}
		m.screen = screenSetup
		m.processing = newProcessingModel()
		return m, tea.Batch(
			m.processing.spinner.Tick,
			m.startSetup(filtered),
		)

	case confirmRejectedMsg:
		m.screen = screenInput
		m.input.textarea.Reset()
		m.input.submitted = false
		m.input.clarifyText = ""
		return m, m.input.textarea.Focus()

	case setupDoneMsg:
		m.proxyURL = msg.proxyURL
		m.filterProxy = msg.filterProxy
		if msg.err != nil {
			m.err = msg.err
			m.screen = screenError
			m.stopFilterProxy()
			m.orchestrator.Cleanup()
			return m, nil
		}
		m.processing.Finish()
		m.screen = screenRunning
		return m, startClaude(m.sandbox, m.sandboxProfile, m.proxyURL, "--append-system-prompt", translator.SummarizePermissions(m.permissions, m.cwd, m.sandbox))

	case claudeFinishedMsg:
		m.running.finished = true
		m.running.exitErr = msg.err
		m.stopFilterProxy()
		m.orchestrator.Cleanup()
		m.screen = screenDone
		return m, tea.Quit
	}

	// Delegate to current screen.
	var cmd tea.Cmd
	switch m.screen {
	case screenInput:
		m.input, cmd = m.input.Update(msg)
	case screenProcessing, screenSetup:
		m.processing, cmd = m.processing.Update(msg)
	case screenConfirm:
		m.confirm, cmd = m.confirm.Update(msg)
	case screenRunning:
		m.running, cmd = m.running.Update(msg)
	}
	return m, cmd
}

func (m Model) View() string {
	switch m.screen {
	case screenInput:
		return m.input.View()
	case screenProcessing, screenSetup:
		return m.processing.View()
	case screenConfirm:
		return m.confirm.View()
	case screenRunning:
		return m.running.View()
	case screenDone:
		return m.running.View()
	case screenError:
		return dangerStyle.Render("Error: "+m.err.Error()) + "\n\n" +
			mutedStyle.Render("Press any key to exit")
	default:
		return ""
	}
}

func (m Model) identifyMCPServers(description string) tea.Cmd {
	return func() tea.Msg {
		servers, err := translator.IdentifyMCPServers(context.Background(), description, m.mcpInfo)
		return mcpServersIdentifiedMsg{servers: servers, err: err}
	}
}

func (m Model) discoverMCPTools(servers []string) tea.Cmd {
	return func() tea.Msg {
		tools, err := translator.DiscoverMCPTools(context.Background(), servers, m.cwd)
		return mcpToolsDiscoveredMsg{tools: tools, err: err}
	}
}

func (m Model) translatePermissions(description string) tea.Cmd {
	return func() tea.Msg {
		// Match toolkits against the user's description.
		var tkContexts []translator.ToolkitContext
		if matched := toolkits.MatchKeyword(description, m.allToolkits); len(matched) > 0 {
			for _, tk := range matched {
				tkContexts = append(tkContexts, translator.ToolkitContext{Name: tk.Name, Body: tk.Body})
			}
		}
		result, err := translator.Translate(context.Background(), description, m.cwd, m.mcpInfo, tkContexts)
		return translationDoneMsg{result: result, err: err}
	}
}

func (m *Model) stopFilterProxy() {
	if m.filterProxy != nil {
		m.filterProxy.Stop()
		m.filterProxy = nil
	}
}

func (m *Model) startSetup(ps *translator.PermissionSet) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()

		client, err := m.orchestrator.StartSpiceDB(ctx, func(s string) {})
		if err != nil {
			return setupDoneMsg{err: err}
		}
		m.spiceClient = client

		if err := m.orchestrator.WritePermissions(ctx, client, ps, func(string) {}); err != nil {
			return setupDoneMsg{err: err}
		}

		if m.sandbox != nil && m.sandboxProfile != "" {
			m.orchestrator.SetSandboxActive()
		}
		if m.mcpInfo != nil {
			m.orchestrator.SetMCPInfo(m.mcpInfo)
		}

		if err := m.orchestrator.GenerateGrantTokens(); err != nil {
			return setupDoneMsg{err: err}
		}

		var serverNames []string
		if m.mcpInfo != nil {
			serverNames = m.mcpInfo.ServerNames
		}
		port, err := m.orchestrator.StartHookServer(client, serverNames, func(string) {})
		if err != nil {
			return setupDoneMsg{err: err}
		}

		if err := m.orchestrator.InstallHooks(port, func(string) {}); err != nil {
			return setupDoneMsg{err: err}
		}

		// Start filtering network proxy if network policy is set.
		var proxyURL string
		var filterProxy *netproxy.Server
		if m.netPolicy != nil {
			var proxyErr error
			filterProxy, proxyErr = netproxy.Start(m.netPolicy.AllowedHosts, m.netPolicy.HostReasons)
			if proxyErr != nil {
				debuglog.Printf("network filter proxy failed to start: %v", proxyErr)
			} else {
				proxyURL = filterProxy.URL()
				debuglog.Printf("network filter proxy started at %s", proxyURL)
			}
		}

		return setupDoneMsg{proxyURL: proxyURL, filterProxy: filterProxy}
	}
}
