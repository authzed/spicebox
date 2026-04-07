package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type processingModel struct {
	spinner  spinner.Model
	steps    []string
	current  string
	done     bool
	prompt   string
	winWidth int
}

func newProcessingModel() processingModel {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colorSecondary)
	return processingModel{spinner: sp}
}

func (m processingModel) Update(msg tea.Msg) (processingModel, tea.Cmd) {
	if msg, ok := msg.(tea.WindowSizeMsg); ok {
		m.winWidth = msg.Width
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	return m, cmd
}

func (m processingModel) View() string {
	s := titleStyle.Render("Setting up SpiceBox") + "\n\n"

	if m.prompt != "" {
		s += subtitleStyle.Render("Prompt:") + "\n"
		wrapWidth := m.winWidth - 4 // 2 indent + 2 margin
		if wrapWidth < 40 {
			wrapWidth = 40
		}
		for _, line := range wordWrap(m.prompt, wrapWidth) {
			s += mutedStyle.Render("  "+line) + "\n"
		}
		s += "\n"
	}

	for _, step := range m.steps {
		s += successStyle.Render("  ✓ ") + step + "\n"
	}

	if m.current != "" && !m.done {
		s += fmt.Sprintf("  %s %s\n", m.spinner.View(), m.current)
	}

	s += "\n"
	return s
}

func (m *processingModel) AddStep(step string) {
	if m.current != "" {
		m.steps = append(m.steps, m.current)
	}
	m.current = step
}

func (m *processingModel) Finish() {
	if m.current != "" {
		m.steps = append(m.steps, m.current)
		m.current = ""
	}
	m.done = true
}
