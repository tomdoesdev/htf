package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"htf/internal/pattern"
	"htf/internal/store"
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

func TestDBPathRelocatesLegacyConfigDatabase(t *testing.T) {
	root := t.TempDir()
	configRoot := filepath.Join(root, "config")
	stateRoot := filepath.Join(root, "state")
	t.Setenv("HTF_DB", "")
	t.Setenv("XDG_CONFIG_HOME", configRoot)
	t.Setenv("XDG_STATE_HOME", stateRoot)
	legacy := filepath.Join(configRoot, "htf", "htf.db")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenSQLite(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(pattern.Pattern{Command: "echo legacy"}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	got, err := dbPath()
	want := filepath.Join(stateRoot, "htf", "htf.db")
	if err != nil || got != want {
		t.Fatalf("dbPath = %q, %v; want %q", got, err, want)
	}
	moved, err := store.OpenSQLite(got)
	if err != nil {
		t.Fatal(err)
	}
	defer moved.Close()
	patterns, err := moved.List()
	if err != nil || len(patterns) != 1 || patterns[0].Command != "echo legacy" {
		t.Fatalf("moved patterns = %+v, %v", patterns, err)
	}
}
