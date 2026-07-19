package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"htf/internal/pattern"
)

func testStore(t *testing.T) *SQLite {
	t.Helper()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRoundtrip(t *testing.T) {
	s := testStore(t)

	id, err := s.Add(pattern.Pattern{
		Command:     "grep -rn TODO .",
		Description: "find todos",
		Tags:        []string{"grep", "search"},
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	got, err := s.Get(id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Command != "grep -rn TODO ." || got.Description != "find todos" {
		t.Errorf("unexpected pattern: %+v", got)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "grep" || got.Tags[1] != "search" {
		t.Errorf("unexpected tags: %v", got.Tags)
	}

	got.Command = "grep -rin TODO ."
	got.Tags = []string{"grep"}
	if err := s.Update(got); err != nil {
		t.Fatalf("update: %v", err)
	}
	got2, _ := s.Get(id)
	if got2.Command != "grep -rin TODO ." || len(got2.Tags) != 1 {
		t.Errorf("update not applied: %+v", got2)
	}

	if err := s.Delete(id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestListNewestFirst(t *testing.T) {
	s := testStore(t)
	for _, c := range []string{"first", "second", "third"} {
		if _, err := s.Add(pattern.Pattern{Command: c}); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	ps, err := s.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(ps) != 3 || ps[0].Command != "third" || ps[2].Command != "first" {
		t.Errorf("unexpected order: %+v", ps)
	}
}

func TestUpdateDeleteMissing(t *testing.T) {
	s := testStore(t)
	if err := s.Update(pattern.Pattern{ID: 99, Command: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update missing: expected ErrNotFound, got %v", err)
	}
	if err := s.Delete(99); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete missing: expected ErrNotFound, got %v", err)
	}
	if err := s.Touch(99); !errors.Is(err, ErrNotFound) {
		t.Errorf("touch missing: expected ErrNotFound, got %v", err)
	}
}

func TestTouchReordersList(t *testing.T) {
	s := testStore(t)
	var ids []int64
	for _, c := range []string{"first", "second", "third"} {
		id, err := s.Add(pattern.Pattern{Command: c})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		ids = append(ids, id)
	}

	// Untouched: newest first.
	ps, _ := s.List()
	if ps[0].Command != "third" {
		t.Fatalf("expected newest first, got %q", ps[0].Command)
	}

	// Touching "first" promotes it.
	if err := s.Touch(ids[0]); err != nil {
		t.Fatalf("touch: %v", err)
	}
	ps, _ = s.List()
	if ps[0].Command != "first" {
		t.Errorf("expected recently used first, got %q", ps[0].Command)
	}
}

func TestMergeIsAtomicAndDeduplicates(t *testing.T) {
	s := testStore(t)
	if _, err := s.Add(pattern.Pattern{Command: "existing"}); err != nil {
		t.Fatal(err)
	}
	result, err := s.Merge([]pattern.Pattern{
		{Command: " new ", Tags: []string{" one ", "one"}},
		{Command: "existing"},
		{Command: "   "},
	})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if result.Added != 1 || result.Skipped != 2 {
		t.Fatalf("result = %+v", result)
	}

	if _, err := s.Merge([]pattern.Pattern{{Command: "before error"}, {Command: "bad\x00command"}}); !errors.Is(err, pattern.ErrInvalidText) {
		t.Fatalf("expected validation failure, got %v", err)
	}
	patterns, _ := s.List()
	for _, p := range patterns {
		if p.Command == "before error" {
			t.Fatal("failed merge committed a partial row")
		}
	}
}

func TestSQLitePathWithURICharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a?b#café.db")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database was not created at exact path: %v", err)
	}
}

func TestConcurrentFirstOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent.db")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s, err := OpenSQLite(path)
			if err == nil {
				_, err = s.Add(pattern.Pattern{Command: string(rune('a' + i))})
				_ = s.Close()
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent open: %v", err)
		}
	}
	s := testStoreAtPath(t, path)
	patterns, err := s.List()
	if err != nil || len(patterns) != workers {
		t.Fatalf("patterns = %d, err = %v", len(patterns), err)
	}
}

func testStoreAtPath(t *testing.T, path string) *SQLite {
	t.Helper()
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrationFromV1Schema(t *testing.T) {
	// Simulate a database created by the original release: v1 table,
	// user_version 0, no usage columns, no FTS.
	dir := t.TempDir()
	path := filepath.Join(dir, "old.db")
	first, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	first.db.Exec(`DROP TABLE patterns`)
	first.db.Exec(`CREATE TABLE patterns (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		command TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		tags TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	first.db.Exec(`INSERT INTO patterns (command, description) VALUES ('old cmd', 'from v1')`)
	first.db.Exec(`PRAGMA user_version = 0`)
	first.Close()

	// Re-opening migrates without losing canonical rows.
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("reopen/migrate: %v", err)
	}
	defer s.Close()

	ps, err := s.List()
	if err != nil {
		t.Fatalf("list after migration: %v", err)
	}
	if len(ps) != 1 || ps[0].Command != "old cmd" {
		t.Fatalf("data lost in migration: %+v", ps)
	}
	if err := s.Touch(ps[0].ID); err != nil {
		t.Errorf("usage columns missing after migration: %v", err)
	}
}

func TestPrepareSQLiteRewritesLegacySearchObjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	s := testStoreAtPath(t, path)
	id, err := s.Add(pattern.Pattern{Command: "echo preserved", Description: "canonical data"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Touch(id); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite3", sqliteDSN(path, "immediate"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		CREATE TABLE patterns_fts (rowid INTEGER PRIMARY KEY, command TEXT);
		CREATE TABLE patterns_fts_data (id INTEGER PRIMARY KEY, block BLOB);
		CREATE TRIGGER patterns_fts_ai AFTER INSERT ON patterns BEGIN
			INSERT INTO patterns_fts(rowid, command) VALUES (new.id, new.command);
		END;
	`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	if err := PrepareSQLite(path); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	clean := testStoreAtPath(t, path)
	patterns, err := clean.List()
	if err != nil || len(patterns) != 1 || patterns[0].Command != "echo preserved" {
		t.Fatalf("canonical data not preserved: %+v, %v", patterns, err)
	}
	legacy, err := hasLegacyFTS(path)
	if err != nil || legacy {
		t.Fatalf("legacy search objects remain: legacy=%v err=%v", legacy, err)
	}
	backups, _ := filepath.Glob(path + ".pre-fts-removal.bak*")
	if len(backups) != 1 {
		t.Fatalf("expected one backup, got %v", backups)
	}
}

func TestRelocateSQLitePreservesDataAndLeavesMarker(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "config", "htf.db")
	destination := filepath.Join(root, "state", "htf.db")
	if err := os.MkdirAll(filepath.Dir(source), 0o700); err != nil {
		t.Fatal(err)
	}
	s := testStoreAtPath(t, source)
	if _, err := s.Add(pattern.Pattern{Command: "echo moved"}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	if err := RelocateSQLite(source, destination); err != nil {
		t.Fatalf("relocate: %v", err)
	}
	marker, err := os.ReadFile(source)
	if err != nil || !strings.HasPrefix(string(marker), migrationMarkerPrefix) {
		t.Fatalf("migration marker = %q, %v", marker, err)
	}
	backups, _ := filepath.Glob(source + ".pre-state-migration.bak*")
	if len(backups) != 1 {
		t.Fatalf("expected source backup, got %v", backups)
	}
	moved := testStoreAtPath(t, destination)
	patterns, err := moved.List()
	if err != nil || len(patterns) != 1 || patterns[0].Command != "echo moved" {
		t.Fatalf("moved data = %+v, %v", patterns, err)
	}
	if err := RelocateSQLite(source, destination); err != nil {
		t.Fatalf("repeat relocation: %v", err)
	}
}

func TestRelocateSQLiteRejectsTwoDatabases(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "config.db")
	destination := filepath.Join(root, "state.db")
	for _, path := range []string{source, destination} {
		s := testStoreAtPath(t, path)
		if _, err := s.Add(pattern.Pattern{Command: path}); err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
	if err := RelocateSQLite(source, destination); err == nil || !strings.Contains(err.Error(), "database conflict") {
		t.Fatalf("conflict error = %v", err)
	}
}
