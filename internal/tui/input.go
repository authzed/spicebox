package tui

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/authzed/spicebox/internal/debuglog"
)

type inputModel struct {
	textarea       textarea.Model
	submitted      bool
	clarifyText    string // non-empty if showing a clarification prompt
	loadedFromFile bool   // true if pre-populated from SECUREAGENTS.md
	cwd            string
}

func newInputModel(initialValue, cwd string) inputModel {
	ta := textarea.New()
	ta.Placeholder = "Example: Allow reading and writing files in /Users/me/project, running 'go test' and 'go build', and web searches..."
	ta.Focus()
	ta.SetWidth(80)
	ta.SetHeight(6)
	ta.CharLimit = 2000
	loaded := false
	if initialValue != "" {
		ta.SetValue(initialValue)
		loaded = true
	}
	return inputModel{textarea: ta, loadedFromFile: loaded, cwd: cwd}
}

func (m inputModel) Update(msg tea.Msg) (inputModel, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch msg.String() {
		case "enter":
			text := strings.TrimSpace(m.textarea.Value())
			if text != "" {
				m.submitted = true
				return m, func() tea.Msg { return submitPermissionsMsg(text) }
			}
			return m, nil
		case "ctrl+c":
			return m, tea.Quit
		case "ctrl+u":
			m.textarea.Reset()
			m.loadedFromFile = false
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	return m, cmd
}

func (m inputModel) View() string {
	var s string

	if m.clarifyText != "" {
		s += dangerStyle.Render("Clarification needed:") + "\n"
		s += m.clarifyText + "\n\n"
		s += subtitleStyle.Render("Please provide more details:") + "\n\n"
	} else {
		// Build the welcome box content, centered.
		boxContent := titleStyle.Render("SpiceBox") + "\n" +
			mascotStyle.Render(mascot) + "\n\n" +
			mutedStyle.Render("Fine-grained permissions and sandboxing") + "\n" +
			mutedStyle.Render(shortenHome(m.cwd))

		box := welcomeBoxStyle.
			Align(lipgloss.Center).
			Render(boxContent)
		s += box + "\n\n"

		if m.loadedFromFile {
			s += "What should Claude Code be allowed to do? " + mutedStyle.Render("(loaded from SECUREAGENTS.md)") + "\n\n"
		} else {
			s += "What should Claude Code be allowed to do?\n\n"
		}
	}

	s += m.textarea.View() + "\n\n"
	s += mutedStyle.Render("Enter to submit, Ctrl+U to clear, Ctrl+C to quit")
	s += "\n" + mutedStyle.Render(fmt.Sprintf("Debug log: %s", debuglog.LogPath()))
	return s
}

func shortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && strings.HasPrefix(path, home) {
		return "~" + path[len(home):]
	}
	return path
}

func (m *inputModel) SetClarification(text string) {
	m.clarifyText = text
	m.textarea.Reset()
	m.submitted = false
}
