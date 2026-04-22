package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/authzed/spicebox/internal/translator"
)

type confirmModel struct {
	descriptions   []translator.PermissionDescription
	checked        []bool
	cursor         int
	scrollOffset   int
	viewHeight     int
	termWidth      int
	warnings       []string
	sandboxProfile string
	sandboxName    string
	showSandbox    bool
	sandboxLines   []string
	sandboxScroll  int
	sandboxViewH   int
}

func newConfirmModel(descs []translator.PermissionDescription, warnings []string, sandboxProfile, sandboxName string) confirmModel {
	checked := make([]bool, len(descs))
	for i := range checked {
		checked[i] = !descs[i].Unmatched
	}

	var sandboxLines []string
	if sandboxProfile != "" {
		// Reformat: remove blank lines from the profile and instead place them
		// after rule lines that precede a comment (new section). This keeps
		// the visual gap attached to the rule above, not the comment below.
		raw := strings.Split(strings.TrimRight(sandboxProfile, "\n"), "\n")
		var nonBlank []string
		for _, l := range raw {
			if strings.TrimSpace(l) != "" {
				nonBlank = append(nonBlank, l)
			}
		}
		for i, l := range nonBlank {
			sandboxLines = append(sandboxLines, l)
			trimmed := strings.TrimSpace(l)
			if !strings.HasPrefix(trimmed, ";") && i+1 < len(nonBlank) {
				if strings.HasPrefix(strings.TrimSpace(nonBlank[i+1]), ";") {
					sandboxLines = append(sandboxLines, "")
				}
			}
		}
	}

	return confirmModel{
		descriptions:   descs,
		checked:        checked,
		warnings:       warnings,
		sandboxProfile: sandboxProfile,
		sandboxName:    sandboxName,
		sandboxLines:   sandboxLines,
		viewHeight:     10, // ~20 lines of items; updated on WindowSizeMsg
		sandboxViewH:   20,
	}
}

// confirmAcceptedMsg is sent when the user approves the checked permissions.
type confirmAcceptedMsg struct {
	checked []translator.PermissionDescription
}

// confirmRejectedMsg is sent when the user wants to re-enter permissions.
type confirmRejectedMsg struct{}

func (m confirmModel) checkedCount() int {
	n := 0
	for _, c := range m.checked {
		if c {
			n++
		}
	}
	return n
}

func (m confirmModel) checkedDescriptions() []translator.PermissionDescription {
	var result []translator.PermissionDescription
	for i, c := range m.checked {
		if c {
			result = append(result, m.descriptions[i])
		}
	}
	return result
}

func (m confirmModel) Update(msg tea.Msg) (confirmModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.termWidth = msg.Width
		// Each permission item renders as 2 lines (description + label),
		// so divide available space by 2 to get number of visible items.
		// Reserve ~10 lines for header, footer, warnings, help text.
		m.viewHeight = (msg.Height - 10) / 2
		if m.viewHeight < 3 {
			m.viewHeight = 3
		}
		m.sandboxViewH = msg.Height - 8
		if m.sandboxViewH < 5 {
			m.sandboxViewH = 5
		}
	case tea.KeyMsg:
		switch msg.String() {
		case "y", "Y", "enter":
			if m.showSandbox {
				// When viewing sandbox, y/Y/enter close it rather than accepting
				m.showSandbox = false
				return m, nil
			}
			if m.checkedCount() == 0 {
				return m, nil
			}
			return m, func() tea.Msg {
				return confirmAcceptedMsg{checked: m.checkedDescriptions()}
			}
		case "n", "N":
			if m.showSandbox {
				m.showSandbox = false
				return m, nil
			}
			return m, func() tea.Msg { return confirmRejectedMsg{} }
		case "ctrl+c":
			return m, tea.Quit
		case " ":
			if !m.showSandbox && len(m.checked) > 0 {
				m.checked[m.cursor] = !m.checked[m.cursor]
			}
		case "s", "q", "esc":
			if msg.String() == "s" && m.sandboxProfile != "" {
				m.showSandbox = !m.showSandbox
				m.sandboxScroll = 0
			} else if (msg.String() == "q" || msg.String() == "esc") && m.showSandbox {
				m.showSandbox = false
			}
		case "a":
			if !m.showSandbox {
				allChecked := m.checkedCount() == len(m.checked)
				for i := range m.checked {
					m.checked[i] = !allChecked
				}
			}
		case "up", "k":
			if m.showSandbox {
				if m.sandboxScroll > 0 {
					m.sandboxScroll--
				}
			} else {
				if m.cursor > 0 {
					m.cursor--
					if m.cursor < m.scrollOffset {
						m.scrollOffset = m.cursor
					}
				}
			}
		case "down", "j":
			if m.showSandbox {
				maxScroll := len(m.sandboxLines) - m.sandboxViewH
				if maxScroll < 0 {
					maxScroll = 0
				}
				if m.sandboxScroll < maxScroll {
					m.sandboxScroll++
				}
			} else {
				if m.cursor < len(m.descriptions)-1 {
					m.cursor++
					if m.cursor >= m.scrollOffset+m.viewHeight {
						m.scrollOffset = m.cursor - m.viewHeight + 1
					}
				}
			}
		case "pgup":
			if m.showSandbox {
				m.sandboxScroll -= m.sandboxViewH
				if m.sandboxScroll < 0 {
					m.sandboxScroll = 0
				}
			}
		case "pgdown":
			if m.showSandbox {
				maxScroll := len(m.sandboxLines) - m.sandboxViewH
				if maxScroll < 0 {
					maxScroll = 0
				}
				m.sandboxScroll += m.sandboxViewH
				if m.sandboxScroll > maxScroll {
					m.sandboxScroll = maxScroll
				}
			}
		case "home", "g":
			if m.showSandbox {
				m.sandboxScroll = 0
			}
		case "end", "G":
			if m.showSandbox {
				maxScroll := len(m.sandboxLines) - m.sandboxViewH
				if maxScroll < 0 {
					maxScroll = 0
				}
				m.sandboxScroll = maxScroll
			}
		}
	}
	return m, nil
}

func (m confirmModel) View() string {
	if m.showSandbox {
		return m.viewSandbox()
	}
	return m.viewPermissions()
}

func (m confirmModel) viewSandbox() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render(fmt.Sprintf("  %s Profile", m.sandboxName)))
	b.WriteString("\n\n")

	end := m.sandboxScroll + m.sandboxViewH
	if end > len(m.sandboxLines) {
		end = len(m.sandboxLines)
	}

	// Use a style without MarginBottom for sandbox comments so they don't
	// inject extra blank lines between a comment and its rule.
	sandboxCommentStyle := subtitleStyle.MarginBottom(0)

	for i := m.sandboxScroll; i < end; i++ {
		line := m.sandboxLines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, ";") {
			b.WriteString(sandboxCommentStyle.Render("    " + line))
		} else if trimmed == "" {
			// Blank line — section separator
		} else {
			b.WriteString(successStyle.Render("    " + line))
		}
		b.WriteString("\n")
	}

	total := len(m.sandboxLines)
	if total > m.sandboxViewH {
		b.WriteString("\n")
		b.WriteString(mutedStyle.Render(fmt.Sprintf("  lines %d-%d of %d", m.sandboxScroll+1, end, total)))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(mutedStyle.Render("  up/down: scroll, PgUp/PgDn: page, g/G: top/bottom, S/q/Esc: close"))
	b.WriteString("\n")

	return b.String()
}

func (m confirmModel) viewPermissions() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render("Review Permissions"))
	b.WriteString("\n")

	if len(m.warnings) > 0 {
		for _, w := range m.warnings {
			b.WriteString(dangerStyle.Render("  " + w))
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	checked := m.checkedCount()
	total := len(m.descriptions)
	fmt.Fprintf(&b, "Claude will be granted %d of %d permission(s):\n\n", checked, total)

	end := m.scrollOffset + m.viewHeight
	if end > len(m.descriptions) {
		end = len(m.descriptions)
	}

	for i := m.scrollOffset; i < end; i++ {
		d := m.descriptions[i]

		// Approval status tag
		approvalTag := "[auto] "
		approvalStyle := successStyle
		if d.RequiresApproval {
			approvalTag = "[confirm] "
			approvalStyle = warningStyle
		}

		// Cursor + checkbox on same line
		if i == m.cursor {
			b.WriteString(subtitleStyle.Render("> "))
		} else {
			b.WriteString("  ")
		}
		if m.checked[i] {
			b.WriteString(successStyle.Render("[x] "))
			b.WriteString(approvalStyle.Render(approvalTag))
			b.WriteString(d.Description)
		} else {
			b.WriteString(mutedStyle.Render("[ ] "))
			b.WriteString(mutedStyle.Render(approvalTag))
			b.WriteString(mutedStyle.Render(d.Description))
		}
		b.WriteString("\n")

		// Label indented to align with description text
		b.WriteString(mutedStyle.Render("              " + d.Label))
		b.WriteString("\n")

		// Warning line if this permission is an approximation or unmatched
		if d.Warning != "" {
			warnStyle := warningStyle
			if d.Unmatched {
				warnStyle = dangerStyle
			}
			indent := "              "
			prefix := indent + "⚠ "
			maxWidth := m.termWidth - len(indent) - 2
			if maxWidth < 40 {
				maxWidth = 40
			}
			for _, line := range wrapText(d.Warning, maxWidth) {
				b.WriteString(warnStyle.Render(prefix + line))
				b.WriteString("\n")
				prefix = indent + "  " // continuation lines align with text after ⚠
			}
		}

		// Exclusions nested below their parent inclusion.
		if len(d.Exclusions) > 0 {
			indent := "              "
			for _, ex := range d.Exclusions {
				excerpt := ex.Description
				if ex.Collapsed && ex.Count > 0 {
					excerpt = fmt.Sprintf("%d excluded paths", ex.Count)
					if ex.Reason != "" {
						excerpt += " (" + ex.Reason + ")"
					}
				}
				b.WriteString(mutedStyle.Render(indent + "↳ except " + excerpt))
				b.WriteString(mutedStyle.Render("   [deny]"))
				b.WriteString("\n")
			}
		}
	}

	if len(m.descriptions) > m.viewHeight {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("\n  (showing %d-%d of %d, up/down to scroll)\n", m.scrollOffset+1, end, len(m.descriptions))))
	}

	// Sandbox profile teaser.
	if m.sandboxProfile != "" {
		b.WriteString("\n")
		b.WriteString(subtitleStyle.Render(fmt.Sprintf("  %s profile generated", m.sandboxName)))
		b.WriteString(mutedStyle.Render(" (press S to view)"))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(mutedStyle.Render("  Space: toggle, A: toggle all, up/down: navigate"))
	if m.sandboxProfile != "" {
		b.WriteString(mutedStyle.Render(", S: sandbox profile"))
	}
	b.WriteString("\n")
	b.WriteString(mutedStyle.Render("  [auto] = no prompt  [confirm] = user confirmation required"))
	b.WriteString("\n")
	b.WriteString(subtitleStyle.Render("  Approve selected? "))
	b.WriteString("[Y]es / [N]o")

	return b.String()
}

// wrapText splits text into lines that fit within maxWidth, breaking at word
// boundaries. If a single word exceeds maxWidth, it is placed on its own line.
func wrapText(text string, maxWidth int) []string {
	if maxWidth <= 0 || len(text) <= maxWidth {
		return []string{text}
	}

	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{text}
	}

	var lines []string
	current := words[0]

	for _, word := range words[1:] {
		if len(current)+1+len(word) <= maxWidth {
			current += " " + word
		} else {
			lines = append(lines, current)
			current = word
		}
	}
	lines = append(lines, current)
	return lines
}
