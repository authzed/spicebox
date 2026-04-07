package tui

import (
	"os"
	"os/exec"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/sandbox"
)

// claudeFinishedMsg is sent when the claude subprocess exits.
type claudeFinishedMsg struct {
	err error
}

// findClaudeBinary searches PATH for the real claude binary, skipping wrapper
// scripts (e.g. the cmux wrapper). Wrapper scripts live in PATH ahead of the
// real binary and are shell scripts (start with "#!"). Running them under
// sandbox-exec fails because the sandbox profile may not allow reading the
// wrapper's directory (e.g. /Applications). By resolving the actual binary we
// avoid that restriction and also skip any flag injection the wrapper performs.
func findClaudeBinary() (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		p := filepath.Join(dir, "claude")
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Mode()&0111 == 0 {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		var buf [2]byte
		n, _ := f.Read(buf[:])
		f.Close()
		if n >= 2 && buf[0] == '#' && buf[1] == '!' {
			debuglog.Printf("skipping claude wrapper script at %s", p)
			continue
		}
		debuglog.Printf("resolved claude binary: %s", p)
		return p, nil
	}
	// Fallback: use whatever exec.LookPath finds.
	return exec.LookPath("claude")
}

// startClaude returns a tea.ExecCommand that hands the terminal to claude.
// If a sandbox is provided with a non-empty profile, the command is wrapped.
// If proxyURL is non-empty, HTTPS_PROXY and HTTP_PROXY are set on the child.
func startClaude(sb sandbox.Sandbox, sandboxProfile string, proxyURL string, args ...string) tea.Cmd {
	claudePath, err := findClaudeBinary()
	if err != nil {
		debuglog.Printf("could not find claude binary: %v", err)
		return func() tea.Msg {
			return claudeFinishedMsg{err: err}
		}
	}
	c := exec.Command(claudePath, args...)
	if proxyURL != "" {
		c.Env = append(os.Environ(),
			"HTTPS_PROXY="+proxyURL,
			"HTTP_PROXY="+proxyURL,
		)
		debuglog.Printf("claude will use network filtering proxy at %s", proxyURL)
	}
	if sb != nil && sandboxProfile != "" {
		if err := sb.WrapCommand(c, sandboxProfile); err != nil {
			debuglog.Printf("sandbox wrap failed, running without sandbox: %v", err)
		} else {
			debuglog.Printf("claude wrapped with %s sandbox", sb.Name())
		}
	}
	return tea.ExecProcess(c, func(err error) tea.Msg {
		return claudeFinishedMsg{err: err}
	})
}

type runningModel struct {
	finished bool
	exitErr  error
}

func newRunningModel() runningModel {
	return runningModel{}
}

func (m runningModel) Update(msg tea.Msg) (runningModel, tea.Cmd) {
	if msg, ok := msg.(claudeFinishedMsg); ok {
		m.finished = true
		m.exitErr = msg.err
		return m, tea.Quit
	}
	return m, nil
}

func (m runningModel) View() string {
	if m.finished {
		if m.exitErr != nil {
			return dangerStyle.Render("Claude exited with error: "+m.exitErr.Error()) + "\n"
		}
		return successStyle.Render("Claude session ended.") + "\n"
	}
	return mutedStyle.Render("Claude is running... (terminal handed off)") + "\n"
}
