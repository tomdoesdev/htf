package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	commandhistory "github.com/tomdoesdev/htf/internal/history"
	"github.com/tomdoesdev/htf/internal/pattern"
	patternsearch "github.com/tomdoesdev/htf/internal/search"
	"github.com/tomdoesdev/htf/internal/store"
)

func testApp(t *testing.T, seed ...pattern.Pattern) App {
	t.Helper()
	s, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})

	for _, p := range seed {
		if _, err := s.Add(p); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	app := New(s)
	app = drain(t, app, app.Init()()) // load patterns
	app = drain(t, app, tea.WindowSizeMsg{Width: 100, Height: 40})
	return app
}

// drain feeds a message into the app and keeps executing any returned
// commands until the message chain settles (ignoring tea.Quit).
func drain(t *testing.T, app App, msg tea.Msg) App {
	t.Helper()
	queue := []tea.Msg{msg}
	for len(queue) > 0 {
		m := queue[0]
		queue = queue[1:]
		switch m := m.(type) {
		case nil:
			continue
		case tea.QuitMsg:
			return app
		case tea.BatchMsg:
			for _, c := range m {
				if next := runCmd(c); next != nil {
					queue = append(queue, next)
				}
			}
			continue
		default:
			model, cmd := app.Update(m)
			app = model.(App)
			if next := runCmd(cmd); next != nil {
				queue = append(queue, next)
			}
		}
	}
	return app
}

// runCmd executes a tea.Cmd with a short timeout. Some library commands
// (cursor.BlinkCmd in particular) block forever on program-runtime plumbing
// that doesn't exist under test; those are dropped rather than hanging the
// suite. Our own commands are plain closures that return immediately.
func runCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case m := <-ch:
		return m
	case <-time.After(20 * time.Millisecond):
		return nil
	}
}

func keys(t *testing.T, app App, input string) App {
	t.Helper()
	for _, r := range input {
		app = drain(t, app, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return app
}

func seedPatterns() []pattern.Pattern {
	return []pattern.Pattern{
		{Command: "tar -xzvf archive.tar.gz", Description: "extract tarball", Tags: []string{"tar", "files"}},
		{Command: "git log --oneline --graph", Description: "branch history", Tags: []string{"git"}},
		{Command: "kubectl get pods -A", Description: "all pods", Tags: []string{"k8s", "kubernetes"}},
	}
}

func TestFuzzySearchFiltersResults(t *testing.T) {
	app := testApp(t, seedPatterns()...)

	if got := len(app.view.results); got != 0 || strings.Contains(app.View(), "completions") {
		t.Fatalf("suggestions visible before searching: results=%d view=%q", got, app.View())
	}

	app = keys(t, app, "gitlog")
	if got := len(app.view.results); got != 1 {
		t.Fatalf("expected 1 result for 'gitlog', got %d", got)
	}
	if cmd := app.view.results[0].pattern.Command; !strings.Contains(cmd, "git log") {
		t.Errorf("wrong match: %q", cmd)
	}
}

func TestLowScoreSuggestionsFallBackToBestScoreCluster(t *testing.T) {
	matches := []patternsearch.Match{
		{Score: 98},
		{Score: 95},
		{Score: 92},
		{Score: 80},
	}
	if got, want := suggestionCutoff(matches), 88; got != want {
		t.Fatalf("fallback cutoff = %d, want %d", got, want)
	}
	matches = append(matches, patternsearch.Match{Score: 100})
	if got := suggestionCutoff(matches); got != relevantSuggestionScore {
		t.Fatalf("relevant cutoff = %d, want %d", got, relevantSuggestionScore)
	}

	app := testApp(t, pattern.Pattern{Command: "git status"})
	app = keys(t, app, "g")
	if len(app.view.results) != 1 || app.view.results[0].score >= relevantSuggestionScore {
		t.Fatalf("best low-score suggestion was not shown: %+v", app.view.results)
	}

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlG})
	if !app.view.showAll {
		t.Fatal("show-all toggle was not enabled")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlG})
	if app.view.showAll {
		t.Fatal("second toggle did not restore adaptive filtering")
	}
}

func TestSearchMatchesTagsAndDescription(t *testing.T) {
	app := testApp(t, seedPatterns()...)

	// "kubernetes" only appears as a tag.
	app = keys(t, app, "kubernetes")
	if len(app.view.results) != 1 || !strings.Contains(app.view.results[0].pattern.Command, "kubectl") {
		t.Fatalf("tag search failed: %+v", app.view.results)
	}

	// Clear query with esc, then search the description.
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	app = keys(t, app, "tarball")
	if len(app.view.results) != 1 || !strings.Contains(app.view.results[0].pattern.Command, "tar -xzvf") {
		t.Fatalf("description search failed: %+v", app.view.results)
	}
}

func TestEnterBuffersPatternAndCtrlSEchoesIt(t *testing.T) {
	app := testApp(t, seedPatterns()...)
	app = keys(t, app, "kubectl")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.view.accepted == nil || app.view.search.Value() != "kubectl get pods -A" || app.Selected != "" {
		t.Fatalf("buffered command: accepted=%v command=%q selected=%q", app.view.accepted != nil, app.view.search.Value(), app.Selected)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.Selected != "" {
		t.Fatalf("second Enter acted on the buffer: %q", app.Selected)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.Selected != "kubectl get pods -A" {
		t.Errorf("Selected = %q", app.Selected)
	}
}

func TestAddFlow(t *testing.T) {
	app := testApp(t)

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlA})
	if app.screen != ScreenAdd {
		t.Fatalf("expected add screen, got %v", app.screen)
	}

	app = keys(t, app, "docker ps -a")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = keys(t, app, "all containers")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = keys(t, app, "docker,containers")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})

	if app.screen != ScreenView {
		t.Fatalf("expected return to view screen after save, got %v", app.screen)
	}
	if len(app.view.all) != 1 {
		t.Fatalf("expected 1 pattern after add, got %d", len(app.view.all))
	}
	p := app.view.all[0]
	if p.Command != "docker ps -a" || p.Description != "all containers" || len(p.Tags) != 2 {
		t.Errorf("saved pattern wrong: %+v", p)
	}
}

func TestAddRejectsEmptyCommand(t *testing.T) {
	app := testApp(t)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlA})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})

	if app.screen != ScreenAdd {
		t.Errorf("empty save should stay on add screen")
	}
	if app.form.errMsg == "" {
		t.Errorf("expected validation error")
	}
}

func TestFormValidationClearsWhenInputIsCorrected(t *testing.T) {
	app := testApp(t)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlA})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.form.errMsg == "" {
		t.Fatal("expected validation feedback")
	}
	app = keys(t, app, "e")
	if app.form.errMsg != "" {
		t.Fatalf("stale validation feedback remains: %q", app.form.errMsg)
	}
}

func TestEditFlow(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "ls -la", Description: "list", Tags: []string{"ls"}})

	app = keys(t, app, "ls -la")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlE})
	if app.screen != ScreenEdit {
		t.Fatalf("expected edit screen, got %v", app.screen)
	}
	if got := app.form.inputs[fieldCommand].Value(); got != "ls -la" {
		t.Fatalf("form not prefilled: %q", got)
	}

	app = keys(t, app, "h") // append to command → "ls -lah"
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})

	if app.screen != ScreenView {
		t.Fatalf("expected view screen after save")
	}
	if got := app.view.all[0].Command; got != "ls -lah" {
		t.Errorf("edit not persisted: %q", got)
	}
	if len(app.view.all) != 1 {
		t.Errorf("edit should not create a new row")
	}
}

func TestDeleteRequiresConfirmation(t *testing.T) {
	app := testApp(t, seedPatterns()...)

	app = keys(t, app, "kubectl")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlX})
	if !app.view.confirmDelete {
		t.Fatalf("expected confirm state")
	}

	// 'n' cancels.
	app = keys(t, app, "n")
	if app.view.confirmDelete || len(app.view.all) != 3 {
		t.Fatalf("cancel should keep all patterns")
	}

	// 'y' deletes the selected (newest-first → kubectl).
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlX})
	app = keys(t, app, "y")
	if len(app.view.all) != 2 {
		t.Fatalf("expected 2 patterns after delete, got %d", len(app.view.all))
	}
	for _, p := range app.view.all {
		if strings.Contains(p.Command, "kubectl") {
			t.Errorf("deleted pattern still present")
		}
	}
}

func TestEscClearsThenQuits(t *testing.T) {
	app := testApp(t, seedPatterns()...)
	app = keys(t, app, "git")

	// First esc clears the query.
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.view.search.Value() != "" {
		t.Fatalf("esc should clear query")
	}
	if len(app.view.results) != 0 || strings.Contains(app.View(), "completions") {
		t.Fatalf("suggestions should close after clearing the segment")
	}

	// Second esc quits directly.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatalf("expected quit")
	}
	if _, isQuit := cmd().(tea.QuitMsg); !isQuit {
		t.Errorf("expected QuitMsg")
	}
}

func TestHelpIsContextAware(t *testing.T) {
	app := testApp(t, seedPatterns()...)

	if v := app.View(); !strings.Contains(v, "ctrl+a") || !strings.Contains(v, "add") {
		t.Errorf("view help missing add binding")
	}

	app = keys(t, app, "kubectl")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlX})
	if v := app.View(); !strings.Contains(v, "confirm delete") {
		t.Errorf("confirm help not shown")
	}
	app = keys(t, app, "n")

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlA})
	if v := app.View(); !strings.Contains(v, "ctrl+s") || !strings.Contains(v, "save") {
		t.Errorf("form help missing save binding")
	}
}

func TestFillFlow(t *testing.T) {
	app := testApp(t, pattern.Pattern{
		Command:     "kubectl logs -n {{namespace:default}} {{pod}}",
		Description: "pod logs",
	})

	// Enter on a templated pattern opens the fill screen, not quit.
	app = keys(t, app, "pod logs")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenFill {
		t.Fatalf("expected fill screen, got %v", app.screen)
	}
	if app.Selected != "" {
		t.Fatalf("should not have selected yet")
	}
	if got := app.fill.inputs[0].Placeholder; got != "default" {
		t.Fatalf("default not shown as placeholder: %q", got)
	}
	if got := app.fill.inputs[0].Value(); got != "" {
		t.Fatalf("input should start blank (default is fallback): %q", got)
	}

	// namespace: keep default, move on; pod: type a value.
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = keys(t, app, "api-abc123")

	// ctrl+s accepts the fields for review; ctrl+s on the buffer echoes it.
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	want := "kubectl logs -n default api-abc123"
	if app.screen != ScreenView || app.view.search.Value() != want || app.Selected != "" {
		t.Fatalf("accepted template: screen=%v command=%q selected=%q", app.screen, app.view.search.Value(), app.Selected)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.Selected != want {
		t.Errorf("Selected = %q, want %q", app.Selected, want)
	}
}

func TestEnvironmentTemplateWithoutFieldsSelectsRenderedCommand(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	app := testApp(t, pattern.Pattern{Command: `echo {{.env("HTF_TEST_USER")}}`})

	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})

	if app.screen != ScreenView {
		t.Errorf("environment-only template should not open the fill screen")
	}
	if app.view.search.Value() != "echo alice" {
		t.Errorf("command = %q, want rendered environment value", app.view.search.Value())
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.Selected != "echo alice" {
		t.Errorf("Selected = %q, want rendered environment value", app.Selected)
	}
}

func TestFillFlowExpandsEnvironmentAlongsideFields(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	app := testApp(t, pattern.Pattern{Command: `ssh {{.env("HTF_TEST_USER")}}@{{server}}`})

	app = keys(t, app, "ssh")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if len(app.fill.inputs) != 1 || app.fill.phs[0].Name != "server" {
		t.Fatalf("fill fields = %+v, want only server", app.fill.phs)
	}
	app = keys(t, app, "example.com")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})

	if app.Selected != "ssh alice@example.com" {
		t.Errorf("Selected = %q, want rendered mixed template", app.Selected)
	}
}

func TestFillFlowShowsEnvironmentValueAsFieldDefault(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	app := testApp(t, pattern.Pattern{
		Command: `ssh {{username:.env("HTF_TEST_USER")}}@{{server:localhost}}`,
	})

	app = keys(t, app, "ssh")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if len(app.fill.inputs) != 2 {
		t.Fatalf("expected username and server fields, got %d", len(app.fill.inputs))
	}
	if got := app.fill.inputs[0].Placeholder; got != "alice" {
		t.Errorf("username default = %q, want environment value", got)
	}
	if got := app.fill.inputs[1].Placeholder; got != "localhost" {
		t.Errorf("server default = %q, want localhost", got)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.Selected != "ssh alice@localhost" {
		t.Errorf("Selected = %q, want defaults rendered", app.Selected)
	}
}

func TestFillCopyCopiesRenderedCommandAndQuitsWithoutSelecting(t *testing.T) {
	t.Setenv("HTF_TEST_CONTEXT", "staging")
	app := testApp(t, pattern.Pattern{
		Command:     `kubectl --context {{context:.env("HTF_TEST_CONTEXT")}} logs -n {{namespace:default}} {{pod}}`,
		Description: "pod logs",
	})
	var copied string
	app.writeClipboard = func(command string) error {
		copied = command
		return nil
	}

	app = keys(t, app, "pod logs")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if view := app.View(); !strings.Contains(view, "ctrl+y") || !strings.Contains(view, "copy and exit") {
		t.Errorf("fill help missing copy-and-exit binding")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = keys(t, app, "api-abc123")

	model, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	app = model.(App)
	model, cmd = app.Update(runCmd(cmd)) // copyCommandMsg
	app = model.(App)
	model, cmd = app.Update(runCmd(cmd)) // successful copyResultMsg
	app = model.(App)

	want := "kubectl --context staging logs -n default api-abc123"
	if copied != want {
		t.Errorf("copied = %q, want %q", copied, want)
	}
	if app.Selected != "" {
		t.Errorf("copy should not select the command for stdout: %q", app.Selected)
	}
	if _, isQuit := runCmd(cmd).(tea.QuitMsg); !isQuit {
		t.Errorf("expected quit after successful copy")
	}
}

func TestFillCopyFailureStaysOpen(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo {{message}}"})
	app.writeClipboard = func(string) error { return fmt.Errorf("clipboard unavailable") }
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})

	if app.screen != ScreenFill {
		t.Errorf("failed copy should keep fill screen open")
	}
	if app.err == nil || !strings.Contains(app.err.Error(), "clipboard unavailable") {
		t.Errorf("failed copy should show the error, got %v", app.err)
	}
}

func TestFillEscReturnsToView(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo {{msg}}", Description: "say a message"})
	app = keys(t, app, "say a message")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenFill {
		t.Fatalf("expected fill screen")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenView {
		t.Errorf("esc should return to view")
	}
	if app.view.search.Value() != "say a message" || app.view.accepted != nil {
		t.Errorf("cancel should restore the original intent, got %q", app.view.search.Value())
	}
	if app.Selected != "" {
		t.Errorf("cancel should not select")
	}
}

func TestSelectionBumpsUsageOrdering(t *testing.T) {
	app := testApp(t, seedPatterns()...)

	// Select the oldest pattern ("tar", currently last).
	app = keys(t, app, "tar -xzvf")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	model, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	app = model.(App)
	model, cmd = app.Update(runCmd(cmd)) // selectPatternMsg
	app = model.(App)
	if _, isQuit := runCmd(cmd).(tea.QuitMsg); !isQuit {
		t.Fatalf("expected touch+quit command after selection")
	}

	ps, err := app.store.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(ps[0].Command, "tar -xzvf") {
		t.Errorf("used pattern should sort first, got %q", ps[0].Command)
	}
}

func TestViewHasSingleSearchMode(t *testing.T) {
	app := testApp(t, seedPatterns()...)
	view := app.View()
	if strings.Contains(view, "ctrl+f") || strings.Contains(view, "ctrl+b") {
		t.Fatalf("legacy controls remain: %q", view)
	}
	app = keys(t, app, "branch hist")
	if len(app.view.results) != 1 || !strings.Contains(app.view.results[0].pattern.Command, "git log") {
		t.Fatalf("hybrid description search failed: %+v", app.view.results)
	}
}

func TestNarrowTerminalKeepsViewBounded(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo 非常に長いコマンド with a long tail", Description: "wide metadata"})
	app = drain(t, app, tea.WindowSizeMsg{Width: 16, Height: 6})
	if app.view.width < 1 || app.view.height < 1 {
		t.Fatalf("invalid dimensions: %dx%d", app.view.width, app.view.height)
	}
	if view := app.View(); view == "" {
		t.Fatal("narrow view rendered empty output")
	}
}

func TestControlCharactersStayOnOneRenderedLine(t *testing.T) {
	rendered := renderCommand("echo\nnext\tvalue", nil, styleCommand)
	if strings.ContainsAny(rendered, "\n\r\t") {
		t.Fatalf("rendered command contains layout-breaking control characters: %q", rendered)
	}
	app := testApp(t, pattern.Pattern{Command: "echo\nnext\tvalue"})
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if got := app.view.search.Value(); got != "echo↵next⇥value" {
		t.Fatalf("completion did not render control characters visibly: %q", got)
	}
	entry, ok := app.view.commandEntry()
	if !ok || entry.Command != "echo\nnext\tvalue" {
		t.Fatalf("completion changed underlying command: %+v", entry)
	}
}

func TestTabCyclesThenEnterBuffersAndEscRestoresIntent(t *testing.T) {
	app := testApp(t,
		pattern.Pattern{Command: "ssh first", Description: "connect server"},
		pattern.Pattern{Command: "ssh second", Description: "connect server"},
	)
	app = keys(t, app, "connect server")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	if app.view.accepted != nil || app.view.search.Value() != "connect server" || app.view.cursor != 1 {
		t.Fatalf("Tab changed the buffer instead of cycling: accepted=%v input=%q cursor=%d", app.view.accepted != nil, app.view.search.Value(), app.view.cursor)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyShiftTab})
	if app.view.cursor != 0 {
		t.Fatalf("Shift+Tab did not cycle backwards: cursor=%d", app.view.cursor)
	}
	highlighted, ok := app.view.current()
	if !ok {
		t.Fatal("missing highlighted completion")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.view.accepted == nil || app.view.search.Value() != highlighted.Command {
		t.Fatalf("Enter did not buffer highlighted pattern: accepted=%v input=%q", app.view.accepted != nil, app.view.search.Value())
	}
	if view := app.View(); strings.Contains(view, "ctrl+e") || strings.Contains(view, "ctrl+x") || strings.Contains(view, "next completion") {
		t.Fatalf("accepted command shows completion-management help: %q", view)
	}
	app = keys(t, app, " --all")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.Selected != "" {
		t.Fatalf("second Enter acted on the command buffer: %q", app.Selected)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.view.accepted != nil || app.view.search.Value() != "connect server" || len(app.view.results) != 2 {
		t.Fatalf("completion undo did not restore intent: accepted=%v input=%q results=%d", app.view.accepted != nil, app.view.search.Value(), len(app.view.results))
	}
}

func TestTabCyclesAndWrapsRecentCompletions(t *testing.T) {
	app := testApp(t,
		pattern.Pattern{Command: "echo first"},
		pattern.Pattern{Command: "echo second"},
		pattern.Pattern{Command: "echo third"},
	)
	app = keys(t, app, "echo")
	if got, want := app.view.visibleSuggestions(), app.view.height/itemHeight; got != want {
		t.Fatalf("visible suggestions = %d, want %d", got, want)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	if app.view.cursor != 1 || app.view.search.Value() != "echo" {
		t.Fatalf("Tab cycle: cursor=%d input=%q", app.view.cursor, app.view.search.Value())
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyShiftTab})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyShiftTab})
	if app.view.cursor != len(app.view.results)-1 {
		t.Fatalf("backward wrap cursor=%d results=%d", app.view.cursor, len(app.view.results))
	}
}

func TestPipelineDelimiterResetsAndFiltersCurrentSegment(t *testing.T) {
	app := testApp(t,
		pattern.Pattern{Command: "cat app.log", Description: "command read log"},
		pattern.Pattern{Command: "grep error", Description: "command filter errors"},
		pattern.Pattern{Command: "sort", Description: "command sort lines"},
	)
	tracking := &touchTrackingStore{Store: app.store}
	app.store = tracking

	app = keys(t, app, "command")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	first, ok := app.view.current()
	if !ok {
		t.Fatal("missing first pipeline completion")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.view.search.Value() != first.Command {
		t.Fatalf("first buffered stage = %q, want %q", app.view.search.Value(), first.Command)
	}

	app = keys(t, app, " | filter errors")
	if !app.view.segmentOpen || app.view.cursor != 0 || len(app.view.results) != 1 || app.view.results[0].pattern.Command != "grep error" {
		t.Fatalf("second-stage completions: open=%v cursor=%d results=%+v", app.view.segmentOpen, app.view.cursor, app.view.results)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	want := first.Command + " | grep error"
	if app.view.segmentOpen || app.view.search.Value() != want || app.view.accepted.Kind != commandhistory.KindPipeline || len(app.view.accepted.Stages) != 2 {
		t.Fatalf("second buffered stage: command=%q entry=%+v", app.view.search.Value(), app.view.accepted)
	}

	app = keys(t, app, " | sort lines")
	if len(app.view.results) != 1 || app.view.results[0].pattern.Command != "sort" {
		t.Fatalf("third-stage filter used more than the current segment: %+v", app.view.results)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	want += " | sort"
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	entries, err := app.store.ListHistory()
	if err != nil || app.Selected != want || len(tracking.touched) != 3 || len(entries) != 1 || len(entries[0].Stages) != 3 {
		t.Fatalf("pipeline completion: selected=%q touches=%v entries=%+v err=%v", app.Selected, tracking.touched, entries, err)
	}
}

func TestCompletionListUsesRemainingTerminalSpace(t *testing.T) {
	patterns := make([]pattern.Pattern, 20)
	for i := range patterns {
		patterns[i] = pattern.Pattern{Command: fmt.Sprintf("echo item-%d", i)}
	}
	app := testApp(t, patterns...)
	app = keys(t, app, "echo")
	view := app.View()
	if !strings.Contains(view, fmt.Sprintf("score %d", app.view.results[0].score)) {
		t.Fatalf("completion list omitted match score: %q", view)
	}
	if !strings.Contains(view, "echo item-19") || !strings.Contains(view, "echo item-6") || strings.Contains(view, "echo item-5") {
		t.Fatalf("completion list did not use the available height: %q", view)
	}
	if width := lipgloss.Width(view); width != 100 {
		t.Fatalf("completion list width = %d, want terminal width 100", width)
	}
	if height := lipgloss.Height(view); height != 40 {
		t.Fatalf("completion view height = %d, want terminal height 40", height)
	}
}

func TestRawCommandAndBufferedEditHistory(t *testing.T) {
	app := testApp(t)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.view.status != "no completion" {
		t.Fatalf("empty Enter status = %q", app.view.status)
	}
	app = keys(t, app, "echo raw")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	entries, err := app.store.ListHistory()
	if err != nil || app.Selected != "echo raw" || len(entries) != 1 || entries[0].Kind != commandhistory.KindAdHoc || len(entries[0].Stages) != 0 {
		t.Fatalf("raw completion: selected=%q entries=%+v err=%v", app.Selected, entries, err)
	}

	app = testApp(t, pattern.Pattern{Command: "echo saved"})
	tracking := &touchTrackingStore{Store: app.store}
	app.store = tracking
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = keys(t, app, " --verbose")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.Selected != "" {
		t.Fatalf("second Enter emitted buffered command: %q", app.Selected)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	entries, err = app.store.ListHistory()
	patterns, listErr := app.store.List()
	if err != nil || listErr != nil || app.Selected != "echo saved --verbose" || len(tracking.touched) != 1 {
		t.Fatalf("edited completion: selected=%q touches=%v historyErr=%v listErr=%v", app.Selected, tracking.touched, err, listErr)
	}
	if entries[0].Command != app.Selected || entries[0].Stages[0].Pattern.Command != "echo saved" || patterns[0].Command != "echo saved" {
		t.Fatalf("completion source or saved pattern changed: entry=%+v pattern=%+v", entries[0], patterns[0])
	}
}

func TestCompletedCopyExitsWithoutTouchingUsage(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo copied"})
	tracking := &touchTrackingStore{Store: app.store}
	app.store = tracking
	var copied string
	app.writeClipboard = func(command string) error { copied = command; return nil }
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	if copied != "echo copied" || len(tracking.touched) != 0 || !app.copied {
		t.Fatalf("copy result: copied=%q touches=%v confirmation=%v", copied, tracking.touched, app.copied)
	}
}

type touchTrackingStore struct {
	store.Store
	touched []int64
}

func (s *touchTrackingStore) Touch(id int64) error {
	s.touched = append(s.touched, id)
	return s.Store.Touch(id)
}

func appendHistory(t *testing.T, app App, entry commandhistory.Entry) {
	t.Helper()
	if err := app.store.AppendHistory(entry); err != nil {
		t.Fatalf("append history: %v", err)
	}
}

func TestCommandCompletionsRecordStdoutAndClipboardHistory(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo hello"})
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	entries, err := app.store.ListHistory()
	if err != nil || len(entries) != 1 {
		t.Fatalf("stdout history = %+v, %v", entries, err)
	}
	if entries[0].Action != commandhistory.ActionStdout || entries[0].Command != "echo hello" {
		t.Fatalf("stdout entry = %+v", entries[0])
	}

	app = testApp(t, pattern.Pattern{Command: "echo copied"})
	app.writeClipboard = func(string) error { return nil }
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	entries, err = app.store.ListHistory()
	if err != nil || len(entries) != 1 || entries[0].Action != commandhistory.ActionClipboard {
		t.Fatalf("clipboard history = %+v, %v", entries, err)
	}

	app = testApp(t, pattern.Pattern{Command: "echo failed"})
	app.writeClipboard = func(string) error { return fmt.Errorf("unavailable") }
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	entries, err = app.store.ListHistory()
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed copy created history = %+v, %v", entries, err)
	}
}

func TestHistoryViewSearchCopyAndDelete(t *testing.T) {
	app := testApp(t)
	appendHistory(t, app, commandhistory.Single(pattern.Pattern{
		Command:     "kubectl logs {{pod}}",
		Description: "show unique pod output",
		Tags:        []string{"k8s"},
	}, map[string]string{"pod": "api-123"}, "kubectl logs api-123").WithAction(commandhistory.ActionStdout))
	appendHistory(t, app, commandhistory.Single(pattern.Pattern{Command: "echo other"}, nil, "echo other").WithAction(commandhistory.ActionStdout))

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	if app.screen != ScreenHistory || len(app.history.all) != 2 {
		t.Fatalf("history screen=%v entries=%d", app.screen, len(app.history.all))
	}
	app = keys(t, app, "unique pod")
	if len(app.history.results) != 1 || app.history.results[0].entry.Command != "kubectl logs api-123" {
		t.Fatalf("metadata search results = %+v", app.history.results)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})

	var copied string
	app.writeClipboard = func(command string) error { copied = command; return nil }
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	if app.screen != ScreenHistory || copied != "echo other" || len(app.history.all) != 3 {
		t.Fatalf("history copy: screen=%v copied=%q entries=%d", app.screen, copied, len(app.history.all))
	}
	if app.history.all[0].Action != commandhistory.ActionClipboard {
		t.Fatalf("newest copied entry = %+v", app.history.all[0])
	}

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlX})
	app = keys(t, app, "y")
	if len(app.history.all) != 2 {
		t.Fatalf("history delete retained %d entries", len(app.history.all))
	}
}

func TestHistoryTemplateLoadsExactEditableCommand(t *testing.T) {
	app := testApp(t)
	source := pattern.Pattern{ID: 88, Command: "grep {{term:default}} {{file}}"}
	appendHistory(t, app, commandhistory.Single(
		source,
		map[string]string{"term": "error", "file": "app.log"},
		"grep error app.log",
	).WithAction(commandhistory.ActionStdout))

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenView || app.view.search.Value() != "grep error app.log" {
		t.Fatalf("history template loaded screen/command %v/%q", app.screen, app.view.search.Value())
	}
	app.view.search.SetValue("grep warning app.log")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if got, want := app.Selected, "grep warning app.log"; got != want {
		t.Fatalf("Selected = %q, want %q", got, want)
	}
	entries, err := app.store.ListHistory()
	if err != nil || len(entries) != 2 || entries[0].Stages[0].Values["term"] != "error" || entries[0].Command != "grep warning app.log" {
		t.Fatalf("reused history = %+v, %v", entries, err)
	}
}

func TestHistoryTemplateCopyPreservesSourceSnapshot(t *testing.T) {
	app := testApp(t)
	source := pattern.Pattern{Command: "echo {{message}}"}
	appendHistory(t, app, commandhistory.Single(source, map[string]string{"message": "old"}, "echo old").WithAction(commandhistory.ActionStdout))
	var copied string
	app.writeClipboard = func(command string) error { copied = command; return nil }

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app.view.search.SetValue("echo new")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	entries, err := app.store.ListHistory()
	if err != nil || copied != "echo new" || len(entries) != 2 {
		t.Fatalf("history template copy: copied=%q entries=%+v err=%v", copied, entries, err)
	}
	if entries[0].Action != commandhistory.ActionClipboard || entries[0].Stages[0].Values["message"] != "old" {
		t.Fatalf("copied override entry = %+v", entries[0])
	}
}

func TestHistoryPlainEntryOutputsExactCommand(t *testing.T) {
	app := testApp(t)
	entry := commandhistory.Single(pattern.Pattern{Command: `echo {{.env("HTF_MISSING")}}`}, nil, "echo historical").WithAction(commandhistory.ActionStdout)
	appendHistory(t, app, entry)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.Selected != "echo historical" {
		t.Fatalf("plain historical selection = %q", app.Selected)
	}
}

func TestHistoricalPipelineLoadsExactCommandAndRestoresDraft(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "current-library-pattern"})
	app = keys(t, app, "draft command")
	legacy := commandhistory.Entry{
		Kind:    commandhistory.KindPipeline,
		Command: "grep error | sort",
		Stages: []commandhistory.Stage{
			{Pattern: pattern.Pattern{Command: "grep {{term}}"}, Values: map[string]string{"term": "error"}},
			{Pattern: pattern.Pattern{Command: "sort"}},
		},
	}.WithAction(commandhistory.ActionStdout)
	appendHistory(t, app, legacy)

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenView || app.view.search.Value() != legacy.Command || app.commandDraft == nil {
		t.Fatalf("historical command state: screen=%v command=%q draft=%v", app.screen, app.view.search.Value(), app.commandDraft != nil)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenHistory || app.commandDraft != nil {
		t.Fatalf("history return: screen=%v retainedDraft=%v", app.screen, app.commandDraft != nil)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenView || app.view.search.Value() != "draft command" {
		t.Fatalf("draft restore: screen=%v command=%q", app.screen, app.view.search.Value())
	}
}

type failingHistoryStore struct{ store.Store }

func (s failingHistoryStore) AppendHistory(commandhistory.Entry) error {
	return fmt.Errorf("history unavailable")
}

func TestHistoryPersistenceFailureDoesNotBlockCompletion(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo output"})
	app.store = failingHistoryStore{Store: app.store}
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.Selected != "echo output" {
		t.Fatalf("stdout blocked by history failure: %q", app.Selected)
	}

	app = testApp(t, pattern.Pattern{Command: "echo copy"})
	app.store = failingHistoryStore{Store: app.store}
	var copied string
	app.writeClipboard = func(command string) error { copied = command; return nil }
	app = keys(t, app, "echo")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	if copied != "echo copy" || app.err != nil {
		t.Fatalf("copy blocked by history failure: copied=%q err=%v", copied, app.err)
	}
}

func TestEmptyHistoryAndNarrowLayout(t *testing.T) {
	app := testApp(t)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.WindowSizeMsg{Width: 16, Height: 6})
	if app.screen != ScreenHistory || !strings.Contains(app.View(), "history is empty") {
		t.Fatalf("empty narrow history view = %q", app.View())
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenView {
		t.Fatalf("history esc returned to %v", app.screen)
	}
}
