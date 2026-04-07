package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// promptModel is a simple Bubble Tea model for entering permission descriptions.
type promptModel struct {
	textarea  textarea.Model
	submitted bool
	cancelled bool
	value     string

	titleStyle lipgloss.Style
	hintStyle  lipgloss.Style
}

func newPromptModel(initial string) promptModel {
	ta := textarea.New()
	ta.Placeholder = "Example: Allow reading and writing Go files, running 'go test', and web searches..."
	ta.Focus()
	ta.SetWidth(80)
	ta.SetHeight(6)
	ta.CharLimit = 2000
	if initial != "" {
		ta.SetValue(initial)
	}
	return promptModel{
		textarea:   ta,
		titleStyle: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")),
		hintStyle:  lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
	}
}

func (m promptModel) Init() tea.Cmd {
	return textarea.Blink
}

func (m promptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch msg.String() {
		case "enter":
			text := strings.TrimSpace(m.textarea.Value())
			if text != "" {
				m.submitted = true
				m.value = text
				return m, tea.Quit
			}
			return m, nil
		case "ctrl+c":
			m.cancelled = true
			return m, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	return m, cmd
}

func (m promptModel) View() string {
	var b strings.Builder
	b.WriteString(m.titleStyle.Render("SpiceBox — What should the agent be allowed to do?"))
	b.WriteString("\n\n")
	b.WriteString(m.textarea.View())
	b.WriteString("\n\n")
	b.WriteString(m.hintStyle.Render("Enter to submit, Ctrl+C to cancel"))
	b.WriteString("\n")
	return b.String()
}

// PromptPermissions shows an interactive prompt for entering a permission description.
// If initial is non-empty, it is pre-populated. Returns the entered text, or an error if cancelled.
func PromptPermissions(initial string) (string, error) {
	model := newPromptModel(initial)
	p := tea.NewProgram(model)
	result, err := p.Run()
	if err != nil {
		return "", err
	}

	m := result.(promptModel)
	if m.cancelled {
		return "", fmt.Errorf("cancelled by user")
	}
	if !m.submitted {
		return "", fmt.Errorf("no input provided")
	}
	return m.value, nil
}
