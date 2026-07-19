package tui

import (
	"fmt"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sahilm/fuzzy"

	"htf/internal/pattern"
	"htf/internal/store"
)

// searchMode selects the ranking strategy for the query.
type searchMode int

const (
	modeFuzzy searchMode = iota // character-level, fzf-style
	modeFTS                     // word/phrase, SQLite FTS5 bm25
)

func (m searchMode) String() string {
	if m == modeFTS {
		return "fts"
	}
	return "fuzzy"
}

// result is a pattern plus the character positions (byte offsets into
// the command) that matched the current query, used for highlighting.
type result struct {
	pattern pattern.Pattern
	matched map[int]struct{}
}

// patternSource adapts a pattern slice to fuzzy.Source.
type patternSource []pattern.Pattern

func (s patternSource) String(i int) string { return s[i].SearchText() }
func (s patternSource) Len() int            { return len(s) }

const itemHeight = 2 // lines per rendered pattern

type viewModel struct {
	search        textinput.Model
	searcher      store.Searcher
	mode          searchMode
	all           []pattern.Pattern
	results       []result
	cursor        int
	offset        int
	confirmDelete bool
	status        string // transient feedback: copied, fts errors, …
	width         int
	height        int // lines available for the results list
}

func newViewModel(searcher store.Searcher) viewModel {
	ti := textinput.New()
	ti.Placeholder = "type to search commands, descriptions, tags…"
	ti.Prompt = "🔍 "
	ti.Focus()
	return viewModel{search: ti, searcher: searcher}
}

func (m *viewModel) setPatterns(ps []pattern.Pattern) {
	m.all = ps
	m.refilter()
}

func (m *viewModel) setSize(width, listHeight int) {
	m.width = width
	m.height = listHeight
	m.search.Width = max(10, width-6)
	m.clampCursor()
}

// refilter recomputes results from the current query and mode.
func (m *viewModel) refilter() {
	query := strings.TrimSpace(m.search.Value())
	m.results = m.results[:0]

	switch {
	case query == "":
		for _, p := range m.all {
			m.results = append(m.results, result{pattern: p})
		}

	case m.mode == modeFTS:
		matches, err := m.searcher.SearchFTS(query)
		if err != nil {
			m.status = err.Error()
			break
		}
		for _, match := range matches {
			matched := make(map[int]struct{}, len(match.CommandMatches))
			for _, idx := range match.CommandMatches {
				matched[idx] = struct{}{}
			}
			m.results = append(m.results, result{pattern: match.Pattern, matched: matched})
		}

	default: // fuzzy
		for _, match := range fuzzy.FindFrom(query, patternSource(m.all)) {
			p := m.all[match.Index]
			matched := make(map[int]struct{}, len(match.MatchedIndexes))
			for _, idx := range match.MatchedIndexes {
				if idx < len(p.Command) {
					matched[idx] = struct{}{}
				}
			}
			m.results = append(m.results, result{pattern: p, matched: matched})
		}
	}
	m.clampCursor()
}

func (m *viewModel) clampCursor() {
	if m.cursor >= len(m.results) {
		m.cursor = len(m.results) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.scrollIntoView()
}

func (m *viewModel) scrollIntoView() {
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

func (m *viewModel) current() (pattern.Pattern, bool) {
	if len(m.results) == 0 {
		return pattern.Pattern{}, false
	}
	return m.results[m.cursor].pattern, true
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
		m.cursor--
		m.clampCursor()
		return m, nil

	case key.Matches(keyMsg, viewKeys.Down):
		m.cursor++
		m.clampCursor()
		return m, nil

	case key.Matches(keyMsg, viewKeys.Select):
		p, ok := m.current()
		if !ok {
			return m, nil
		}
		if p.HasPlaceholders() {
			return m, emit(openFillMsg{pattern: p})
		}
		return m, emit(selectPatternMsg{id: p.ID, command: p.Command})

	case key.Matches(keyMsg, viewKeys.Copy):
		if p, ok := m.current(); ok {
			if err := clipboard.WriteAll(p.Command); err != nil {
				m.status = "copy failed: " + err.Error()
			} else {
				m.status = "copied to clipboard ✓"
			}
		}
		return m, nil

	case key.Matches(keyMsg, viewKeys.Mode):
		if m.mode == modeFuzzy && !m.searcher.SupportsFTS() {
			m.status = "fts unavailable — rebuild with: go build -tags sqlite_fts5"
			return m, nil
		}
		if m.mode == modeFuzzy {
			m.mode = modeFTS
		} else {
			m.mode = modeFuzzy
		}
		m.refilter()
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

	case key.Matches(keyMsg, viewKeys.Clear):
		if m.search.Value() != "" {
			m.search.SetValue("")
			m.refilter()
			return m, nil
		}
		return m, tea.Quit
	}

	// Everything else goes to the search input.
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	m.refilter()
	return m, cmd
}

func (m viewModel) view() string {
	var b strings.Builder

	b.WriteString(m.search.View())
	b.WriteString("\n\n")

	if len(m.results) == 0 {
		if len(m.all) == 0 {
			b.WriteString(styleDim.Render("library is empty — press ctrl+a to add your first pattern"))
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
				marker = styleCursor.Render("▌ ")
				cmdStyle = styleCommandSelected
			}
			b.WriteString(marker)
			b.WriteString(renderCommand(res.pattern.Command, res.matched, cmdStyle))
			b.WriteString("\n")

			b.WriteString("  ")
			b.WriteString(renderMeta(res.pattern))
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(styleDim.Render(
		fmt.Sprintf("%d/%d patterns · %s", len(m.results), len(m.all), m.mode),
	))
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
		return base.Render(cmd)
	}
	var b strings.Builder
	for i, r := range cmd {
		if _, ok := matched[i]; ok {
			b.WriteString(styleMatch.Render(string(r)))
		} else {
			b.WriteString(base.Render(string(r)))
		}
	}
	return b.String()
}

func renderMeta(p pattern.Pattern) string {
	parts := make([]string, 0, 2)
	if p.Description != "" {
		parts = append(parts, styleDim.Render(truncate(p.Description, 70)))
	}
	if len(p.Tags) > 0 {
		tags := make([]string, len(p.Tags))
		for i, t := range p.Tags {
			tags[i] = "#" + t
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
