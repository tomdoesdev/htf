package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"htf/internal/history"
	"htf/internal/pattern"
)

// fillModel prompts for values for a pattern's {{placeholders}} and
// shows a live preview of the substituted command before handing it
// back for selection.
type fillContext uint8

const (
	fillStandalone fillContext = iota
	fillPipelineStage
)

type fillModel struct {
	p          pattern.Pattern
	phs        []pattern.Placeholder
	inputs     []textinput.Model
	focus      int
	width      int
	context    fillContext
	stageIndex int
	fallback   map[string]string
	returnTo   Screen
}

func newFillModel() fillModel { return fillModel{} }

func (m *fillModel) load(p pattern.Pattern) {
	m.loadWithValues(p, nil, nil, fillStandalone, -1, ScreenView)
}

// loadStage prepares a fill form that returns values to the pipeline builder.
// Existing explicit values are restored when editing an assembled stage.
func (m *fillModel) loadStage(p pattern.Pattern, values map[string]string, index int) {
	m.loadWithValues(p, values, nil, fillPipelineStage, index, ScreenBuild)
}

// loadHistory uses historical values as fallbacks rather than prefilled text,
// matching normal template-default behavior while allowing easy overrides.
func (m *fillModel) loadHistory(p pattern.Pattern, fallback map[string]string) {
	m.loadWithValues(p, nil, fallback, fillStandalone, -1, ScreenHistory)
}

func (m *fillModel) loadHistoricalStage(p pattern.Pattern, fallback map[string]string, index int) {
	m.loadWithValues(p, nil, fallback, fillPipelineStage, index, ScreenBuild)
}

func (m *fillModel) loadWithValues(p pattern.Pattern, values, fallback map[string]string, context fillContext, index int, returnTo Screen) {
	m.p = p
	m.phs = p.Placeholders()
	m.context = context
	m.stageIndex = index
	m.fallback = cloneStringMap(fallback)
	m.returnTo = returnTo
	m.inputs = make([]textinput.Model, len(m.phs))
	for i, ph := range m.phs {
		ti := textinput.New()
		ti.Prompt = "  "
		// Defaults show as dim placeholder text; leaving the field
		// blank falls back to them, so typing never needs a clear.
		ti.Placeholder = ph.Default
		if value, ok := fallback[ph.Name]; ok {
			ti.Placeholder = value
		}
		if value, ok := values[ph.Name]; ok {
			ti.SetValue(value)
		}
		ti.Width = max(10, m.width-8)
		m.inputs[i] = ti
	}
	m.setFocus(0)
}

func (m *fillModel) setSize(width int) {
	m.width = width
	for i := range m.inputs {
		m.inputs[i].Width = max(10, width-8)
	}
}

func (m *fillModel) setFocus(i int) {
	if len(m.inputs) == 0 {
		return
	}
	n := len(m.inputs)
	m.focus = ((i % n) + n) % n
	for j := range m.inputs {
		if j == m.focus {
			m.inputs[j].Focus()
		} else {
			m.inputs[j].Blur()
		}
	}
}

func (m *fillModel) values() map[string]string {
	vals := make(map[string]string, len(m.phs))
	for i, ph := range m.phs {
		if v := m.inputs[i].Value(); strings.TrimSpace(v) != "" {
			vals[ph.Name] = v
		} else if fallback, ok := m.fallback[ph.Name]; ok {
			vals[ph.Name] = fallback
		}
	}
	return vals
}

func (m fillModel) update(msg tea.Msg) (fillModel, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		if len(m.inputs) == 0 {
			return m, nil
		}
		var cmd tea.Cmd
		m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		return m, cmd
	}

	filledCommand := func() string {
		// Keep both completion actions on the same rendering path so copy
		// can never diverge from the command shown in the live preview.
		return pattern.Fill(m.p.Command, m.values())
	}
	use := func() (fillModel, tea.Cmd) {
		if m.context == fillPipelineStage {
			return m, emit(stageFilledMsg{pattern: m.p, values: m.values(), index: m.stageIndex})
		}
		return m, emit(completeCommandMsg{entry: history.Single(m.p, m.values(), filledCommand())})
	}

	switch {
	case key.Matches(keyMsg, fillKeys.Use):
		return use()

	case key.Matches(keyMsg, fillKeys.Copy):
		if m.context == fillPipelineStage {
			return m, nil
		}
		return m, emit(copyCommandMsg{entry: history.Single(m.p, m.values(), filledCommand()), quit: true})

	case key.Matches(keyMsg, fillKeys.Cancel):
		return m, emit(closeFillMsg{returnTo: m.returnTo})

	case key.Matches(keyMsg, fillKeys.Next):
		m.setFocus(m.focus + 1)
		return m, nil

	case key.Matches(keyMsg, fillKeys.Prev):
		m.setFocus(m.focus - 1)
		return m, nil

	case keyMsg.String() == "enter":
		// Enter advances through blanks; on the last one it fires.
		if m.focus == len(m.inputs)-1 {
			return use()
		}
		m.setFocus(m.focus + 1)
		return m, nil
	}

	if len(m.inputs) == 0 {
		return m, nil
	}
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	return m, cmd
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	copy := make(map[string]string, len(values))
	for name, value := range values {
		copy[name] = value
	}
	return copy
}

func (m fillModel) view() string {
	var b strings.Builder

	b.WriteString(styleDim.Render("template: "))
	b.WriteString(styleCommand.Render(m.p.Command))
	b.WriteString("\n\n")

	for i, ph := range m.phs {
		b.WriteString(styleFieldLabel.Render(ph.Name))
		b.WriteString("\n")
		b.WriteString(m.inputs[i].View())
		b.WriteString("\n\n")
	}

	b.WriteString(styleDim.Render("preview:  "))
	b.WriteString(styleCommandSelected.Render(pattern.FillPreview(m.p.Command, m.values())))
	b.WriteString("\n")
	return b.String()
}
