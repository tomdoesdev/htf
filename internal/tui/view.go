package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"htf/internal/history"
	"htf/internal/pattern"
)

type viewModel struct {
	patternBrowserModel
	confirmDelete bool
	status        string // transient clipboard feedback
}

func newViewModel() viewModel {
	return viewModel{patternBrowserModel: newPatternBrowserModel()}
}

func (m viewModel) update(msg tea.Msg) (viewModel, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return m, cmd
	}

	// Any keypress clears transient status feedback.
	m.status = ""

	// Delete confirmation intercepts everything until resolved.
	if m.confirmDelete {
		switch {
		case key.Matches(keyMsg, confirmKeys.Yes):
			m.confirmDelete = false
			if p, ok := m.current(); ok {
				return m, emit(deleteRequestMsg{id: p.ID})
			}
		case key.Matches(keyMsg, confirmKeys.No):
			m.confirmDelete = false
		}
		return m, nil
	}

	switch {
	case key.Matches(keyMsg, viewKeys.Up):
		m.moveCursor(-1)
		return m, nil

	case key.Matches(keyMsg, viewKeys.Down):
		m.moveCursor(1)
		return m, nil

	case key.Matches(keyMsg, viewKeys.Select):
		p, ok := m.current()
		if !ok {
			return m, nil
		}
		if p.HasPlaceholders() {
			return m, emit(openFillMsg{pattern: p})
		}
		command := pattern.Fill(p.Command, nil)
		return m, emit(completeCommandMsg{entry: history.Single(p, nil, command)})

	case key.Matches(keyMsg, viewKeys.Copy):
		if p, ok := m.current(); ok {
			command := pattern.Fill(p.Command, nil)
			return m, emit(copyCommandMsg{entry: history.Single(p, nil, command)})
		}
		return m, nil

	case key.Matches(keyMsg, viewKeys.Add):
		return m, emit(openFormMsg{})

	case key.Matches(keyMsg, viewKeys.Edit):
		if p, ok := m.current(); ok {
			return m, emit(openFormMsg{edit: &p})
		}
		return m, nil

	case key.Matches(keyMsg, viewKeys.Delete):
		if _, ok := m.current(); ok {
			m.confirmDelete = true
		}
		return m, nil

	case key.Matches(keyMsg, viewKeys.Build):
		return m, emit(openBuilderMsg{})

	case key.Matches(keyMsg, viewKeys.History):
		return m, emit(openHistoryMsg{})

	case key.Matches(keyMsg, viewKeys.Clear):
		if m.clearSearch() {
			return m, nil
		}
		return m, tea.Quit
	}

	// Everything else goes to the search input.
	return m, m.updateSearch(msg)
}

func (m viewModel) view() string {
	var b strings.Builder
	b.WriteString(m.patternBrowserModel.view(true, "library is empty — press ctrl+a to add your first pattern"))
	switch {
	case m.confirmDelete:
		if p, ok := m.current(); ok {
			b.WriteString("  ")
			b.WriteString(styleConfirm.Render(fmt.Sprintf("delete %q? (y/n)", truncate(p.Command, 40))))
		}
	case m.status != "":
		b.WriteString("  ")
		b.WriteString(styleConfirm.Render(m.status))
	}
	b.WriteString("\n")
	return b.String()
}

// renderCommand renders a command, highlighting matched runes.
func renderCommand(cmd string, matched map[int]struct{}, base lipgloss.Style) string {
	if len(matched) == 0 {
		return base.Render(visibleText(cmd))
	}
	var b strings.Builder
	for i, r := range cmd {
		display := visibleRune(r)
		if _, ok := matched[i]; ok {
			b.WriteString(styleMatch.Render(display))
		} else {
			b.WriteString(base.Render(display))
		}
	}
	return b.String()
}

func visibleRune(r rune) string {
	switch r {
	case '\n':
		return "↵"
	case '\r':
		return "␍"
	case '\t':
		return "⇥"
	default:
		return string(r)
	}
}

func visibleText(text string) string {
	var b strings.Builder
	for _, r := range text {
		b.WriteString(visibleRune(r))
	}
	return b.String()
}

func renderMeta(p pattern.Pattern) string {
	parts := make([]string, 0, 2)
	if p.Description != "" {
		parts = append(parts, styleDim.Render(truncate(visibleText(p.Description), 70)))
	}
	if len(p.Tags) > 0 {
		tags := make([]string, len(p.Tags))
		for i, t := range p.Tags {
			tags[i] = "#" + visibleText(t)
		}
		parts = append(parts, styleTag.Render(strings.Join(tags, " ")))
	}
	if len(parts) == 0 {
		return styleDim.Render("—")
	}
	return strings.Join(parts, styleDim.Render(" · "))
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-1]) + "…"
}
