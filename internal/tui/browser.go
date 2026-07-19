package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"htf/internal/pattern"
	patternsearch "htf/internal/search"
)

// result pairs a pattern with byte offsets used to highlight command matches.
type result struct {
	pattern pattern.Pattern
	matched map[int]struct{}
}

const itemHeight = 2 // lines per rendered pattern

// patternBrowserModel owns the search, ranking, cursor, and scrolling behavior
// shared by the main library and pipeline builder screens. Screen-specific
// actions remain in their parent models.
type patternBrowserModel struct {
	search  textinput.Model
	all     []pattern.Pattern
	results []result
	cursor  int
	offset  int
	width   int
	height  int // lines available for the results list
}

func newPatternBrowserModel() patternBrowserModel {
	ti := textinput.New()
	ti.Placeholder = "type to search commands, descriptions, tags…"
	ti.Prompt = "🔍 "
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
	query := strings.TrimSpace(m.search.Value())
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
	visible := max(1, m.height/itemHeight)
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

// view renders the complete searchable library pane. active controls whether
// the selected command uses the strong focus style.
func (m patternBrowserModel) view(active bool, emptyMessage string) string {
	var b strings.Builder
	b.WriteString(m.search.View())
	b.WriteString("\n\n")

	if len(m.results) == 0 {
		if len(m.all) == 0 {
			b.WriteString(styleDim.Render(emptyMessage))
		} else {
			b.WriteString(styleDim.Render("no matches"))
		}
		b.WriteString("\n")
	} else {
		visible := max(1, m.height/itemHeight)
		end := min(m.offset+visible, len(m.results))
		for i := m.offset; i < end; i++ {
			res := m.results[i]
			selected := i == m.cursor
			marker := "  "
			cmdStyle := styleCommand
			if selected {
				if active {
					marker = styleCursor.Render("▌ ")
					cmdStyle = styleCommandSelected
				} else {
					marker = styleDim.Render("▌ ")
				}
			}
			b.WriteString(marker)
			b.WriteString(ansi.Truncate(renderCommand(res.pattern.Command, res.matched, cmdStyle), max(1, m.width-2), "…"))
			b.WriteString("\n  ")
			b.WriteString(ansi.Truncate(renderMeta(res.pattern), max(1, m.width-2), "…"))
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(styleDim.Render(fmt.Sprintf("%d/%d patterns", len(m.results), len(m.all))))
	b.WriteString("\n")
	return b.String()
}
