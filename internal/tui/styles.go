package tui

import "github.com/charmbracelet/lipgloss"

var (
	styleTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("205")).
			MarginBottom(1)

	styleCursor = lipgloss.NewStyle().
			Foreground(lipgloss.Color("205")).
			Bold(true)

	styleCommand         = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	styleCommandSelected = lipgloss.NewStyle().Foreground(lipgloss.Color("231")).Bold(true)
	styleMatch           = lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)

	styleDim = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	styleTag = lipgloss.NewStyle().Foreground(lipgloss.Color("74"))

	styleError = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true)

	styleConfirm = lipgloss.NewStyle().
			Foreground(lipgloss.Color("214")).
			Bold(true)

	styleFieldLabel = lipgloss.NewStyle().
			Foreground(lipgloss.Color("205")).
			Bold(true)

	styleApp = lipgloss.NewStyle().Padding(1, 2)
)
