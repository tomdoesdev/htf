package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"htf/internal/pattern"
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
	`DROP TRIGGER IF EXISTS patterns_fts_ai;
	 DROP TRIGGER IF EXISTS patterns_fts_ad;
	 DROP TRIGGER IF EXISTS patterns_fts_au;`,
}

const migrationMarkerPrefix = "htf database moved to: "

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
		unlock, err = lockMigration(path + ".schema.lock")
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	db, err := sql.Open("sqlite3", sqliteDSN(path, "immediate"))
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

func sqliteDSN(path, txLock string) string {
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
		"_txlock":       []string{txLock},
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

// Get fetches a pattern by ID.
func (s *SQLite) Get(id int64) (pattern.Pattern, error) {
	row := s.db.QueryRow(
		`SELECT id, command, description, tags FROM patterns WHERE id = ?`, id,
	)
	p, err := scanPattern(row)
	if errors.Is(err, sql.ErrNoRows) {
		return pattern.Pattern{}, ErrNotFound
	}
	if err != nil {
		return pattern.Pattern{}, fmt.Errorf("get pattern: %w", err)
	}
	return p, nil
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

// Merge atomically normalizes, de-duplicates, and inserts imported patterns.
func (s *SQLite) Merge(incoming []pattern.Pattern) (ImportResult, error) {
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
	for _, raw := range incoming {
		p := raw.Normalize()
		if p.Command == "" {
			result.Skipped++
			continue
		}
		if err := p.Validate(); err != nil {
			return ImportResult{}, err
		}
		if _, exists := seen[p.Command]; exists {
			result.Skipped++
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

type scanner interface {
	Scan(dest ...any) error
}

func scanPattern(sc scanner) (pattern.Pattern, error) {
	var p pattern.Pattern
	var tags string
	if err := sc.Scan(&p.ID, &p.Command, &p.Description, &tags); err != nil {
		return pattern.Pattern{}, err
	}
	p.Tags = pattern.ParseTags(tags)
	return p, nil
}

func collect(rows *sql.Rows) ([]pattern.Pattern, error) {
	var out []pattern.Pattern
	for rows.Next() {
		p, err := scanPattern(rows)
		if err != nil {
			return nil, err
		}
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

// PrepareSQLite removes legacy FTS objects by rewriting only canonical data.
// It is safe to call before every open and is a no-op for current databases.
func PrepareSQLite(path string) error {
	if path == ":memory:" {
		return nil
	}
	exists, err := regularFileExists(path)
	if err != nil || !exists {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create database directory: %w", err)
	}
	unlock, err := lockMigration(path + ".migration.lock")
	if err != nil {
		return err
	}
	defer unlock()

	legacy, err := hasLegacyFTS(path)
	if err != nil || !legacy {
		return err
	}
	_, err = rewriteSQLite(path, path, ".pre-fts-removal.bak")
	return err
}

// RelocateSQLite moves a legacy database to a new canonical path through a
// verified logical copy. A marker at the old path prevents silent downgrade
// split-brain, while the original database remains available as a backup.
func RelocateSQLite(source, destination string) error {
	if filepath.Clean(source) == filepath.Clean(destination) {
		return PrepareSQLite(destination)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	unlock, err := lockMigration(destination + ".migration.lock")
	if err != nil {
		return err
	}
	defer unlock()

	sourceExists, err := regularFileExists(source)
	if err != nil {
		return err
	}
	destinationExists, err := regularFileExists(destination)
	if err != nil {
		return err
	}
	if destinationExists {
		if !sourceExists || isMigrationMarker(source) {
			legacy, err := hasLegacyFTS(destination)
			if err != nil || !legacy {
				return err
			}
			_, err = rewriteSQLite(destination, destination, ".pre-fts-removal.bak")
			return err
		}
		return fmt.Errorf("database conflict: both legacy %q and state %q exist; set HTF_DB to choose one", source, destination)
	}
	if !sourceExists {
		return nil
	}
	if isMigrationMarker(source) {
		return fmt.Errorf("database migration marker exists at %q but destination %q is missing", source, destination)
	}

	backup, err := rewriteSQLite(source, destination, ".pre-state-migration.bak")
	if err != nil {
		return err
	}
	marker := migrationMarkerPrefix + destination + "\nbackup: " + backup + "\n"
	if err := os.WriteFile(source, []byte(marker), 0o600); err != nil {
		return fmt.Errorf("write legacy database marker: %w", err)
	}
	return nil
}

func hasLegacyFTS(path string) (bool, error) {
	db, err := sql.Open("sqlite3", sqliteDSN(path, "immediate"))
	if err != nil {
		return false, fmt.Errorf("inspect legacy database: %w", err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(
		`SELECT count(*) FROM sqlite_master
		  WHERE name = 'patterns_fts' OR name LIKE 'patterns_fts_%'`,
	).Scan(&count); err != nil {
		return false, fmt.Errorf("inspect legacy FTS objects: %w", err)
	}
	return count > 0, nil
}

// rewriteSQLite creates a clean database containing only canonical rows. It
// returns the backup path when source and destination differ or are replaced.
func rewriteSQLite(source, destination, backupSuffix string) (string, error) {
	sourceStore, err := OpenSQLite(source)
	if err != nil {
		return "", fmt.Errorf("open source database for migration: %w", err)
	}
	if _, err := sourceStore.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		sourceStore.Close()
		return "", fmt.Errorf("checkpoint source database: %w", err)
	}
	sourceStore.Close()

	sourceDB, err := sql.Open("sqlite3", sqliteDSN(source, "exclusive"))
	if err != nil {
		return "", fmt.Errorf("lock source database: %w", err)
	}
	defer sourceDB.Close()
	sourceTx, err := sourceDB.Begin()
	if err != nil {
		return "", fmt.Errorf("begin source snapshot: %w", err)
	}
	defer sourceTx.Rollback()

	tempFile, err := os.CreateTemp(filepath.Dir(destination), ".htf-migrate-*.db")
	if err != nil {
		return "", fmt.Errorf("create migration database: %w", err)
	}
	tempPath := tempFile.Name()
	if err := tempFile.Close(); err != nil {
		return "", fmt.Errorf("close migration placeholder: %w", err)
	}
	if err := os.Remove(tempPath); err != nil {
		return "", fmt.Errorf("prepare migration database: %w", err)
	}
	committed := false
	defer func() {
		_ = os.Remove(tempPath + ".schema.lock")
		_ = os.Remove(tempPath + ".migration.lock")
		if !committed {
			_ = os.Remove(tempPath)
			_ = os.Remove(tempPath + "-wal")
			_ = os.Remove(tempPath + "-shm")
		}
	}()

	destinationStore, err := OpenSQLite(tempPath)
	if err != nil {
		return "", fmt.Errorf("open migration database: %w", err)
	}
	if err := copyCanonicalRows(sourceTx, destinationStore.db); err != nil {
		destinationStore.Close()
		return "", err
	}
	var integrity string
	if err := destinationStore.db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		destinationStore.Close()
		return "", fmt.Errorf("verify migration database: %w", err)
	}
	if integrity != "ok" {
		destinationStore.Close()
		return "", fmt.Errorf("verify migration database: %s", integrity)
	}
	if err := destinationStore.Close(); err != nil {
		return "", fmt.Errorf("close migration database: %w", err)
	}
	if err := sourceTx.Commit(); err != nil {
		return "", fmt.Errorf("finish source snapshot: %w", err)
	}
	if err := sourceDB.Close(); err != nil {
		return "", fmt.Errorf("close source database: %w", err)
	}

	backup := nextBackupPath(source + backupSuffix)
	if err := os.Rename(source, backup); err != nil {
		return "", fmt.Errorf("backup source database: %w", err)
	}
	if err := moveSQLiteSidecars(source, backup); err != nil {
		_ = os.Rename(backup, source)
		return "", err
	}
	if err := os.Rename(tempPath, destination); err != nil {
		_ = os.Rename(backup, source)
		return "", fmt.Errorf("commit migrated database: %w", err)
	}
	committed = true
	return backup, nil
}

func copyCanonicalRows(source *sql.Tx, destination *sql.DB) error {
	rows, err := source.Query(
		`SELECT id, command, description, tags, created_at, updated_at, use_count, last_used_at
		   FROM patterns ORDER BY id`,
	)
	if err != nil {
		return fmt.Errorf("read source patterns: %w", err)
	}
	defer rows.Close()
	tx, err := destination.Begin()
	if err != nil {
		return fmt.Errorf("begin destination copy: %w", err)
	}
	defer tx.Rollback()
	for rows.Next() {
		var id, useCount int64
		var command, description, tags string
		var createdAt, updatedAt time.Time
		var lastUsedAt sql.NullTime
		if err := rows.Scan(&id, &command, &description, &tags, &createdAt, &updatedAt, &useCount, &lastUsedAt); err != nil {
			return fmt.Errorf("scan source pattern: %w", err)
		}
		if _, err := tx.Exec(
			`INSERT INTO patterns
			 (id, command, description, tags, created_at, updated_at, use_count, last_used_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, command, description, tags, createdAt, updatedAt, useCount, lastUsedAt,
		); err != nil {
			return fmt.Errorf("copy source pattern: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read source patterns: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit destination copy: %w", err)
	}
	return nil
}

func moveSQLiteSidecars(source, backup string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(source + suffix); err == nil {
			if err := os.Rename(source+suffix, backup+suffix); err != nil {
				return fmt.Errorf("backup database sidecar: %w", err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect database sidecar: %w", err)
		}
	}
	return nil
}

func regularFileExists(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect database path %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("database path %q is not a regular file", path)
	}
	return true, nil
}

func isMigrationMarker(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	data := make([]byte, len(migrationMarkerPrefix))
	n, err := file.Read(data)
	return err == nil && n == len(data) && strings.HasPrefix(string(data), migrationMarkerPrefix)
}

func nextBackupPath(base string) string {
	if _, err := os.Stat(base); errors.Is(err, os.ErrNotExist) {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s.%d", base, i)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
}
