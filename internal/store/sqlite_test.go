package store

import (
	"path/filepath"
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
	if _, err := s.Get(id); err != ErrNotFound {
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
	if err := s.Update(pattern.Pattern{ID: 99, Command: "x"}); err != ErrNotFound {
		t.Errorf("update missing: expected ErrNotFound, got %v", err)
	}
	if err := s.Delete(99); err != ErrNotFound {
		t.Errorf("delete missing: expected ErrNotFound, got %v", err)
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

func TestFTSSearch(t *testing.T) {
	s := testStore(t)
	if !s.SupportsFTS() {
		t.Skip("built without -tags sqlite_fts5")
	}

	seed := []pattern.Pattern{
		{Command: "tar -xzvf archive.tar.gz", Description: "extract gzipped tarball", Tags: []string{"tar", "compression"}},
		{Command: "git log --oneline --graph", Description: "visualise branch history", Tags: []string{"git"}},
		{Command: "kubectl get pods -A", Description: "list all pods in cluster", Tags: []string{"k8s"}},
	}
	for _, p := range seed {
		if _, err := s.Add(p); err != nil {
			t.Fatalf("add: %v", err)
		}
	}

	// Word search over description.
	got, err := s.SearchFTS("tarball")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(got) != 1 || got[0].Pattern.Command != "tar -xzvf archive.tar.gz" {
		t.Fatalf("description search failed: %+v", got)
	}

	// Prefix search as-you-type.
	got, err = s.SearchFTS("visu")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(got) != 1 || got[0].Pattern.Command != "git log --oneline --graph" {
		t.Fatalf("prefix search failed: %+v", got)
	}

	// Tag search.
	got, err = s.SearchFTS("k8s")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(got) != 1 || got[0].Pattern.Command != "kubectl get pods -A" {
		t.Fatalf("tag search failed: %+v", got)
	}

	// Command-term match produces highlight offsets into the command.
	got, err = s.SearchFTS("kubectl")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(got) != 1 || len(got[0].CommandMatches) == 0 {
		t.Fatalf("expected highlight offsets: %+v", got)
	}
	if got[0].CommandMatches[0] != 0 {
		t.Errorf("expected match at offset 0, got %v", got[0].CommandMatches)
	}

	// Queries with FTS syntax characters must not error (tokens quoted).
	if _, err := s.SearchFTS(`--oneline "quoted" tar*`); err != nil {
		t.Errorf("special chars broke query: %v", err)
	}
}

func TestFTSStaysInSyncViaTriggers(t *testing.T) {
	s := testStore(t)
	if !s.SupportsFTS() {
		t.Skip("built without -tags sqlite_fts5")
	}

	id, _ := s.Add(pattern.Pattern{Command: "rg TODO", Description: "search todos"})

	got, _ := s.SearchFTS("todos")
	if len(got) != 1 {
		t.Fatalf("insert trigger failed: %+v", got)
	}

	// Update re-indexes.
	s.Update(pattern.Pattern{ID: id, Command: "rg FIXME", Description: "search fixmes"})
	if got, _ := s.SearchFTS("todos"); len(got) != 0 {
		t.Errorf("stale index after update")
	}
	if got, _ := s.SearchFTS("fixmes"); len(got) != 1 {
		t.Errorf("update trigger failed")
	}

	// Delete removes from index.
	s.Delete(id)
	if got, _ := s.SearchFTS("fixmes"); len(got) != 0 {
		t.Errorf("stale index after delete")
	}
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
	first.db.Exec(`DROP TABLE IF EXISTS patterns_fts`)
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

	// Re-opening migrates and backfills FTS.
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
	if s.SupportsFTS() {
		got, err := s.SearchFTS("v1")
		if err != nil || len(got) != 1 {
			t.Errorf("fts backfill failed: %v %+v", err, got)
		}
	}
}
