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
	confirmDelete   bool
	status          string // transient completion and clipboard feedback
	accepted        *history.Entry
	acceptedDisplay string
	previousInput   string
	acceptedReturn  Screen
	bufferedPipes   int
	segmentOpen     bool
}

func newViewModel() viewModel {
	return viewModel{patternBrowserModel: newPatternBrowserModel()}
}

// clone keeps a restorable command draft while history temporarily replaces
// the home editor with an older command.
func (m viewModel) clone() viewModel {
	copy := m
	if m.accepted != nil {
		entry := m.accepted.Clone()
		copy.accepted = &entry
	}
	return copy
}

// acceptPattern completes the current intent with a rendered saved pattern.
// The source snapshot remains attached so final edits retain useful history.
func (m *viewModel) acceptPattern(source pattern.Pattern, values map[string]string) {
	command := pattern.Fill(source.Command, values)
	buffer := replaceCurrentSegment(m.search.Value(), command)
	if m.accepted == nil {
		entry := history.Single(source, values, buffer)
		m.accept(entry, m.search.Value(), ScreenView)
		return
	}

	entry := m.accepted.Clone()
	entry.Command = buffer
	entry.Stages = append(entry.Stages, history.Stage{
		Pattern: source,
		Values:  source.ResolveValues(values),
	})
	if entry.Kind == history.KindAdHoc || len(entry.Stages) > 1 {
		entry.Kind = history.KindPipeline
	}
	m.setBuffer(entry)
}

// acceptHistory loads the recorded command exactly; legacy pipelines remain
// usable without retaining their removed structural editor.
func (m *viewModel) acceptHistory(entry history.Entry) {
	m.accept(entry.Clone(), "", ScreenHistory)
}

func (m *viewModel) accept(entry history.Entry, previous string, returnTo Screen) {
	m.previousInput = previous
	m.acceptedReturn = returnTo
	m.setBuffer(entry)
}

func (m *viewModel) setBuffer(entry history.Entry) {
	m.accepted = &entry
	m.acceptedDisplay = visibleText(entry.Command)
	m.bufferedPipes = strings.Count(m.acceptedDisplay, "|")
	m.segmentOpen = false
	m.search.SetValue(m.acceptedDisplay)
	m.search.CursorEnd()
	m.status = ""
}

func (m *viewModel) cancelAccepted() {
	m.search.SetValue(m.previousInput)
	m.search.CursorEnd()
	m.accepted = nil
	m.acceptedDisplay = ""
	m.previousInput = ""
	m.acceptedReturn = ScreenView
	m.bufferedPipes = 0
	m.segmentOpen = false
	m.refilter()
}

// syncSegmentCompletion opens completion whenever the editable buffer gains a
// pipe beyond the last accepted stage. Filtering itself is scoped by refilter.
func (m *viewModel) syncSegmentCompletion() {
	if m.accepted == nil {
		return
	}
	m.segmentOpen = strings.Count(m.search.Value(), "|") > m.bufferedPipes
	if m.segmentOpen {
		m.refilter()
	}
}

// replaceCurrentSegment preserves the pipeline prefix and spacing while
// replacing only the text after its last delimiter.
func replaceCurrentSegment(buffer, command string) string {
	delimiter := strings.LastIndex(buffer, "|")
	if delimiter < 0 {
		return command
	}
	suffix := buffer[delimiter+1:]
	trimmed := strings.TrimLeft(suffix, " \t")
	leading := suffix[:len(suffix)-len(trimmed)]
	return buffer[:delimiter+1] + leading + command
}

// commandEntry returns the exact editor value with its accepted source, or an
// ad-hoc history entry when the user typed a command without completion.
func (m viewModel) commandEntry() (history.Entry, bool) {
	command := m.search.Value()
	if strings.TrimSpace(command) == "" {
		return history.Entry{}, false
	}
	if m.accepted == nil {
		return history.AdHoc(command), true
	}
	entry := m.accepted.Clone()
	if command != m.acceptedDisplay {
		entry.Command = command
	}
	return entry, true
}

func (m viewModel) update(msg tea.Msg) (viewModel, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		if m.accepted == nil {
			m.refilter()
		} else {
			m.syncSegmentCompletion()
		}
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

	echoCommand := func() (viewModel, tea.Cmd) {
		entry, ok := m.commandEntry()
		if !ok {
			m.status = "command is empty"
			return m, nil
		}
		return m, emit(completeCommandMsg{entry: entry})
	}
	copyCommand := func() (viewModel, tea.Cmd) {
		entry, ok := m.commandEntry()
		if !ok {
			m.status = "command is empty"
			return m, nil
		}
		return m, emit(copyCommandMsg{entry: entry, quit: true})
	}

	switch {
	case key.Matches(keyMsg, viewKeys.Echo):
		return echoCommand()

	case key.Matches(keyMsg, viewKeys.Copy):
		return copyCommand()

	case key.Matches(keyMsg, viewKeys.Add):
		return m, emit(openFormMsg{})

	case key.Matches(keyMsg, viewKeys.History):
		return m, emit(openHistoryMsg{})

	case key.Matches(keyMsg, viewKeys.Clear):
		if m.accepted != nil {
			if m.acceptedReturn == ScreenHistory {
				return m, emit(cancelHistoryReuseMsg{})
			}
			m.cancelAccepted()
			return m, nil
		}
		if m.clearSearch() {
			return m, nil
		}
		return m, tea.Quit

	case key.Matches(keyMsg, viewKeys.Buffer):
		if m.accepted != nil && !m.segmentOpen {
			return m, nil
		}
		p, ok := m.current()
		if !ok {
			m.status = "no completion"
			return m, nil
		}
		if p.HasPlaceholders() {
			return m, emit(openFillMsg{pattern: p})
		}
		m.acceptPattern(p, nil)
		return m, nil
	}

	// Suggestions and their management actions are intentionally unavailable
	// once Enter adds a pattern to the editable command buffer.
	if m.accepted != nil && !m.segmentOpen {
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		m.syncSegmentCompletion()
		return m, cmd
	}

	switch {
	case key.Matches(keyMsg, viewKeys.CycleNext):
		m.cycleCursor(1)
		return m, nil

	case key.Matches(keyMsg, viewKeys.CyclePrev):
		m.cycleCursor(-1)
		return m, nil

	case key.Matches(keyMsg, viewKeys.Up):
		m.moveCursor(-1)
		return m, nil

	case key.Matches(keyMsg, viewKeys.Down):
		m.moveCursor(1)
		return m, nil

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

	}

	// Everything else goes to the search input.
	cmd := m.updateSearch(msg)
	if m.accepted != nil {
		m.syncSegmentCompletion()
	}
	return m, cmd
}

func (m viewModel) view() string {
	var b strings.Builder
	b.WriteString(visibleText(m.search.View()))
	b.WriteString("\n")
	if m.accepted == nil || m.segmentOpen {
		b.WriteString("\n")
		b.WriteString(styleFieldLabel.Render("completions"))
		b.WriteString("\n")
		b.WriteString(m.suggestionsView("no saved patterns — press ctrl+a to add one"))
	} else {
		b.WriteString(styleDim.Render(m.acceptedSource()))
		b.WriteString("\n\n")
	}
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

func (m viewModel) acceptedSource() string {
	if m.acceptedReturn == ScreenHistory {
		return "loaded from history · esc returns to history"
	}
	if len(m.accepted.Stages) == 0 {
		return "command buffer · esc restores input"
	}
	return "buffered from " + truncate(visibleText(m.accepted.Stages[0].Pattern.Command), 60) + " · esc restores input"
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
