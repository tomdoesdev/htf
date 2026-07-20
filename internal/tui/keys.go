package tui

import "github.com/charmbracelet/bubbles/key"

// Each screen exposes its own keymap. The keymaps implement
// help.KeyMap, so the bottom help bar automatically reflects whichever
// screen is active — adding a screen means adding a keymap here and the
// help stays context-aware for free.

// --- view screen -----------------------------------------------------

type viewKeyMap struct {
	Up        key.Binding
	Down      key.Binding
	CycleNext key.Binding
	CyclePrev key.Binding
	Buffer    key.Binding
	Echo      key.Binding
	Copy      key.Binding
	Add       key.Binding
	Edit      key.Binding
	Delete    key.Binding
	History   key.Binding
	ShowAll   key.Binding
	Clear     key.Binding
	Quit      key.Binding
}

var viewKeys = viewKeyMap{
	Up: key.NewBinding(
		key.WithKeys("up", "ctrl+p"),
		key.WithHelp("↑", "up"),
	),
	Down: key.NewBinding(
		key.WithKeys("down", "ctrl+n"),
		key.WithHelp("↓", "down"),
	),
	CycleNext: key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "next completion"),
	),
	CyclePrev: key.NewBinding(
		key.WithKeys("shift+tab"),
		key.WithHelp("shift+tab", "previous completion"),
	),
	Buffer: key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "add to buffer"),
	),
	Echo: key.NewBinding(
		key.WithKeys("ctrl+s"),
		key.WithHelp("ctrl+s", "echo and exit"),
	),
	Copy: key.NewBinding(
		key.WithKeys("ctrl+y"),
		key.WithHelp("ctrl+y", "copy and exit"),
	),
	Add: key.NewBinding(
		key.WithKeys("ctrl+a"),
		key.WithHelp("ctrl+a", "add"),
	),
	Edit: key.NewBinding(
		key.WithKeys("ctrl+e"),
		key.WithHelp("ctrl+e", "edit"),
	),
	Delete: key.NewBinding(
		key.WithKeys("ctrl+x"),
		key.WithHelp("ctrl+x", "delete"),
	),
	History: key.NewBinding(
		key.WithKeys("ctrl+h"),
		key.WithHelp("ctrl+h", "history"),
	),
	ShowAll: key.NewBinding(
		key.WithKeys("ctrl+g"),
		key.WithHelp("ctrl+g", "show less relevant"),
	),
	Clear: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "clear/quit"),
	),
	Quit: key.NewBinding(
		key.WithKeys("ctrl+c"),
		key.WithHelp("ctrl+c", "quit"),
	),
}

func (k viewKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Add, k.ShowAll, k.CycleNext, k.Buffer, k.Echo, k.Copy}
}

func (k viewKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.CycleNext, k.CyclePrev, k.Buffer},
		{k.Echo, k.Copy},
		{k.History, k.ShowAll, k.Add, k.Edit, k.Delete},
		{k.Clear, k.Quit},
	}
}

// acceptedViewKeyMap omits completion-management actions once the input has
// become an ordinary editable command.
type acceptedViewKeyMap struct{ Back key.Binding }

var acceptedViewKeys = acceptedViewKeyMap{
	Back: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "undo/back")),
}

func (acceptedViewKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{viewKeys.Echo, viewKeys.Copy, viewKeys.History, viewKeys.Add, acceptedViewKeys.Back}
}

func (acceptedViewKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{viewKeys.Echo, viewKeys.Copy}, {viewKeys.History, viewKeys.Add}, {acceptedViewKeys.Back, viewKeys.Quit}}
}

// --- command history -------------------------------------------------

type historyKeyMap struct {
	Up     key.Binding
	Down   key.Binding
	Reuse  key.Binding
	Copy   key.Binding
	Delete key.Binding
	Back   key.Binding
}

var historyKeys = historyKeyMap{
	Up:     key.NewBinding(key.WithKeys("up", "ctrl+p"), key.WithHelp("↑", "up")),
	Down:   key.NewBinding(key.WithKeys("down", "ctrl+n"), key.WithHelp("↓", "down")),
	Reuse:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "reuse")),
	Copy:   key.NewBinding(key.WithKeys("ctrl+y"), key.WithHelp("ctrl+y", "copy exact")),
	Delete: key.NewBinding(key.WithKeys("ctrl+x"), key.WithHelp("ctrl+x", "delete")),
	Back:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "clear/back")),
}

func (k historyKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Reuse, k.Copy, k.Delete, k.Back}
}

func (k historyKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Up, k.Down, k.Reuse}, {k.Copy, k.Delete, k.Back}}
}

// --- delete confirmation ---------------------------------------------

type confirmKeyMap struct {
	Yes key.Binding
	No  key.Binding
}

var confirmKeys = confirmKeyMap{
	Yes: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "confirm delete")),
	No:  key.NewBinding(key.WithKeys("n", "esc"), key.WithHelp("n/esc", "cancel")),
}

func (k confirmKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Yes, k.No}
}

func (k confirmKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Yes, k.No}}
}

// --- add/edit form ---------------------------------------------------

type formKeyMap struct {
	Next   key.Binding
	Prev   key.Binding
	Save   key.Binding
	Cancel key.Binding
}

var formKeys = formKeyMap{
	Next: key.NewBinding(
		key.WithKeys("tab", "down"),
		key.WithHelp("tab", "next field"),
	),
	Prev: key.NewBinding(
		key.WithKeys("shift+tab", "up"),
		key.WithHelp("shift+tab", "prev field"),
	),
	Save: key.NewBinding(
		key.WithKeys("ctrl+s"),
		key.WithHelp("ctrl+s", "save"),
	),
	Cancel: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "cancel"),
	),
}

func (k formKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Next, k.Save, k.Cancel}
}

func (k formKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Next, k.Prev}, {k.Save, k.Cancel}}
}

// --- placeholder fill screen -----------------------------------------

type fillKeyMap struct {
	Next   key.Binding
	Prev   key.Binding
	Use    key.Binding
	Copy   key.Binding
	Cancel key.Binding
}

var fillKeys = fillKeyMap{
	Next: key.NewBinding(
		key.WithKeys("tab", "down"),
		key.WithHelp("tab", "next blank"),
	),
	Prev: key.NewBinding(
		key.WithKeys("shift+tab", "up"),
		key.WithHelp("shift+tab", "prev blank"),
	),
	Use: key.NewBinding(
		key.WithKeys("ctrl+s"),
		key.WithHelp("ctrl+s", "add to buffer"),
	),
	Copy: key.NewBinding(
		key.WithKeys("ctrl+y"),
		key.WithHelp("ctrl+y", "copy and exit"),
	),
	Cancel: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "back"),
	),
}

func (k fillKeyMap) ShortHelp() []key.Binding {
	bindings := []key.Binding{k.Next, k.Use}
	if k.Copy.Enabled() {
		bindings = append(bindings, k.Copy)
	}
	return append(bindings, k.Cancel)
}

func (k fillKeyMap) FullHelp() [][]key.Binding {
	actions := []key.Binding{k.Use}
	if k.Copy.Enabled() {
		actions = append(actions, k.Copy)
	}
	actions = append(actions, k.Cancel)
	return [][]key.Binding{{k.Next, k.Prev}, actions}
}
