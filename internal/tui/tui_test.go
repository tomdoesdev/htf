package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	commandhistory "htf/internal/history"
	"htf/internal/pattern"
	commandpipeline "htf/internal/pipeline"
	"htf/internal/store"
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

	if got := len(app.view.results); got != 3 {
		t.Fatalf("expected 3 results initially, got %d", got)
	}

	app = keys(t, app, "gitlog")
	if got := len(app.view.results); got != 1 {
		t.Fatalf("expected 1 result for 'gitlog', got %d", got)
	}
	if cmd := app.view.results[0].pattern.Command; !strings.Contains(cmd, "git log") {
		t.Errorf("wrong match: %q", cmd)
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

func TestSelectPatternQuitsWithCommand(t *testing.T) {
	app := testApp(t, seedPatterns()...)
	app = keys(t, app, "kubectl")

	model, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app = model.(App)
	// Enter emits selectPatternMsg; feed it back through.
	model, cmd = app.Update(cmd())
	app = model.(App)

	if app.Selected != "kubectl get pods -A" {
		t.Errorf("Selected = %q", app.Selected)
	}
	if msg := cmd(); msg == nil {
		t.Errorf("expected quit command after selection")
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
	if len(app.view.results) != 3 {
		t.Fatalf("expected full list after clear")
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

	// ctrl+s uses the filled command → selection + quit.
	model, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	app = model.(App)
	model, cmd = app.Update(runCmd(cmd)) // selectPatternMsg
	app = model.(App)

	want := "kubectl logs -n default api-abc123"
	if app.Selected != want {
		t.Errorf("Selected = %q, want %q", app.Selected, want)
	}
	if _, isQuit := runCmd(cmd).(tea.QuitMsg); !isQuit {
		t.Errorf("expected quit after fill")
	}
}

func TestEnvironmentTemplateWithoutFieldsSelectsRenderedCommand(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	app := testApp(t, pattern.Pattern{Command: `echo {{.env("HTF_TEST_USER")}}`})

	model, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app = model.(App)
	model, cmd = app.Update(runCmd(cmd))
	app = model.(App)

	if app.screen != ScreenView {
		t.Errorf("environment-only template should not open the fill screen")
	}
	if app.Selected != "echo alice" {
		t.Errorf("Selected = %q, want rendered environment value", app.Selected)
	}
	if _, isQuit := runCmd(cmd).(tea.QuitMsg); !isQuit {
		t.Errorf("expected quit after selecting rendered command")
	}
}

func TestFillFlowExpandsEnvironmentAlongsideFields(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	app := testApp(t, pattern.Pattern{Command: `ssh {{.env("HTF_TEST_USER")}}@{{server}}`})

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if len(app.fill.inputs) != 1 || app.fill.phs[0].Name != "server" {
		t.Fatalf("fill fields = %+v, want only server", app.fill.phs)
	}
	app = keys(t, app, "example.com")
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
	app := testApp(t, pattern.Pattern{Command: "echo {{msg}}"})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenFill {
		t.Fatalf("expected fill screen")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenView {
		t.Errorf("esc should return to view")
	}
	if app.Selected != "" {
		t.Errorf("cancel should not select")
	}
}

func TestSelectionBumpsUsageOrdering(t *testing.T) {
	app := testApp(t, seedPatterns()...)

	// Select the oldest pattern ("tar", currently last).
	app = keys(t, app, "tar -xzvf")
	model, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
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
	if strings.Contains(view, "ctrl+f") {
		t.Fatalf("legacy search mode controls remain: %q", view)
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
}

func TestCopySetsStatus(t *testing.T) {
	app := testApp(t, seedPatterns()...)
	app.writeClipboard = func(string) error { return nil }
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	if app.view.status == "" {
		t.Errorf("copy should set a status message")
	}
}

// addBuilderStage searches the builder library, adds its only expected match,
// and clears the query so the next test action starts from the full library.
func addBuilderStage(t *testing.T, app App, query string) App {
	t.Helper()
	app = keys(t, app, query)
	if len(app.builder.browser.results) != 1 {
		t.Fatalf("builder query %q returned %d results", query, len(app.builder.browser.results))
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenBuild {
		t.Fatalf("adding non-templated stage left builder for screen %v", app.screen)
	}
	return drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
}

func TestBuilderAddsReordersAndRemovesStages(t *testing.T) {
	app := testApp(t,
		pattern.Pattern{Command: "cat app.log", Description: "read log"},
		pattern.Pattern{Command: "grep error", Description: "filter errors"},
		pattern.Pattern{Command: "sort", Description: "sort lines"},
	)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	if app.screen != ScreenBuild {
		t.Fatalf("ctrl+b opened screen %v", app.screen)
	}

	app = addBuilderStage(t, app, "read log")
	app = addBuilderStage(t, app, "filter errors")
	app = addBuilderStage(t, app, "sort lines")
	if got, want := app.builder.pipeline.Command(), "cat app.log | grep error | sort"; got != want {
		t.Fatalf("pipeline = %q, want %q", got, want)
	}

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyLeft})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyLeft})
	if got, want := app.builder.pipeline.Command(), "sort | cat app.log | grep error"; got != want {
		t.Fatalf("reordered pipeline = %q, want %q", got, want)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyDown})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlX})
	if got, want := app.builder.pipeline.Command(), "sort | grep error"; got != want {
		t.Fatalf("pipeline after removal = %q, want %q", got, want)
	}
}

func TestBuilderFillsEditsAndCancelsTemplatedStage(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "grep {{term}}"})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenFill || app.fill.context != fillPipelineStage {
		t.Fatalf("templated stage opened screen/context %v/%v", app.screen, app.fill.context)
	}
	if view := app.View(); strings.Contains(view, "copy and exit") || !strings.Contains(view, "save stage") {
		t.Fatalf("stage fill help has the wrong actions: %q", view)
	}
	app = keys(t, app, "error")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.screen != ScreenBuild || app.builder.pipeline.Command() != "grep error" {
		t.Fatalf("filled stage was not committed: screen=%v command=%q", app.screen, app.builder.pipeline.Command())
	}

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyTab})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if got := app.fill.inputs[0].Value(); got != "error" {
		t.Fatalf("edit did not restore explicit value: %q", got)
	}
	app.fill.inputs[0].SetValue("warning")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if got := app.builder.pipeline.Command(); got != "grep error" {
		t.Fatalf("cancel changed stage: %q", got)
	}

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app.fill.inputs[0].SetValue("warning")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if got := app.builder.pipeline.Command(); got != "grep warning" {
		t.Fatalf("edited pipeline = %q", got)
	}
}

func TestBuilderStateSurvivesBrowseAndLibraryMutation(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "printf old"})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenView {
		t.Fatalf("esc should return to browse, got %v", app.screen)
	}

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlE})
	app = keys(t, app, " changed")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if got := app.builder.pipeline.Command(); got != "printf old" {
		t.Fatalf("library edit changed stage snapshot: %q", got)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlX})
	app = keys(t, app, "y")
	if len(app.builder.browser.all) != 0 || app.builder.pipeline.Command() != "printf old" {
		t.Fatalf("library deletion changed builder: library=%d pipeline=%q", len(app.builder.browser.all), app.builder.pipeline.Command())
	}

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	if app.screen != ScreenBuild || !strings.Contains(app.View(), "printf old") {
		t.Fatalf("builder state was not retained: screen=%v view=%q", app.screen, app.View())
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

func TestBuilderOutputsPipelineAndTouchesEveryOccurrence(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "grep error"})
	tracking := &touchTrackingStore{Store: app.store}
	app.store = tracking
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})

	if got, want := app.Selected, "grep error | grep error"; got != want {
		t.Fatalf("Selected = %q, want %q", got, want)
	}
	if len(tracking.touched) != 2 || tracking.touched[0] != tracking.touched[1] {
		t.Fatalf("touches = %v, want duplicate source IDs", tracking.touched)
	}
}

func TestBuilderCopySuccessDoesNotTouchAndFailureStaysOpen(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "cat app.log"})
	tracking := &touchTrackingStore{Store: app.store}
	app.store = tracking
	var copied string
	app.writeClipboard = func(command string) error {
		copied = command
		return nil
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	if copied != "cat app.log" || app.Selected != "" || len(tracking.touched) != 0 {
		t.Fatalf("copy result: copied=%q selected=%q touches=%v", copied, app.Selected, tracking.touched)
	}

	app = testApp(t, pattern.Pattern{Command: "cat app.log"})
	app.writeClipboard = func(string) error { return fmt.Errorf("clipboard unavailable") }
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	if app.screen != ScreenBuild || app.err == nil || !strings.Contains(app.err.Error(), "clipboard unavailable") {
		t.Fatalf("copy failure did not stay in builder with error: screen=%v err=%v", app.screen, app.err)
	}
}

func TestBuilderEmptySearchEscapeAndNarrowLayout(t *testing.T) {
	app := testApp(t, seedPatterns()...)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlB})
	app = keys(t, app, "git")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenBuild || app.builder.browser.search.Value() != "" {
		t.Fatalf("first esc should only clear builder search")
	}
	app = drain(t, app, tea.WindowSizeMsg{Width: 16, Height: 8})
	if view := app.View(); view == "" {
		t.Fatal("narrow builder rendered empty output")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.builder.status != "pipeline is empty" || app.Selected != "" {
		t.Fatalf("empty completion feedback=%q selected=%q", app.builder.status, app.Selected)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenView {
		t.Fatalf("second esc should return to browse, got %v", app.screen)
	}
}

func appendHistory(t *testing.T, app App, entry commandhistory.Entry) {
	t.Helper()
	if err := app.store.AppendHistory(entry); err != nil {
		t.Fatalf("append history: %v", err)
	}
}

func TestCommandCompletionsRecordStdoutAndClipboardHistory(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo hello"})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	entries, err := app.store.ListHistory()
	if err != nil || len(entries) != 1 {
		t.Fatalf("stdout history = %+v, %v", entries, err)
	}
	if entries[0].Action != commandhistory.ActionStdout || entries[0].Command != "echo hello" {
		t.Fatalf("stdout entry = %+v", entries[0])
	}

	app = testApp(t, pattern.Pattern{Command: "echo copied"})
	app.writeClipboard = func(string) error { return nil }
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	entries, err = app.store.ListHistory()
	if err != nil || len(entries) != 1 || entries[0].Action != commandhistory.ActionClipboard {
		t.Fatalf("clipboard history = %+v, %v", entries, err)
	}

	app = testApp(t, pattern.Pattern{Command: "echo failed"})
	app.writeClipboard = func(string) error { return fmt.Errorf("unavailable") }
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

func TestHistoryTemplateUsesPreviousValuesAsFallbackDefaults(t *testing.T) {
	app := testApp(t)
	source := pattern.Pattern{ID: 88, Command: "grep {{term:default}} {{file}}"}
	appendHistory(t, app, commandhistory.Single(
		source,
		map[string]string{"term": "error", "file": "app.log"},
		"grep error app.log",
	).WithAction(commandhistory.ActionStdout))

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenFill || app.fill.returnTo != ScreenHistory {
		t.Fatalf("history template opened screen/return %v/%v", app.screen, app.fill.returnTo)
	}
	if app.fill.inputs[0].Value() != "" || app.fill.inputs[0].Placeholder != "error" || app.fill.inputs[1].Placeholder != "app.log" {
		t.Fatalf("historical fallbacks not shown: values=%q placeholders=%q/%q", app.fill.inputs[0].Value(), app.fill.inputs[0].Placeholder, app.fill.inputs[1].Placeholder)
	}
	app = keys(t, app, "warning")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlS})
	if got, want := app.Selected, "grep warning app.log"; got != want {
		t.Fatalf("Selected = %q, want %q", got, want)
	}
	entries, err := app.store.ListHistory()
	if err != nil || len(entries) != 2 || entries[0].Stages[0].Values["term"] != "warning" {
		t.Fatalf("reused history = %+v, %v", entries, err)
	}
}

func TestHistoryTemplateCopyRecordsOverriddenFallback(t *testing.T) {
	app := testApp(t)
	source := pattern.Pattern{Command: "echo {{message}}"}
	appendHistory(t, app, commandhistory.Single(source, map[string]string{"message": "old"}, "echo old").WithAction(commandhistory.ActionStdout))
	var copied string
	app.writeClipboard = func(command string) error { copied = command; return nil }

	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	app = keys(t, app, "new")
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlY})
	entries, err := app.store.ListHistory()
	if err != nil || copied != "echo new" || len(entries) != 2 {
		t.Fatalf("history template copy: copied=%q entries=%+v err=%v", copied, entries, err)
	}
	if entries[0].Action != commandhistory.ActionClipboard || entries[0].Stages[0].Values["message"] != "new" {
		t.Fatalf("copied override entry = %+v", entries[0])
	}
}

func TestHistoryPlainEntryOutputsExactCommand(t *testing.T) {
	app := testApp(t)
	entry := commandhistory.Single(pattern.Pattern{Command: `echo {{.env("HTF_MISSING")}}`}, nil, "echo historical").WithAction(commandhistory.ActionStdout)
	appendHistory(t, app, entry)
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.Selected != "echo historical" {
		t.Fatalf("plain historical selection = %q", app.Selected)
	}
}

func TestHistoricalPipelineTemporarilyPreservesBuilderDraft(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "current-library-pattern"})
	app.builder.pipeline.Add(pattern.Pattern{Command: "draft command"}, nil)
	app.builder.status = "draft status"

	var historical commandpipeline.Pipeline
	historical.Add(pattern.Pattern{Command: "grep {{term}}"}, map[string]string{"term": "error"})
	appendHistory(t, app, commandhistory.Pipeline(historical.Stages(), historical.Command()).WithAction(commandhistory.ActionStdout))
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyCtrlH})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenBuild || app.builder.pipeline.Command() != "grep error" || app.builderDraft == nil {
		t.Fatalf("historical builder state: screen=%v command=%q draft=%v", app.screen, app.builder.pipeline.Command(), app.builderDraft != nil)
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.screen != ScreenFill || app.fill.inputs[0].Value() != "" || app.fill.inputs[0].Placeholder != "error" {
		t.Fatalf("historical stage fallback was not loaded")
	}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEsc})
	if app.screen != ScreenHistory || app.builder.pipeline.Command() != "draft command" || app.builderDraft != nil {
		t.Fatalf("draft restore: screen=%v command=%q retainedDraft=%v", app.screen, app.builder.pipeline.Command(), app.builderDraft != nil)
	}
}

type failingHistoryStore struct{ store.Store }

func (s failingHistoryStore) AppendHistory(commandhistory.Entry) error {
	return fmt.Errorf("history unavailable")
}

func TestHistoryPersistenceFailureDoesNotBlockCompletion(t *testing.T) {
	app := testApp(t, pattern.Pattern{Command: "echo output"})
	app.store = failingHistoryStore{Store: app.store}
	app = drain(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if app.Selected != "echo output" {
		t.Fatalf("stdout blocked by history failure: %q", app.Selected)
	}

	app = testApp(t, pattern.Pattern{Command: "echo copy"})
	app.store = failingHistoryStore{Store: app.store}
	var copied string
	app.writeClipboard = func(command string) error { copied = command; return nil }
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
