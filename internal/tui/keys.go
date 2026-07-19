package tui

import "github.com/charmbracelet/bubbles/key"

// Each screen exposes its own keymap. The keymaps implement
// help.KeyMap, so the bottom help bar automatically reflects whichever
// screen is active — adding a screen means adding a keymap here and the
// help stays context-aware for free.

// --- view screen -----------------------------------------------------

type viewKeyMap struct {
	Up      key.Binding
	Down    key.Binding
	Select  key.Binding
	Copy    key.Binding
	Add     key.Binding
	Edit    key.Binding
	Delete  key.Binding
	Build   key.Binding
	History key.Binding
	Clear   key.Binding
	Quit    key.Binding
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
	Select: key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "select"),
	),
	Copy: key.NewBinding(
		key.WithKeys("ctrl+y"),
		key.WithHelp("ctrl+y", "copy"),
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
	Build: key.NewBinding(
		key.WithKeys("ctrl+b"),
		key.WithHelp("ctrl+b", "build pipeline"),
	),
	History: key.NewBinding(
		key.WithKeys("ctrl+h"),
		key.WithHelp("ctrl+h", "history"),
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
	return []key.Binding{k.Select, k.Copy, k.Build, k.History, k.Add, k.Edit, k.Delete}
}

func (k viewKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Select, k.Copy},
		{k.Build, k.History, k.Add, k.Edit, k.Delete},
		{k.Clear, k.Quit},
	}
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

// --- pipeline builder ------------------------------------------------

type builderCommonKeyMap struct {
	Switch key.Binding
	Use    key.Binding
	Copy   key.Binding
	Back   key.Binding
}

var builderCommonKeys = builderCommonKeyMap{
	Switch: key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "switch pane")),
	Use:    key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "use pipeline")),
	Copy:   key.NewBinding(key.WithKeys("ctrl+y"), key.WithHelp("ctrl+y", "copy and exit")),
	Back:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "clear/back")),
}

type builderLibraryKeyMap struct {
	Up   key.Binding
	Down key.Binding
	Add  key.Binding
}

var builderLibraryKeys = builderLibraryKeyMap{
	Up:   key.NewBinding(key.WithKeys("up", "ctrl+p"), key.WithHelp("↑", "up")),
	Down: key.NewBinding(key.WithKeys("down", "ctrl+n"), key.WithHelp("↓", "down")),
	Add:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "add stage")),
}

func (k builderLibraryKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Add, builderCommonKeys.Switch, builderCommonKeys.Use, builderCommonKeys.Copy, builderCommonKeys.Back}
}

func (k builderLibraryKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Up, k.Down, k.Add}, {builderCommonKeys.Switch, builderCommonKeys.Use, builderCommonKeys.Copy}, {builderCommonKeys.Back}}
}

type builderPipelineKeyMap struct {
	Up      key.Binding
	Down    key.Binding
	Earlier key.Binding
	Later   key.Binding
	Edit    key.Binding
	Remove  key.Binding
}

var builderPipelineKeys = builderPipelineKeyMap{
	Up:      key.NewBinding(key.WithKeys("up", "ctrl+p"), key.WithHelp("↑", "select earlier")),
	Down:    key.NewBinding(key.WithKeys("down", "ctrl+n"), key.WithHelp("↓", "select later")),
	Earlier: key.NewBinding(key.WithKeys("left"), key.WithHelp("←", "move earlier")),
	Later:   key.NewBinding(key.WithKeys("right"), key.WithHelp("→", "move later")),
	Edit:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "edit fields")),
	Remove:  key.NewBinding(key.WithKeys("ctrl+x"), key.WithHelp("ctrl+x", "remove stage")),
}

func (k builderPipelineKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Edit, k.Remove, k.Earlier, k.Later, builderCommonKeys.Switch, builderCommonKeys.Use, builderCommonKeys.Copy}
}

func (k builderPipelineKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Up, k.Down, k.Earlier, k.Later}, {k.Edit, k.Remove, builderCommonKeys.Switch}, {builderCommonKeys.Use, builderCommonKeys.Copy, builderCommonKeys.Back}}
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
		key.WithHelp("ctrl+s", "use command"),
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

var stageFillKeys = fillKeyMap{
	Next: fillKeys.Next,
	Prev: fillKeys.Prev,
	Use: key.NewBinding(
		key.WithKeys("ctrl+s"),
		key.WithHelp("ctrl+s", "save stage"),
	),
	Cancel: fillKeys.Cancel,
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
