// Package tui implements the htf terminal UI on top of Bubble Tea.
//
// Architecture: App is the root model. It owns the store, routes
// messages, and switches between screens. Each screen is a self-
// contained sub-model (viewModel, formModel) that communicates intent
// back to the root via typed messages (completeCommandMsg, saveRequestMsg,
// …) rather than touching the store directly. Adding a screen means:
// a new sub-model + keymap, a Screen constant, and a routing case here.
package tui

import (
	"fmt"
	"os"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/help"
	tea "github.com/charmbracelet/bubbletea"

	"htf/internal/history"
	"htf/internal/pattern"
	"htf/internal/store"
)

// Screen identifies which sub-model is active.
type Screen int

const (
	ScreenView Screen = iota
	ScreenAdd
	ScreenEdit
	ScreenFill
	ScreenBuild
	ScreenHistory
)

func (s Screen) title() string {
	switch s {
	case ScreenAdd:
		return "htf · add pattern"
	case ScreenEdit:
		return "htf · edit pattern"
	case ScreenFill:
		return "htf · fill in the blanks"
	case ScreenBuild:
		return "htf · build pipeline"
	case ScreenHistory:
		return "htf · command history"
	default:
		return "htf · how the f*ck do i…"
	}
}

// --- messages --------------------------------------------------------

type (
	patternsMsg        []pattern.Pattern
	historyMsg         []history.Entry
	errMsg             struct{ err error }
	savedMsg           struct{}
	deletedMsg         struct{}
	historyDeletedMsg  struct{}
	completeCommandMsg struct{ entry history.Entry }
	copyCommandMsg     struct {
		entry history.Entry
		quit  bool
	}
	copyResultMsg struct {
		err  error
		quit bool
	}
	openFormMsg      struct{ edit *pattern.Pattern }
	openFillMsg      struct{ pattern pattern.Pattern }
	openBuilderMsg   struct{}
	closeBuilderMsg  struct{ returnTo Screen }
	openHistoryMsg   struct{}
	closeHistoryMsg  struct{}
	reuseHistoryMsg  struct{ entry history.Entry }
	openStageFillMsg struct {
		pattern    pattern.Pattern
		values     map[string]string
		index      int
		historical bool
	}
	stageFilledMsg struct {
		pattern pattern.Pattern
		values  map[string]string
		index   int
	}
	closeFillMsg            struct{ returnTo Screen }
	closeFormMsg            struct{}
	saveRequestMsg          struct{ pattern pattern.Pattern }
	deleteRequestMsg        struct{ id int64 }
	deleteHistoryRequestMsg struct{ id int64 }
)

// emit wraps a message in a tea.Cmd so sub-models can signal the root.
func emit(msg tea.Msg) tea.Cmd {
	return func() tea.Msg { return msg }
}

// --- root model ------------------------------------------------------

// App is the root Bubble Tea model.
type App struct {
	store        store.Store
	screen       Screen
	view         viewModel
	form         formModel
	fill         fillModel
	builder      builderModel
	history      historyModel
	builderDraft *builderModel
	help         help.Model

	width  int
	height int
	err    error

	// writeClipboard is injected at the application boundary so clipboard
	// outcomes can be tested without depending on a desktop session.
	writeClipboard func(string) error

	// Selected holds the command completed by a TUI flow; main() prints it to
	// stdout after the program exits so terminal rendering cannot contaminate it.
	Selected string
}

// New builds the root model around a store.
func New(s store.Store) App {
	return App{
		store:          s,
		view:           newViewModel(),
		form:           newFormModel(),
		fill:           newFillModel(),
		builder:        newBuilderModel(),
		history:        newHistoryModel(),
		help:           help.New(),
		writeClipboard: clipboard.WriteAll,
	}
}

func (a App) Init() tea.Cmd {
	return tea.Batch(a.loadPatterns(), a.loadHistory())
}

func (a App) loadPatterns() tea.Cmd {
	return func() tea.Msg {
		ps, err := a.store.List()
		if err != nil {
			return errMsg{err}
		}
		return patternsMsg(ps)
	}
}

func (a App) loadHistory() tea.Cmd {
	return func() tea.Msg {
		entries, err := a.store.ListHistory()
		if err != nil {
			return errMsg{err}
		}
		return historyMsg(entries)
	}
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.layout()
		return a, nil

	case tea.KeyMsg:
		// Global quit; everything else is screen-local.
		if msg.String() == "ctrl+c" {
			return a, tea.Quit
		}
		a.err = nil

	case errMsg:
		a.err = msg.err
		return a, nil

	case patternsMsg:
		a.view.setPatterns(msg)
		a.builder.setPatterns(msg)
		return a, nil

	case historyMsg:
		a.history.setEntries(msg)
		return a, nil

	// --- intents from sub-models --------------------------------

	case completeCommandMsg:
		entry := msg.entry.WithAction(history.ActionStdout)
		a.Selected = entry.Command
		return a, func() tea.Msg {
			// History and usage are best effort: neither a stale source nor a
			// persistence failure may prevent the requested stdout completion.
			_ = a.store.AppendHistory(entry)
			for _, id := range entry.PatternIDs() {
				_ = a.store.Touch(id)
			}
			return tea.Quit()
		}

	case copyCommandMsg:
		return a, a.copyCommand(msg.entry, msg.quit)

	case copyResultMsg:
		return a.handleCopyResult(msg)

	case openFormMsg:
		if msg.edit != nil {
			a.screen = ScreenEdit
		} else {
			a.screen = ScreenAdd
		}
		a.form.load(msg.edit)
		return a, nil

	case openFillMsg:
		a.screen = ScreenFill
		a.fill.load(msg.pattern)
		return a, nil

	case openBuilderMsg:
		a.screen = ScreenBuild
		return a, nil

	case closeBuilderMsg:
		if msg.returnTo == ScreenHistory && a.builderDraft != nil {
			a.builder = *a.builderDraft
			a.builder.setPatterns(a.view.all)
			a.builderDraft = nil
		}
		a.screen = msg.returnTo
		return a, nil

	case openHistoryMsg:
		a.screen = ScreenHistory
		return a, a.loadHistory()

	case closeHistoryMsg:
		a.screen = ScreenView
		return a, nil

	case reuseHistoryMsg:
		return a.reuseHistory(msg.entry)

	case openStageFillMsg:
		a.screen = ScreenFill
		if msg.historical {
			a.fill.loadHistoricalStage(msg.pattern, msg.values, msg.index)
		} else {
			a.fill.loadStage(msg.pattern, msg.values, msg.index)
		}
		return a, nil

	case stageFilledMsg:
		a.builder.commitStage(msg.index, msg.pattern, msg.values)
		a.screen = ScreenBuild
		return a, nil

	case closeFillMsg:
		a.screen = msg.returnTo
		return a, nil

	case closeFormMsg:
		a.screen = ScreenView
		return a, nil

	case saveRequestMsg:
		return a, a.save(msg.pattern)

	case deleteRequestMsg:
		return a, a.delete(msg.id)

	case deleteHistoryRequestMsg:
		return a, a.deleteHistory(msg.id)

	case historyDeletedMsg:
		a.screen = ScreenHistory
		return a, a.loadHistory()

	case savedMsg, deletedMsg:
		a.screen = ScreenView
		return a, a.loadPatterns()
	}

	return a.updateActiveScreen(msg)
}

// handleCopyResult keeps clipboard feedback and post-copy history refreshes
// consistent while preserving screen-specific error presentation.
func (a App) handleCopyResult(msg copyResultMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		switch a.screen {
		case ScreenView:
			a.view.status = "copy failed: " + msg.err.Error()
		case ScreenHistory:
			a.history.status = "copy failed: " + msg.err.Error()
		default:
			a.err = fmt.Errorf("copy failed: %w", msg.err)
		}
		return a, nil
	}
	if msg.quit {
		return a, tea.Quit
	}
	if a.screen == ScreenHistory {
		a.history.status = "copied to clipboard ✓"
	} else {
		a.view.status = "copied to clipboard ✓"
	}
	return a, a.loadHistory()
}

// reuseHistory restores a completed command without allowing temporary
// historical pipeline edits to overwrite the user's in-progress draft.
func (a App) reuseHistory(source history.Entry) (tea.Model, tea.Cmd) {
	entry := source.Clone()
	if entry.Kind == history.KindPipeline {
		draft := a.builder
		draft.pipeline = a.builder.pipeline.Clone()
		a.builderDraft = &draft
		temporary := newBuilderModel()
		temporary.setPatterns(a.view.all)
		temporary.setSize(a.builder.width, a.builder.height)
		temporary.loadHistory(entry)
		a.builder = temporary
		a.screen = ScreenBuild
		return a, nil
	}
	stage := entry.Stages[0]
	if stage.Pattern.HasPlaceholders() {
		a.fill.loadHistory(stage.Pattern, stage.Values)
		a.screen = ScreenFill
		return a, nil
	}
	return a, emit(completeCommandMsg{entry: entry})
}

// updateActiveScreen routes unhandled input to the currently visible model.
func (a App) updateActiveScreen(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch a.screen {
	case ScreenView:
		a.view, cmd = a.view.update(msg)
	case ScreenAdd, ScreenEdit:
		a.form, cmd = a.form.update(msg)
	case ScreenFill:
		a.fill, cmd = a.fill.update(msg)
	case ScreenBuild:
		a.builder, cmd = a.builder.update(msg)
	case ScreenHistory:
		a.history, cmd = a.history.update(msg)
	}
	return a, cmd
}

// copyCommand performs clipboard I/O outside Update and reports whether the
// initiating screen should exit once the copy has completed successfully.
func (a App) copyCommand(entry history.Entry, quit bool) tea.Cmd {
	return func() tea.Msg {
		if err := a.writeClipboard(entry.Command); err != nil {
			return copyResultMsg{err: err, quit: quit}
		}
		// Only successful clipboard writes become history. Persistence remains
		// best effort because the user's clipboard action already succeeded.
		_ = a.store.AppendHistory(entry.WithAction(history.ActionClipboard))
		return copyResultMsg{quit: quit}
	}
}

func (a App) save(p pattern.Pattern) tea.Cmd {
	return func() tea.Msg {
		var err error
		if p.ID == 0 {
			_, err = a.store.Add(p)
		} else {
			err = a.store.Update(p)
		}
		if err != nil {
			return errMsg{err}
		}
		return savedMsg{}
	}
}

func (a App) delete(id int64) tea.Cmd {
	return func() tea.Msg {
		if err := a.store.Delete(id); err != nil {
			return errMsg{err}
		}
		return deletedMsg{}
	}
}

func (a App) deleteHistory(id int64) tea.Cmd {
	return func() tea.Msg {
		if err := a.store.DeleteHistory(id); err != nil {
			return errMsg{err}
		}
		return historyDeletedMsg{}
	}
}

// layout distributes the window size to sub-models.
func (a *App) layout() {
	// Horizontal/vertical space consumed by the app frame.
	frameW, frameH := styleApp.GetFrameSize()
	innerW := max(1, a.width-frameW)
	innerH := max(1, a.height-frameH)

	// Chrome inside the view screen: title(2) + search(1) + blank(1)
	// + count line(2) + help(1).
	listHeight := max(1, innerH-7)
	a.view.setSize(innerW, listHeight)
	a.form.setSize(innerW)
	a.fill.setSize(innerW)
	// Builder receives the body height after title and help chrome.
	a.builder.setSize(innerW, max(1, innerH-3))
	a.history.setSize(innerW, listHeight)
	a.help.Width = innerW
}

func (a App) View() string {
	body := ""
	var helpView string

	switch a.screen {
	case ScreenView:
		body = a.view.view()
		if a.view.confirmDelete {
			helpView = a.help.View(confirmKeys)
		} else {
			helpView = a.help.View(viewKeys)
		}
	case ScreenAdd, ScreenEdit:
		body = a.form.view()
		helpView = a.help.View(formKeys)
	case ScreenFill:
		body = a.fill.view()
		if a.fill.context == fillPipelineStage {
			helpView = a.help.View(stageFillKeys)
		} else {
			helpView = a.help.View(fillKeys)
		}
	case ScreenBuild:
		body = a.builder.view()
		if a.builder.focus == builderPipelineFocus {
			helpView = a.help.View(builderPipelineKeys)
		} else {
			helpView = a.help.View(builderLibraryKeys)
		}
	case ScreenHistory:
		body = a.history.view()
		if a.history.confirmDelete {
			helpView = a.help.View(confirmKeys)
		} else {
			helpView = a.help.View(historyKeys)
		}
	}

	out := styleTitle.Render(a.screen.title()) + "\n" + body

	if a.err != nil {
		out += styleError.Render(fmt.Sprintf("✗ %v", a.err)) + "\n"
	}
	out += helpView

	return styleApp.Render(out)
}

// Run starts the TUI and returns the command the user selected, if any.
func Run(s store.Store) (string, error) {
	// Render on stderr so stdout stays clean for the selected command
	// (enables `eval "$(htf)"` and piping into pbcopy/xclip).
	p := tea.NewProgram(New(s), tea.WithAltScreen(), tea.WithOutput(os.Stderr))
	final, err := p.Run()
	if err != nil {
		return "", err
	}
	app, ok := final.(App)
	if !ok {
		return "", nil
	}
	return app.Selected, nil
}
