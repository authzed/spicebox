package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/authzed/spicebox/internal/translator"
)

// PermissionItem is a single selectable permission for the UI.
type PermissionItem struct {
	Label            string
	Enabled          bool
	RequiresApproval bool
	Category         string // "blanket", "file", "bash", "web", "mcp"
	Index            int    // index within its category in the PermissionSet
}

// PermissionSetToItems converts a PermissionSet into selectable items.
func PermissionSetToItems(ps *translator.PermissionSet) []PermissionItem {
	var items []PermissionItem

	for i, bp := range ps.BlanketPermissions {
		items = append(items, PermissionItem{
			Label:            fmt.Sprintf("Blanket: %s", bp.Category),
			Enabled:          true,
			RequiresApproval: bp.RequiresApproval != nil && *bp.RequiresApproval,
			Category:         "blanket",
			Index:            i,
		})
	}

	for i, fp := range ps.FilePermissions {
		detail := fp.Path
		if fp.Suffix != "" {
			detail += " (*" + fp.Suffix + ")"
		}
		items = append(items, PermissionItem{
			Label:            fmt.Sprintf("File %s: %s", fp.Access, detail),
			Enabled:          true,
			RequiresApproval: fp.RequiresApproval != nil && *fp.RequiresApproval,
			Category:         "file",
			Index:            i,
		})
	}

	for i, bp := range ps.BashPermissions {
		items = append(items, PermissionItem{
			Label:            fmt.Sprintf("Bash: %s", bp.Prefix),
			Enabled:          true,
			RequiresApproval: bp.RequiresApproval != nil && *bp.RequiresApproval,
			Category:         "bash",
			Index:            i,
		})
	}

	for i, wp := range ps.WebPermissions {
		items = append(items, PermissionItem{
			Label:            fmt.Sprintf("Web: %s", wp.Domain),
			Enabled:          true,
			RequiresApproval: wp.RequiresApproval != nil && *wp.RequiresApproval,
			Category:         "web",
			Index:            i,
		})
	}

	for i, mp := range ps.MCPPermissions {
		name := mp.ToolName
		if mp.ToolPrefix != "" {
			name = mp.ToolPrefix + "* (prefix)"
		}
		if mp.ParameterName != "" {
			name += fmt.Sprintf(" [%s=%s*]", mp.ParameterName, mp.ParameterValue)
		}
		items = append(items, PermissionItem{
			Label:            fmt.Sprintf("MCP: %s", name),
			Enabled:          true,
			RequiresApproval: mp.RequiresApproval != nil && *mp.RequiresApproval,
			Category:         "mcp",
			Index:            i,
		})
	}

	return items
}

// ApplySelections builds a new PermissionSet from the selected items,
// applying any approval toggles the user made.
func ApplySelections(ps *translator.PermissionSet, items []PermissionItem) *translator.PermissionSet {
	result := &translator.PermissionSet{}

	for _, item := range items {
		if !item.Enabled {
			continue
		}
		approval := boolPtr(item.RequiresApproval)
		switch item.Category {
		case "blanket":
			p := ps.BlanketPermissions[item.Index]
			p.RequiresApproval = approval
			result.BlanketPermissions = append(result.BlanketPermissions, p)
		case "file":
			p := ps.FilePermissions[item.Index]
			p.RequiresApproval = approval
			result.FilePermissions = append(result.FilePermissions, p)
		case "bash":
			p := ps.BashPermissions[item.Index]
			p.RequiresApproval = approval
			result.BashPermissions = append(result.BashPermissions, p)
		case "web":
			p := ps.WebPermissions[item.Index]
			p.RequiresApproval = approval
			result.WebPermissions = append(result.WebPermissions, p)
		case "mcp":
			p := ps.MCPPermissions[item.Index]
			p.RequiresApproval = approval
			result.MCPPermissions = append(result.MCPPermissions, p)
		}
	}

	return result
}

func boolPtr(b bool) *bool {
	return &b
}

// selectorModel is the Bubble Tea model for permission selection.
type selectorModel struct {
	items     []PermissionItem
	cursor    int
	width     int
	height    int
	done      bool
	cancelled bool

	titleStyle    lipgloss.Style
	selectedStyle lipgloss.Style
	checkStyle    lipgloss.Style
	uncheckStyle  lipgloss.Style
	approvalStyle lipgloss.Style
	autoStyle     lipgloss.Style
	helpStyle     lipgloss.Style
}

func newSelectorModel(items []PermissionItem) selectorModel {
	return selectorModel{
		items:         items,
		titleStyle:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")),
		selectedStyle: lipgloss.NewStyle().Bold(true),
		checkStyle:    lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		uncheckStyle:  lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
		approvalStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
		autoStyle:     lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		helpStyle:     lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
	}
}

func (m selectorModel) Init() tea.Cmd {
	return nil
}

func (m selectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.cancelled = true
			m.done = true
			return m, tea.Quit
		case "enter":
			m.done = true
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.items)-1 {
				m.cursor++
			}
		case " ", "x":
			m.items[m.cursor].Enabled = !m.items[m.cursor].Enabled
		case "t":
			m.items[m.cursor].RequiresApproval = !m.items[m.cursor].RequiresApproval
		case "a":
			allEnabled := true
			for _, item := range m.items {
				if !item.Enabled {
					allEnabled = false
					break
				}
			}
			for i := range m.items {
				m.items[i].Enabled = !allEnabled
			}
		}
	}

	return m, nil
}

func (m selectorModel) View() string {
	var b strings.Builder

	b.WriteString(m.titleStyle.Render("Select permissions to apply:"))
	b.WriteString("\n\n")

	for i, item := range m.items {
		cursor := "  "
		if i == m.cursor {
			cursor = "▸ "
		}

		var check string
		if item.Enabled {
			check = m.checkStyle.Render("[✓]")
		} else {
			check = m.uncheckStyle.Render("[ ]")
		}

		label := item.Label
		if i == m.cursor {
			label = m.selectedStyle.Render(label)
		}

		var approvalTag string
		if item.RequiresApproval {
			approvalTag = m.approvalStyle.Render(" ⚡approval")
		} else {
			approvalTag = m.autoStyle.Render(" ✓auto")
		}

		fmt.Fprintf(&b, "%s%s %s%s\n", cursor, check, label, approvalTag)
	}

	b.WriteString("\n")
	b.WriteString(m.helpStyle.Render("↑/↓ navigate • space toggle • t toggle approval • a toggle all • enter confirm"))
	b.WriteString("\n")

	return b.String()
}

// SelectPermissions shows an interactive permission selector.
// Returns the updated items with user selections applied, or nil if cancelled.
func SelectPermissions(items []PermissionItem) ([]PermissionItem, error) {
	model := newSelectorModel(items)
	p := tea.NewProgram(model)
	result, err := p.Run()
	if err != nil {
		return nil, err
	}

	m := result.(selectorModel)
	if m.cancelled {
		return nil, fmt.Errorf("cancelled by user")
	}

	return m.items, nil
}
