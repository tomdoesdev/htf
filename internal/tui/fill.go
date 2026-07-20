package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/tomdoesdev/htf/internal/history"
	"github.com/tomdoesdev/htf/internal/pattern"
)

// fillModel prompts for a pattern's {{placeholders}} and returns the rendered
// command to the home editor for review before completion.
type fillModel struct {
	p      pattern.Pattern
	phs    []pattern.Placeholder
	inputs []textinput.Model
	focus  int
	width  int
}

func newFillModel() fillModel { return fillModel{} }

func (m *fillModel) load(p pattern.Pattern) {
	m.p = p
	m.phs = p.Placeholders()
	m.inputs = make([]textinput.Model, len(m.phs))
	for i, ph := range m.phs {
		ti := textinput.New()
		ti.Prompt = "  "
		// Defaults show as dim placeholder text; leaving the field
		// blank falls back to them, so typing never needs a clear.
		ti.Placeholder = ph.Default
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
		return m, emit(patternFilledMsg{pattern: m.p, values: m.values()})
	}

	switch {
	case key.Matches(keyMsg, fillKeys.Use):
		return use()

	case key.Matches(keyMsg, fillKeys.Copy):
		return m, emit(copyCommandMsg{entry: history.Single(m.p, m.values(), filledCommand()), quit: true})

	case key.Matches(keyMsg, fillKeys.Cancel):
		return m, emit(closeFillMsg{})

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
