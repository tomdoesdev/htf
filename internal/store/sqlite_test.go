package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/tomdoesdev/htf/internal/history"
	"github.com/tomdoesdev/htf/internal/pattern"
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

	patterns, err := s.List()
	if err != nil || len(patterns) != 1 {
		t.Fatalf("list after add: %+v, %v", patterns, err)
	}
	got := patterns[0]
	if got.Command != "grep -rn TODO ." || got.Description != "find todos" {
		t.Errorf("unexpected pattern: %+v", got)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "grep" || got.Tags[1] != "search" {
		t.Errorf("unexpected tags: %v", got.Tags)
	}
	got, err = s.Get(id)
	if err != nil || got.Command != "grep -rn TODO ." {
		t.Fatalf("get after add: %+v, %v", got, err)
	}

	got.Command = "grep -rin TODO ."
	got.Tags = []string{"grep"}
	if err := s.Update(got); err != nil {
		t.Fatalf("update: %v", err)
	}
	patterns, err = s.List()
	if err != nil || len(patterns) != 1 {
		t.Fatalf("list after update: %+v, %v", patterns, err)
	}
	got2 := patterns[0]
	if got2.Command != "grep -rin TODO ." || len(got2.Tags) != 1 {
		t.Errorf("update not applied: %+v", got2)
	}

	if err := s.Delete(id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	patterns, err = s.List()
	if err != nil || len(patterns) != 0 {
		t.Errorf("list after delete: %+v, %v", patterns, err)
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
	if _, err := s.Get(99); !errors.Is(err, ErrNotFound) {
		t.Errorf("get missing: expected ErrNotFound, got %v", err)
	}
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

func TestHistoryRoundtripOrderingAndDelete(t *testing.T) {
	s := testStore(t)
	source := pattern.Pattern{ID: 12, Command: "echo {{value}}", Description: "print value", Tags: []string{"echo"}}
	first := history.Single(source, map[string]string{"value": "one"}, "echo one").WithAction(history.ActionStdout)
	second := history.Single(source, map[string]string{"value": "two"}, "echo two").WithAction(history.ActionClipboard)
	if err := s.AppendHistory(first); err != nil {
		t.Fatalf("append first: %v", err)
	}
	if err := s.AppendHistory(second); err != nil {
		t.Fatalf("append second: %v", err)
	}

	entries, err := s.ListHistory()
	if err != nil {
		t.Fatalf("list history: %v", err)
	}
	if len(entries) != 2 || entries[0].Command != "echo two" || entries[1].Command != "echo one" {
		t.Fatalf("history order = %+v", entries)
	}
	if entries[0].Action != history.ActionClipboard || entries[0].CreatedAt.IsZero() {
		t.Fatalf("history metadata = %+v", entries[0])
	}
	if got := entries[0].Stages[0].Values["value"]; got != "two" {
		t.Fatalf("decoded stage value = %q", got)
	}
	if err := s.DeleteHistory(entries[0].ID); err != nil {
		t.Fatalf("delete history: %v", err)
	}
	entries, _ = s.ListHistory()
	if len(entries) != 1 || entries[0].Command != "echo one" {
		t.Fatalf("history after delete = %+v", entries)
	}
	if err := s.DeleteHistory(999999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing history error = %v", err)
	}
}

func TestAdHocHistoryRoundtripHasNoStages(t *testing.T) {
	s := testStore(t)
	if err := s.AppendHistory(history.AdHoc("echo typed").WithAction(history.ActionStdout)); err != nil {
		t.Fatalf("append ad-hoc history: %v", err)
	}
	entries, err := s.ListHistory()
	if err != nil || len(entries) != 1 {
		t.Fatalf("list ad-hoc history = %+v, %v", entries, err)
	}
	if entries[0].Kind != history.KindAdHoc || len(entries[0].Stages) != 0 || entries[0].Command != "echo typed" {
		t.Fatalf("ad-hoc history = %+v", entries[0])
	}
}

func TestHistoryRetentionKeepsLatestEvents(t *testing.T) {
	s := testStore(t)
	source := pattern.Pattern{Command: "echo value"}
	for i := 0; i < history.RetentionLimit+1; i++ {
		command := fmt.Sprintf("echo value-%d", i)
		entry := history.Single(source, nil, command).WithAction(history.ActionStdout)
		if err := s.AppendHistory(entry); err != nil {
			t.Fatalf("append history %d: %v", i, err)
		}
	}
	entries, err := s.ListHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != history.RetentionLimit {
		t.Fatalf("retained %d entries, want %d", len(entries), history.RetentionLimit)
	}
	if entries[0].Command != "echo value-1000" || entries[len(entries)-1].Command != "echo value-1" {
		t.Fatalf("retention bounds = %q ... %q", entries[0].Command, entries[len(entries)-1].Command)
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
	}, false)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if result.Added != 1 || result.Skipped != 2 {
		t.Fatalf("result = %+v", result)
	}

	if _, err := s.Merge([]pattern.Pattern{{Command: "before error"}, {Command: "bad\x00command"}}, false); !errors.Is(err, pattern.ErrInvalidText) {
		t.Fatalf("expected validation failure, got %v", err)
	}
	patterns, _ := s.List()
	for _, p := range patterns {
		if p.Command == "before error" {
			t.Fatal("failed merge committed a partial row")
		}
	}
}

func TestMergeCanReplaceExistingMetadata(t *testing.T) {
	s := testStore(t)
	id, err := s.Add(pattern.Pattern{Command: "existing", Description: "old", Tags: []string{"old"}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Merge([]pattern.Pattern{
		{Command: "existing", Description: "new", Tags: []string{"updated"}},
		{Command: "existing", Description: "ignored duplicate"},
		{Command: "added"},
	}, true)
	if err != nil {
		t.Fatalf("replace merge: %v", err)
	}
	if result.Added != 1 || result.Updated != 1 || result.Skipped != 1 {
		t.Fatalf("replace result = %+v", result)
	}
	got, err := s.Get(id)
	if err != nil || got.Description != "new" || len(got.Tags) != 1 || got.Tags[0] != "updated" {
		t.Fatalf("replaced pattern = %+v, %v", got, err)
	}
	if _, err := s.Merge([]pattern.Pattern{
		{Command: "existing", Description: "must roll back"},
		{Command: "bad\x00command"},
	}, true); !errors.Is(err, pattern.ErrInvalidText) {
		t.Fatalf("replace validation error = %v", err)
	}
	got, err = s.Get(id)
	if err != nil || got.Description != "new" {
		t.Fatalf("failed replace committed metadata: %+v, %v", got, err)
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
	// Simulate a database created with the v1 table and user_version 0.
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

func TestMigrationFromV2AddsEmptyHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")
	first, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Add(pattern.Pattern{Command: "existing"}); err != nil {
		t.Fatal(err)
	}
	first.db.Exec(`DROP TABLE command_history`)
	first.db.Exec(`PRAGMA user_version = 2`)
	first.Close()

	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("migrate v2: %v", err)
	}
	defer s.Close()
	patterns, err := s.List()
	if err != nil || len(patterns) != 1 || patterns[0].Command != "existing" {
		t.Fatalf("patterns after migration = %+v, %v", patterns, err)
	}
	entries, err := s.ListHistory()
	if err != nil || len(entries) != 0 {
		t.Fatalf("initial history = %+v, %v", entries, err)
	}
}
