package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tomdoesdev/htf/internal/pattern"
	patternsearch "github.com/tomdoesdev/htf/internal/search"
)

// result pairs a pattern with byte offsets used to highlight command matches.
type result struct {
	pattern pattern.Pattern
	matched map[int]struct{}
}

const itemHeight = 2 // lines per rendered pattern
const maxSuggestions = 5

// patternBrowserModel owns completion ranking, cursor, and scrolling behavior.
// Completion actions remain in the home view model.
type patternBrowserModel struct {
	search  textinput.Model
	all     []pattern.Pattern
	results []result
	cursor  int
	offset  int
	width   int
	height  int // lines available for the results list
	// queryStart tracks the segment after the latest pipe so a new stage resets
	// selection instead of inheriting the previous stage's cursor.
	queryStart int
}

func newPatternBrowserModel() patternBrowserModel {
	ti := textinput.New()
	ti.Placeholder = "type a command or describe what you need…"
	ti.Prompt = "> "
	ti.Focus()
	return patternBrowserModel{search: ti}
}

func (m *patternBrowserModel) setPatterns(ps []pattern.Pattern) {
	m.all = ps
	m.refilter()
}

func (m *patternBrowserModel) setSize(width, listHeight int) {
	m.width = width
	m.height = listHeight
	m.search.Width = max(10, width-6)
	m.clampCursor()
}

// refilter applies the shared ranker and prepares command highlight offsets.
func (m *patternBrowserModel) refilter() {
	value := m.search.Value()
	queryStart := strings.LastIndex(value, "|") + 1
	if queryStart != m.queryStart {
		m.queryStart = queryStart
		m.cursor = 0
		m.offset = 0
	}
	query := strings.TrimSpace(value[queryStart:])
	m.results = m.results[:0]
	for _, match := range patternsearch.Rank(query, m.all) {
		matched := make(map[int]struct{}, len(match.CommandMatches))
		for _, index := range match.CommandMatches {
			matched[index] = struct{}{}
		}
		m.results = append(m.results, result{pattern: match.Pattern, matched: matched})
	}
	m.clampCursor()
}

func (m *patternBrowserModel) moveCursor(delta int) {
	m.cursor += delta
	m.clampCursor()
}

// cycleCursor wraps completion selection for shell-style Tab navigation.
func (m *patternBrowserModel) cycleCursor(delta int) {
	if len(m.results) == 0 {
		return
	}
	m.cursor = (m.cursor + delta) % len(m.results)
	if m.cursor < 0 {
		m.cursor += len(m.results)
	}
	m.scrollIntoView()
}

func (m *patternBrowserModel) clampCursor() {
	if m.cursor >= len(m.results) {
		m.cursor = len(m.results) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.scrollIntoView()
}

func (m *patternBrowserModel) scrollIntoView() {
	visible := m.visibleSuggestions()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+visible {
		m.offset = m.cursor - visible + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

// visibleSuggestions caps the completion surface so the command bar remains
// primary while still adapting to short terminals.
func (m patternBrowserModel) visibleSuggestions() int {
	return min(maxSuggestions, max(1, m.height/itemHeight))
}

func (m *patternBrowserModel) current() (pattern.Pattern, bool) {
	if len(m.results) == 0 {
		return pattern.Pattern{}, false
	}
	return m.results[m.cursor].pattern, true
}

// clearSearch clears and reranks a non-empty query. The return value lets a
// parent screen distinguish "clear" from its own empty-search escape action.
func (m *patternBrowserModel) clearSearch() bool {
	if m.search.Value() == "" {
		return false
	}
	m.search.SetValue("")
	m.refilter()
	return true
}

// updateSearch sends text input through the shared search field and reranks.
func (m *patternBrowserModel) updateSearch(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	m.refilter()
	return cmd
}

// suggestionsView renders the compact completion list below the command bar.
func (m patternBrowserModel) suggestionsView(emptyMessage string) string {
	var b strings.Builder
	if len(m.results) == 0 {
		if len(m.all) == 0 {
			b.WriteString(styleDim.Render(emptyMessage))
		} else {
			b.WriteString(styleDim.Render("no matches"))
		}
		b.WriteString("\n")
	} else {
		visible := m.visibleSuggestions()
		end := min(m.offset+visible, len(m.results))
		for i := m.offset; i < end; i++ {
			res := m.results[i]
			selected := i == m.cursor
			marker := "  "
			cmdStyle := styleCommand
			if selected {
				marker = styleCursor.Render("▌ ")
				cmdStyle = styleCommandSelected
			}
			b.WriteString(marker)
			b.WriteString(ansi.Truncate(renderCommand(res.pattern.Command, res.matched, cmdStyle), max(1, m.width-2), "…"))
			b.WriteString("\n  ")
			b.WriteString(ansi.Truncate(renderMeta(res.pattern), max(1, m.width-2), "…"))
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(styleDim.Render(fmt.Sprintf("%d/%d completions", len(m.results), len(m.all))))
	b.WriteString("\n")
	return b.String()
}
