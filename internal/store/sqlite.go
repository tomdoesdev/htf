package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"

	"github.com/tomdoesdev/htf/internal/history"
	"github.com/tomdoesdev/htf/internal/pattern"
)

// Schema migrations run in order, tracked via PRAGMA user_version. Old
// migrations are immutable because existing user databases may start at any
// version.
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS patterns (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		command     TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		tags        TEXT NOT NULL DEFAULT '',
		created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,
	`ALTER TABLE patterns ADD COLUMN use_count INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE patterns ADD COLUMN last_used_at TIMESTAMP;`,
	`CREATE TABLE IF NOT EXISTS command_history (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		command     TEXT NOT NULL,
		kind        TEXT NOT NULL,
		action      TEXT NOT NULL,
		stages_json TEXT NOT NULL,
		created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	 CREATE INDEX IF NOT EXISTS command_history_created_idx ON command_history(created_at DESC);`,
}

// SQLite is a Store backed by a local SQLite database file.
type SQLite struct {
	db *sql.DB
}

var _ Store = (*SQLite)(nil)

// OpenSQLite opens a database and applies pending migrations under an
// immediate transaction so concurrent first-time processes cannot race.
func OpenSQLite(path string) (*SQLite, error) {
	var unlock func() error
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
		var err error
		unlock, err = lockDatabase(path + ".schema.lock")
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	db, err := sql.Open("sqlite3", sqliteDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	s := &SQLite{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func sqliteDSN(path string) string {
	var raw string
	if path == ":memory:" {
		raw = "file::memory:"
	} else {
		raw = (&url.URL{Scheme: "file", Path: path}).String()
	}
	values := url.Values{
		"_busy_timeout": []string{"5000"},
		"_foreign_keys": []string{"on"},
		"_journal_mode": []string{"WAL"},
		"_txlock":       []string{"immediate"},
	}
	return raw + "?" + values.Encode()
}

func (s *SQLite) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin schema migration: %w", err)
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("database schema version %d is newer than supported version %d", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		if _, err := tx.Exec(migrations[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			return fmt.Errorf("bump schema version: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema migration: %w", err)
	}
	return nil
}

// Add validates and stores one normalized pattern.
func (s *SQLite) Add(p pattern.Pattern) (int64, error) {
	p = p.Normalize()
	if err := p.Validate(); err != nil {
		return 0, err
	}
	res, err := s.db.Exec(
		`INSERT INTO patterns (command, description, tags, created_at, updated_at)
		 VALUES (?, ?, ?, strftime('%Y-%m-%d %H:%M:%f','now'), strftime('%Y-%m-%d %H:%M:%f','now'))`,
		p.Command, p.Description, p.TagString(),
	)
	if err != nil {
		return 0, fmt.Errorf("insert pattern: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read inserted pattern ID: %w", err)
	}
	return id, nil
}

// Get returns one pattern by its stable database ID.
func (s *SQLite) Get(id int64) (pattern.Pattern, error) {
	var p pattern.Pattern
	var tags string
	err := s.db.QueryRow(
		`SELECT id, command, description, tags FROM patterns WHERE id = ?`, id,
	).Scan(&p.ID, &p.Command, &p.Description, &tags)
	if errors.Is(err, sql.ErrNoRows) {
		return pattern.Pattern{}, ErrNotFound
	}
	if err != nil {
		return pattern.Pattern{}, fmt.Errorf("get pattern: %w", err)
	}
	p.Tags = pattern.ParseTags(tags)
	return p, nil
}

// Update validates and replaces an existing normalized pattern.
func (s *SQLite) Update(p pattern.Pattern) error {
	p = p.Normalize()
	if err := p.Validate(); err != nil {
		return err
	}
	res, err := s.db.Exec(
		`UPDATE patterns
		    SET command = ?, description = ?, tags = ?,
		        updated_at = strftime('%Y-%m-%d %H:%M:%f','now')
		  WHERE id = ?`,
		p.Command, p.Description, p.TagString(), p.ID,
	)
	if err != nil {
		return fmt.Errorf("update pattern: %w", err)
	}
	if err := checkAffected(res); err != nil {
		return fmt.Errorf("update pattern: %w", err)
	}
	return nil
}

// Delete removes an existing pattern.
func (s *SQLite) Delete(id int64) error {
	res, err := s.db.Exec(`DELETE FROM patterns WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete pattern: %w", err)
	}
	if err := checkAffected(res); err != nil {
		return fmt.Errorf("delete pattern: %w", err)
	}
	return nil
}

// Touch records a use of the pattern; List orders by recency of use.
func (s *SQLite) Touch(id int64) error {
	res, err := s.db.Exec(
		`UPDATE patterns
		    SET use_count = use_count + 1,
		        last_used_at = strftime('%Y-%m-%d %H:%M:%f','now')
		  WHERE id = ?`, id,
	)
	if err != nil {
		return fmt.Errorf("touch pattern: %w", err)
	}
	if err := checkAffected(res); err != nil {
		return fmt.Errorf("touch pattern: %w", err)
	}
	return nil
}

// AppendHistory stores one immutable completion and prunes older events in the
// same transaction so the retention bound survives concurrent processes.
func (s *SQLite) AppendHistory(entry history.Entry) error {
	entry = entry.Clone()
	if err := entry.Validate(); err != nil {
		return err
	}
	stages, err := json.Marshal(entry.Stages)
	if err != nil {
		return fmt.Errorf("encode history stages: %w", err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin history append: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`INSERT INTO command_history (command, kind, action, stages_json, created_at)
		 VALUES (?, ?, ?, ?, strftime('%Y-%m-%d %H:%M:%f','now'))`,
		entry.Command, entry.Kind, entry.Action, string(stages),
	); err != nil {
		return fmt.Errorf("insert history: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM command_history
		  WHERE id NOT IN (
			SELECT id FROM command_history ORDER BY id DESC LIMIT ?
		  )`, history.RetentionLimit,
	); err != nil {
		return fmt.Errorf("prune history: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit history append: %w", err)
	}
	return nil
}

// ListHistory returns retained completion snapshots newest first.
func (s *SQLite) ListHistory() ([]history.Entry, error) {
	rows, err := s.db.Query(
		`SELECT id, command, kind, action, stages_json, created_at
		   FROM command_history ORDER BY id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list history: %w", err)
	}
	defer rows.Close()
	var entries []history.Entry
	for rows.Next() {
		var entry history.Entry
		var stagesJSON string
		if err := rows.Scan(&entry.ID, &entry.Command, &entry.Kind, &entry.Action, &stagesJSON, &entry.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan history: %w", err)
		}
		if err := json.Unmarshal([]byte(stagesJSON), &entry.Stages); err != nil {
			return nil, fmt.Errorf("decode history #%d: %w", entry.ID, err)
		}
		if err := entry.Validate(); err != nil {
			return nil, fmt.Errorf("decode history #%d: %w", entry.ID, err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list history: %w", err)
	}
	return entries, nil
}

// DeleteHistory removes one event without affecting source patterns.
func (s *SQLite) DeleteHistory(id int64) error {
	res, err := s.db.Exec(`DELETE FROM command_history WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete history: %w", err)
	}
	if err := checkAffected(res); err != nil {
		return fmt.Errorf("delete history: %w", err)
	}
	return nil
}

// List returns all patterns, recently used first and then newest first.
func (s *SQLite) List() ([]pattern.Pattern, error) {
	rows, err := s.db.Query(
		`SELECT id, command, description, tags
		   FROM patterns
		  ORDER BY COALESCE(last_used_at, created_at) DESC, use_count DESC, id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list patterns: %w", err)
	}
	defer rows.Close()
	patterns, err := collect(rows)
	if err != nil {
		return nil, fmt.Errorf("list patterns: %w", err)
	}
	return patterns, nil
}

// Merge atomically normalizes and de-duplicates imported patterns. Replacement
// updates only user-authored metadata, preserving usage and creation history.
func (s *SQLite) Merge(incoming []pattern.Pattern, replace bool) (ImportResult, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return ImportResult{}, fmt.Errorf("begin pattern merge: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT command FROM patterns`)
	if err != nil {
		return ImportResult{}, fmt.Errorf("read existing commands: %w", err)
	}
	seen := make(map[string]struct{})
	for rows.Next() {
		var command string
		if err := rows.Scan(&command); err != nil {
			rows.Close()
			return ImportResult{}, fmt.Errorf("scan existing command: %w", err)
		}
		seen[command] = struct{}{}
	}
	if err := rows.Close(); err != nil {
		return ImportResult{}, fmt.Errorf("close existing commands: %w", err)
	}
	if err := rows.Err(); err != nil {
		return ImportResult{}, fmt.Errorf("read existing commands: %w", err)
	}

	var result ImportResult
	processed := make(map[string]struct{}, len(incoming))
	for _, raw := range incoming {
		p := raw.Normalize()
		if p.Command == "" {
			result.Skipped++
			continue
		}
		if err := p.Validate(); err != nil {
			return ImportResult{}, err
		}
		if _, duplicate := processed[p.Command]; duplicate {
			result.Skipped++
			continue
		}
		processed[p.Command] = struct{}{}
		if _, exists := seen[p.Command]; exists {
			if !replace {
				result.Skipped++
				continue
			}
			if _, err := tx.Exec(
				`UPDATE patterns
				    SET description = ?, tags = ?,
				        updated_at = strftime('%Y-%m-%d %H:%M:%f','now')
				  WHERE command = ?`,
				p.Description, p.TagString(), p.Command,
			); err != nil {
				return ImportResult{}, fmt.Errorf("replace pattern metadata: %w", err)
			}
			result.Updated++
			continue
		}
		if _, err := tx.Exec(
			`INSERT INTO patterns (command, description, tags, created_at, updated_at)
			 VALUES (?, ?, ?, strftime('%Y-%m-%d %H:%M:%f','now'), strftime('%Y-%m-%d %H:%M:%f','now'))`,
			p.Command, p.Description, p.TagString(),
		); err != nil {
			return ImportResult{}, fmt.Errorf("merge pattern: %w", err)
		}
		seen[p.Command] = struct{}{}
		result.Added++
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, fmt.Errorf("commit pattern merge: %w", err)
	}
	return result, nil
}

// Close releases the database handle.
func (s *SQLite) Close() error { return s.db.Close() }

func collect(rows *sql.Rows) ([]pattern.Pattern, error) {
	var out []pattern.Pattern
	for rows.Next() {
		var p pattern.Pattern
		var tags string
		if err := rows.Scan(&p.ID, &p.Command, &p.Description, &tags); err != nil {
			return nil, err
		}
		p.Tags = pattern.ParseTags(tags)
		out = append(out, p)
	}
	return out, rows.Err()
}

func checkAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
