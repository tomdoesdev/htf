package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"htf/internal/history"
	"htf/internal/pattern"
	commandpipeline "htf/internal/pipeline"
)

type builderFocus uint8

const (
	builderLibraryFocus builderFocus = iota
	builderPipelineFocus
)

// builderModel owns the session-only pipeline and the searchable library used
// to append stages. Persistence and clipboard side effects stay at the root.
type builderModel struct {
	browser            patternBrowserModel
	pipeline           commandpipeline.Pipeline
	focus              builderFocus
	stageCursor        int
	stageOffset        int
	stageHeight        int
	width              int
	height             int
	status             string
	returnTo           Screen
	historicalDefaults bool
}

func newBuilderModel() builderModel {
	m := builderModel{browser: newPatternBrowserModel(), returnTo: ScreenView}
	m.setFocus(builderLibraryFocus)
	return m
}

// loadHistory replaces this temporary builder with a historical working copy.
// The root retains the user's normal builder separately until this copy closes.
func (m *builderModel) loadHistory(entry history.Entry) {
	m.pipeline = commandpipeline.Pipeline{}
	for _, stage := range entry.Stages {
		m.pipeline.Add(stage.Pattern, stage.Values)
	}
	m.returnTo = ScreenHistory
	m.historicalDefaults = true
	m.stageCursor = 0
	m.stageOffset = 0
	m.status = "historical pipeline loaded"
	m.setFocus(builderPipelineFocus)
	m.layout()
}

func (m *builderModel) setPatterns(patterns []pattern.Pattern) {
	m.browser.setPatterns(patterns)
}

// setSize divides available body height between the scrollable stage list and
// library results while reserving space for labels, search, preview, and status.
func (m *builderModel) setSize(width, height int) {
	m.width = width
	m.height = height
	m.layout()
}

func (m *builderModel) layout() {
	stageCount := max(1, m.pipeline.Len())
	m.stageHeight = min(stageCount, max(1, m.height/3))
	// Eight lines of builder chrome sit outside the two scrollable lists.
	m.browser.setSize(m.width, max(1, m.height-m.stageHeight-8))
	m.clampStageCursor()
}

func (m *builderModel) setFocus(focus builderFocus) {
	m.focus = focus
	if focus == builderLibraryFocus {
		m.browser.search.Focus()
	} else {
		m.browser.search.Blur()
	}
}

func (m *builderModel) toggleFocus() {
	if m.focus == builderLibraryFocus {
		m.setFocus(builderPipelineFocus)
	} else {
		m.setFocus(builderLibraryFocus)
	}
}

func (m *builderModel) clampStageCursor() {
	if m.stageCursor >= m.pipeline.Len() {
		m.stageCursor = m.pipeline.Len() - 1
	}
	if m.stageCursor < 0 {
		m.stageCursor = 0
	}
	if m.stageCursor < m.stageOffset {
		m.stageOffset = m.stageCursor
	}
	if m.stageCursor >= m.stageOffset+m.stageHeight {
		m.stageOffset = m.stageCursor - m.stageHeight + 1
	}
	maxOffset := max(0, m.pipeline.Len()-m.stageHeight)
	m.stageOffset = min(max(0, m.stageOffset), maxOffset)
}

func (m *builderModel) addStage(source pattern.Pattern, values map[string]string) {
	m.stageCursor = m.pipeline.Add(source, values)
	m.status = "stage added ✓"
	m.layout()
}

// commitStage applies a fill result. A negative index denotes a new stage;
// non-negative indexes update the snapshot already present in the pipeline.
func (m *builderModel) commitStage(index int, source pattern.Pattern, values map[string]string) {
	if index < 0 {
		m.addStage(source, values)
		return
	}
	if m.pipeline.UpdateValues(index, values) {
		m.stageCursor = index
		m.status = "stage updated ✓"
	}
	m.layout()
}

func (m builderModel) update(msg tea.Msg) (builderModel, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		if m.focus == builderLibraryFocus {
			return m, m.browser.updateSearch(msg)
		}
		return m, nil
	}

	m.status = ""
	switch {
	case key.Matches(keyMsg, builderCommonKeys.Use):
		if m.pipeline.Len() == 0 {
			m.status = "pipeline is empty"
			return m, nil
		}
		command := m.pipeline.Command()
		return m, emit(completeCommandMsg{entry: history.Pipeline(m.pipeline.Stages(), command)})

	case key.Matches(keyMsg, builderCommonKeys.Copy):
		if m.pipeline.Len() == 0 {
			m.status = "pipeline is empty"
			return m, nil
		}
		command := m.pipeline.Command()
		return m, emit(copyCommandMsg{entry: history.Pipeline(m.pipeline.Stages(), command), quit: true})

	case key.Matches(keyMsg, builderCommonKeys.Switch):
		m.toggleFocus()
		return m, nil

	case key.Matches(keyMsg, builderCommonKeys.Back):
		if m.browser.clearSearch() {
			return m, nil
		}
		return m, emit(closeBuilderMsg{returnTo: m.returnTo})
	}

	if m.focus == builderLibraryFocus {
		return m.updateLibrary(keyMsg)
	}
	return m.updatePipeline(keyMsg)
}

func (m builderModel) updateLibrary(keyMsg tea.KeyMsg) (builderModel, tea.Cmd) {
	switch {
	case key.Matches(keyMsg, builderLibraryKeys.Up):
		m.browser.moveCursor(-1)
		return m, nil
	case key.Matches(keyMsg, builderLibraryKeys.Down):
		m.browser.moveCursor(1)
		return m, nil
	case key.Matches(keyMsg, builderLibraryKeys.Add):
		source, ok := m.browser.current()
		if !ok {
			return m, nil
		}
		if source.HasPlaceholders() {
			return m, emit(openStageFillMsg{pattern: source, index: -1})
		}
		m.addStage(source, nil)
		return m, nil
	}
	return m, m.browser.updateSearch(keyMsg)
}

func (m builderModel) updatePipeline(keyMsg tea.KeyMsg) (builderModel, tea.Cmd) {
	switch {
	case key.Matches(keyMsg, builderPipelineKeys.Up):
		m.stageCursor--
		m.clampStageCursor()
	case key.Matches(keyMsg, builderPipelineKeys.Down):
		m.stageCursor++
		m.clampStageCursor()
	case key.Matches(keyMsg, builderPipelineKeys.Earlier):
		if m.pipeline.Move(m.stageCursor, m.stageCursor-1) {
			m.stageCursor--
			m.clampStageCursor()
		}
	case key.Matches(keyMsg, builderPipelineKeys.Later):
		if m.pipeline.Move(m.stageCursor, m.stageCursor+1) {
			m.stageCursor++
			m.clampStageCursor()
		}
	case key.Matches(keyMsg, builderPipelineKeys.Edit):
		stages := m.pipeline.Stages()
		if len(stages) == 0 {
			return m, nil
		}
		stage := stages[m.stageCursor]
		if !stage.Pattern().HasPlaceholders() {
			m.status = "selected stage has no fields to edit"
			return m, nil
		}
		return m, emit(openStageFillMsg{
			pattern:    stage.Pattern(),
			values:     stage.Values(),
			index:      m.stageCursor,
			historical: m.historicalDefaults,
		})
	case key.Matches(keyMsg, builderPipelineKeys.Remove):
		if m.pipeline.Remove(m.stageCursor) {
			m.status = "stage removed"
			m.layout()
		}
	}
	return m, nil
}

func (m builderModel) view() string {
	var b strings.Builder
	pipelineLabel := "pipeline"
	if m.focus == builderPipelineFocus {
		pipelineLabel = styleFieldLabel.Render(pipelineLabel)
	} else {
		pipelineLabel = styleDim.Render(pipelineLabel)
	}
	b.WriteString(pipelineLabel)
	b.WriteString(styleDim.Render(fmt.Sprintf(" (%d stages)", m.pipeline.Len())))
	b.WriteString("\n")

	stages := m.pipeline.Stages()
	if len(stages) == 0 {
		b.WriteString(styleDim.Render("  no stages — select a pattern below and press enter"))
		b.WriteString("\n")
	} else {
		end := min(m.stageOffset+m.stageHeight, len(stages))
		for i := m.stageOffset; i < end; i++ {
			selected := i == m.stageCursor
			marker := "  "
			commandStyle := styleCommand
			if selected {
				if m.focus == builderPipelineFocus {
					marker = styleCursor.Render("▌ ")
					commandStyle = styleCommandSelected
				} else {
					marker = styleDim.Render("▌ ")
				}
			}
			prefix := fmt.Sprintf("%d. ", i+1)
			available := max(1, m.width-len(prefix)-2)
			b.WriteString(marker)
			b.WriteString(styleDim.Render(prefix))
			b.WriteString(ansi.Truncate(commandStyle.Render(visibleText(stages[i].Command())), available, "…"))
			b.WriteString("\n")
		}
	}

	b.WriteString(styleDim.Render("built: "))
	preview := m.pipeline.Command()
	if preview == "" {
		preview = "—"
	}
	b.WriteString(ansi.Truncate(styleCommandSelected.Render(visibleText(preview)), max(1, m.width-7), "…"))
	b.WriteString("\n\n")

	libraryLabel := "pattern library"
	if m.focus == builderLibraryFocus {
		libraryLabel = styleFieldLabel.Render(libraryLabel)
	} else {
		libraryLabel = styleDim.Render(libraryLabel)
	}
	b.WriteString(libraryLabel)
	b.WriteString("\n")
	b.WriteString(m.browser.view(m.focus == builderLibraryFocus, "library is empty"))
	if m.status != "" {
		b.WriteString("  ")
		b.WriteString(styleConfirm.Render(m.status))
	}
	b.WriteString("\n")
	return b.String()
}
