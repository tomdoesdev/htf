package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/tomdoesdev/htf/internal/pattern"
)

const (
	fieldCommand = iota
	fieldDescription
	fieldTags
	fieldCount
)

var fieldLabels = [fieldCount]string{"Command", "Description", "Tags (comma-separated)"}

// formModel is a single screen used for both add and edit; editID == 0
// means we're creating a new pattern.
type formModel struct {
	inputs [fieldCount]textinput.Model
	focus  int
	editID int64
	errMsg string
	width  int
}

func newFormModel() formModel {
	var m formModel
	for i := range m.inputs {
		ti := textinput.New()
		ti.Prompt = "  "
		m.inputs[i] = ti
	}
	m.inputs[fieldCommand].Placeholder = "e.g. tar -xzvf archive.tar.gz"
	m.inputs[fieldDescription].Placeholder = "what does it do / when do you reach for it?"
	m.inputs[fieldTags].Placeholder = "e.g. tar, compression, files"
	return m
}

// load prepares the form. Passing nil starts a blank add form;
// passing a pattern pre-fills it for editing.
func (m *formModel) load(p *pattern.Pattern) {
	m.errMsg = ""
	if p == nil {
		m.editID = 0
		for i := range m.inputs {
			m.inputs[i].SetValue("")
		}
	} else {
		m.editID = p.ID
		m.inputs[fieldCommand].SetValue(p.Command)
		m.inputs[fieldDescription].SetValue(p.Description)
		m.inputs[fieldTags].SetValue(p.TagString())
	}
	m.setFocus(fieldCommand)
}

func (m *formModel) setSize(width int) {
	m.width = width
	for i := range m.inputs {
		m.inputs[i].Width = max(10, width-8)
	}
}

func (m *formModel) setFocus(i int) {
	m.focus = ((i % fieldCount) + fieldCount) % fieldCount
	for j := range m.inputs {
		if j == m.focus {
			m.inputs[j].Focus()
		} else {
			m.inputs[j].Blur()
		}
	}
}

func (m *formModel) toPattern() pattern.Pattern {
	return pattern.Pattern{
		ID:          m.editID,
		Command:     strings.TrimSpace(m.inputs[fieldCommand].Value()),
		Description: strings.TrimSpace(m.inputs[fieldDescription].Value()),
		Tags:        pattern.ParseTags(m.inputs[fieldTags].Value()),
	}
}

func (m formModel) update(msg tea.Msg) (formModel, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		var cmd tea.Cmd
		m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		return m, cmd
	}

	save := func() (formModel, tea.Cmd) {
		p := m.toPattern()
		if p.Command == "" {
			m.errMsg = "command cannot be empty"
			m.setFocus(fieldCommand)
			return m, nil
		}
		return m, emit(saveRequestMsg{pattern: p})
	}

	switch {
	case key.Matches(keyMsg, formKeys.Save):
		return save()

	case key.Matches(keyMsg, formKeys.Cancel):
		return m, emit(closeFormMsg{})

	case key.Matches(keyMsg, formKeys.Next):
		m.setFocus(m.focus + 1)
		return m, nil

	case key.Matches(keyMsg, formKeys.Prev):
		m.setFocus(m.focus - 1)
		return m, nil

	case keyMsg.String() == "enter":
		// Enter advances through fields; on the last field it saves.
		if m.focus == fieldCount-1 {
			return save()
		}
		m.setFocus(m.focus + 1)
		return m, nil
	}

	// Editing after a validation failure clears stale feedback immediately.
	m.errMsg = ""
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	return m, cmd
}

func (m formModel) view() string {
	var b strings.Builder
	for i := range m.inputs {
		b.WriteString(styleFieldLabel.Render(fieldLabels[i]))
		b.WriteString("\n")
		b.WriteString(m.inputs[i].View())
		b.WriteString("\n\n")
	}
	if m.errMsg != "" {
		b.WriteString(styleError.Render("✗ " + m.errMsg))
		b.WriteString("\n")
	}
	return b.String()
}
