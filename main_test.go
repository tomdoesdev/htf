package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tomdoesdev/htf/internal/store"
)

func runCLI(t *testing.T, path, stdin string, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	opener := func() (store.Store, error) { return store.OpenSQLite(path) }
	app := newApplication(strings.NewReader(stdin), &stdout, &stderr, opener)
	argv := append([]string{"htf"}, args...)
	err := app.command().Run(context.Background(), argv)
	return stdout.String(), err
}

func TestCLIAddListAndSearch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cli.db")
	if _, err := runCLI(t, path, "", "add", "git log --oneline", "-d", "branch history", "-t", "git,history"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, path, "", "add", "tar -xzvf archive.tar.gz", "-d", "extract tarball"); err != nil {
		t.Fatal(err)
	}

	listed, err := runCLI(t, path, "", "list")
	if err != nil || !strings.Contains(listed, "git log --oneline") || !strings.Contains(listed, "tar -xzvf") {
		t.Fatalf("list = %q, %v", listed, err)
	}
	fuzzy, err := runCLI(t, path, "", "search", "gitlog", "-n", "1")
	if err != nil || strings.TrimSpace(fuzzy) != "git log --oneline" {
		t.Fatalf("fuzzy search = %q, %v", fuzzy, err)
	}
	description, err := runCLI(t, path, "", "search", "extract tarb", "--long")
	if err != nil || !strings.Contains(description, "tar -xzvf") || !strings.Contains(description, "extract tarball") {
		t.Fatalf("description search = %q, %v", description, err)
	}
	if _, err := runCLI(t, path, "", "search", "git", "-n", "-1"); err == nil {
		t.Fatal("negative limit succeeded")
	}
}

func TestCLIShowEditAndDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manage.db")
	if _, err := runCLI(t, path, "", "add", "git status", "-d", "old description", "-t", "git,status"); err != nil {
		t.Fatal(err)
	}
	shown, err := runCLI(t, path, "", "show", "1")
	if err != nil || strings.TrimSpace(shown) != "1\tgit status\tgit, status\told description" {
		t.Fatalf("initial show = %q, %v", shown, err)
	}
	if _, err := runCLI(t, path, "", "edit", "1", "-c", "git status --short", "-d", "", "-t", "git"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	shown, err = runCLI(t, path, "", "show", "1")
	if err != nil || strings.TrimSpace(shown) != "1\tgit status --short\tgit" {
		t.Fatalf("edited show = %q, %v", shown, err)
	}
	if _, err := runCLI(t, path, "", "edit", "1"); err == nil {
		t.Fatal("edit without changes succeeded")
	}
	if _, err := runCLI(t, path, "", "show", "0"); err == nil {
		t.Fatal("show with invalid ID succeeded")
	}
	deleted, err := runCLI(t, path, "", "delete", "1")
	if err != nil || strings.TrimSpace(deleted) != "deleted pattern #1" {
		t.Fatalf("delete = %q, %v", deleted, err)
	}
	if _, err := runCLI(t, path, "", "show", "1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("show deleted error = %v", err)
	}
}

func TestCLIImportIsStrictAndAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "import.db")
	input := `[
		{"command":" echo imported ","tags":[" one ","one"]},
		{"command":"echo imported"},
		{"command":""}
	]`
	out, err := runCLI(t, path, input, "import", "-")
	if err != nil || !strings.Contains(out, "imported 1 pattern(s), skipped 2") {
		t.Fatalf("import = %q, %v", out, err)
	}
	if _, err := runCLI(t, path, `[] {}`, "import", "-"); err == nil || !strings.Contains(err.Error(), "trailing JSON") {
		t.Fatalf("trailing JSON error = %v", err)
	}
	if _, err := runCLI(t, path, `[{"command":"before error"},{"command":"bad\u0000command"}]`, "import", "-"); err == nil {
		t.Fatal("invalid import succeeded")
	}
	listed, err := runCLI(t, path, "", "list")
	if err != nil || strings.Contains(listed, "before error") {
		t.Fatalf("invalid import partially committed: %q, %v", listed, err)
	}
}

func TestCLIImportCanReplaceExistingMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replace.db")
	if _, err := runCLI(t, path, "", "add", "echo value", "-d", "old", "-t", "old"); err != nil {
		t.Fatal(err)
	}
	input := `[
		{"command":"echo value","description":"new","tags":["updated"]},
		{"command":"echo added","description":"added"}
	]`
	out, err := runCLI(t, path, input, "import", "--replace", "-")
	if err != nil || !strings.Contains(out, "imported 1 pattern(s), updated 1, skipped 0") {
		t.Fatalf("replace import = %q, %v", out, err)
	}
	shown, err := runCLI(t, path, "", "show", "1")
	if err != nil || strings.TrimSpace(shown) != "1\techo value\tupdated\tnew" {
		t.Fatalf("replaced show = %q, %v", shown, err)
	}
}

func TestCLIExportIsDeterministic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "export.db")
	for _, command := range []string{"z command", "a command"} {
		if _, err := runCLI(t, path, "", "add", command); err != nil {
			t.Fatal(err)
		}
	}
	out, err := runCLI(t, path, "", "export")
	if err != nil {
		t.Fatal(err)
	}
	var exported []exportPattern
	if err := json.Unmarshal([]byte(out), &exported); err != nil {
		t.Fatal(err)
	}
	if len(exported) != 2 || exported[0].Command != "a command" || exported[1].Command != "z command" {
		t.Fatalf("export order = %+v", exported)
	}
}

func TestDBPathUsesStateDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HTF_DB", "")
	t.Setenv("XDG_STATE_HOME", root)
	got, err := dbPath()
	want := filepath.Join(root, "htf", "htf.db")
	if err != nil || got != want {
		t.Fatalf("dbPath = %q, %v; want %q", got, err, want)
	}
}

func TestDBPathUsesOverrideAndCreatesParent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "custom.db")
	t.Setenv("HTF_DB", path)
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "ignored"))

	got, err := dbPath()
	if err != nil || got != path {
		t.Fatalf("dbPath = %q, %v; want %q", got, err, path)
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil || !info.IsDir() {
		t.Fatalf("override parent was not created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("override parent mode = %o, want 700", info.Mode().Perm())
	}
}

func TestDBPathIgnoresRelativeXDGStateHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HTF_DB", "")
	t.Setenv("XDG_STATE_HOME", "relative/state")

	var want string
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", root)
		t.Setenv("LOCALAPPDATA", root)
		want = filepath.Join(root, "htf", "htf.db")
	} else {
		t.Setenv("HOME", root)
		want = filepath.Join(root, ".local", "state", "htf", "htf.db")
	}

	got, err := dbPath()
	if err != nil || got != want {
		t.Fatalf("dbPath = %q, %v; want %q", got, err, want)
	}
	info, err := os.Stat(filepath.Dir(got))
	if err != nil || !info.IsDir() {
		t.Fatalf("state directory was not created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("state directory mode = %o, want 700", info.Mode().Perm())
	}
}
