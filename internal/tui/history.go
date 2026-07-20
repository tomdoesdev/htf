package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	commandhistory "github.com/tomdoesdev/htf/internal/history"
	"github.com/tomdoesdev/htf/internal/pattern"
	patternsearch "github.com/tomdoesdev/htf/internal/search"
)

type historyResult struct {
	entry   commandhistory.Entry
	matched map[int]struct{}
}

// historyModel presents immutable completion events while emitting structured
// reuse/delete intents for the root to perform persistence and screen routing.
type historyModel struct {
	search        textinput.Model
	all           []commandhistory.Entry
	results       []historyResult
	cursor        int
	offset        int
	width         int
	height        int
	confirmDelete bool
	status        string
}

func newHistoryModel() historyModel {
	input := textinput.New()
	input.Prompt = "🔍 "
	input.Placeholder = "search rendered commands, patterns, values…"
	input.Focus()
	return historyModel{search: input}
}

func (m *historyModel) setEntries(entries []commandhistory.Entry) {
	m.all = make([]commandhistory.Entry, len(entries))
	for i, entry := range entries {
		m.all[i] = entry.Clone()
	}
	m.refilter()
}

func (m *historyModel) setSize(width, height int) {
	m.width = width
	m.height = height
	m.search.Width = max(10, width-6)
	m.clampCursor()
}

func (m *historyModel) refilter() {
	patterns := make([]pattern.Pattern, len(m.all))
	byID := make(map[int64]commandhistory.Entry, len(m.all))
	for i, entry := range m.all {
		patterns[i] = entry.SearchPattern()
		byID[entry.ID] = entry
	}
	m.results = m.results[:0]
	for _, match := range patternsearch.Rank(strings.TrimSpace(m.search.Value()), patterns) {
		matched := make(map[int]struct{}, len(match.CommandMatches))
		for _, index := range match.CommandMatches {
			matched[index] = struct{}{}
		}
		m.results = append(m.results, historyResult{entry: byID[match.Pattern.ID], matched: matched})
	}
	m.clampCursor()
}

func (m *historyModel) clampCursor() {
	if m.cursor >= len(m.results) {
		m.cursor = len(m.results) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	visible := max(1, m.height/itemHeight)
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+visible {
		m.offset = m.cursor - visible + 1
	}
	m.offset = max(0, m.offset)
}

func (m historyModel) current() (commandhistory.Entry, bool) {
	if len(m.results) == 0 {
		return commandhistory.Entry{}, false
	}
	return m.results[m.cursor].entry.Clone(), true
}

func (m historyModel) update(msg tea.Msg) (historyModel, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return m, cmd
	}
	m.status = ""
	if m.confirmDelete {
		switch {
		case key.Matches(keyMsg, confirmKeys.Yes):
			m.confirmDelete = false
			if entry, ok := m.current(); ok {
				return m, emit(deleteHistoryRequestMsg{id: entry.ID})
			}
		case key.Matches(keyMsg, confirmKeys.No):
			m.confirmDelete = false
		}
		return m, nil
	}

	switch {
	case key.Matches(keyMsg, historyKeys.Up):
		m.cursor--
		m.clampCursor()
		return m, nil
	case key.Matches(keyMsg, historyKeys.Down):
		m.cursor++
		m.clampCursor()
		return m, nil
	case key.Matches(keyMsg, historyKeys.Reuse):
		if entry, ok := m.current(); ok {
			return m, emit(reuseHistoryMsg{entry: entry})
		}
		return m, nil
	case key.Matches(keyMsg, historyKeys.Copy):
		if entry, ok := m.current(); ok {
			return m, emit(copyCommandMsg{entry: entry})
		}
		return m, nil
	case key.Matches(keyMsg, historyKeys.Delete):
		if _, ok := m.current(); ok {
			m.confirmDelete = true
		}
		return m, nil
	case key.Matches(keyMsg, historyKeys.Back):
		if m.search.Value() != "" {
			m.search.SetValue("")
			m.refilter()
			return m, nil
		}
		return m, emit(closeHistoryMsg{})
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	m.refilter()
	return m, cmd
}

func (m historyModel) view() string {
	var b strings.Builder
	b.WriteString(m.search.View())
	b.WriteString("\n\n")
	if len(m.results) == 0 {
		if len(m.all) == 0 {
			b.WriteString(styleDim.Render("history is empty — completed commands will appear here"))
		} else {
			b.WriteString(styleDim.Render("no matches"))
		}
		b.WriteString("\n")
	} else {
		visible := max(1, m.height/itemHeight)
		end := min(m.offset+visible, len(m.results))
		for i := m.offset; i < end; i++ {
			result := m.results[i]
			marker := "  "
			commandStyle := styleCommand
			if i == m.cursor {
				marker = styleCursor.Render("▌ ")
				commandStyle = styleCommandSelected
			}
			b.WriteString(marker)
			b.WriteString(ansi.Truncate(renderCommand(result.entry.Command, result.matched, commandStyle), max(1, m.width-2), "…"))
			b.WriteString("\n  ")
			b.WriteString(ansi.Truncate(renderHistoryMeta(result.entry), max(1, m.width-2), "…"))
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(styleDim.Render(fmt.Sprintf("%d/%d history entries", len(m.results), len(m.all))))
	switch {
	case m.confirmDelete:
		b.WriteString("  ")
		b.WriteString(styleConfirm.Render("delete this history entry? (y/n)"))
	case m.status != "":
		b.WriteString("  ")
		b.WriteString(styleConfirm.Render(m.status))
	}
	b.WriteString("\n")
	return b.String()
}

func renderHistoryMeta(entry commandhistory.Entry) string {
	action := "stdout"
	if entry.Action == commandhistory.ActionClipboard {
		action = "clipboard"
	}
	source := "saved pattern"
	if entry.Kind == commandhistory.KindAdHoc {
		source = "typed command"
	} else if entry.Kind == commandhistory.KindPipeline {
		source = fmt.Sprintf("%d-stage pipeline", len(entry.Stages))
	}
	return styleDim.Render(entry.CreatedAt.Local().Format("2006-01-02 15:04:05") + " · " + action + " · " + source)
}
