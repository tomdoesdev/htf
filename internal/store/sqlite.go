package store

import (
	"database/sql"
	"fmt"
	"strings"

	_ "github.com/mattn/go-sqlite3"

	"htf/internal/pattern"
)

// Schema migrations run in order, tracked via PRAGMA user_version.
// Adding a migration = appending to this slice; never edit old entries.
var migrations = []string{
	// v1: base table (matches the original pre-migration schema, so
	// existing databases no-op here and pick up from v2).
	`CREATE TABLE IF NOT EXISTS patterns (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		command     TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		tags        TEXT NOT NULL DEFAULT '',
		created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,
	// v2: usage tracking for recency-based ordering.
	`ALTER TABLE patterns ADD COLUMN use_count INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE patterns ADD COLUMN last_used_at TIMESTAMP;`,
}

// FTS5 objects are managed outside numbered migrations because their
// availability depends on how the binary was built (-tags sqlite_fts5).
// ensureFTS retries on every open, so a database first used by a
// non-FTS build upgrades itself the first time an FTS-enabled build
// touches it.
const ftsSchema = `
CREATE VIRTUAL TABLE patterns_fts USING fts5(
	command, description, tags,
	content='patterns', content_rowid='id'
);`

var ftsTriggers = []string{
	`CREATE TRIGGER IF NOT EXISTS patterns_fts_ai AFTER INSERT ON patterns BEGIN
		INSERT INTO patterns_fts(rowid, command, description, tags)
		VALUES (new.id, new.command, new.description, new.tags);
	END;`,
	`CREATE TRIGGER IF NOT EXISTS patterns_fts_ad AFTER DELETE ON patterns BEGIN
		INSERT INTO patterns_fts(patterns_fts, rowid, command, description, tags)
		VALUES ('delete', old.id, old.command, old.description, old.tags);
	END;`,
	`CREATE TRIGGER IF NOT EXISTS patterns_fts_au AFTER UPDATE ON patterns BEGIN
		INSERT INTO patterns_fts(patterns_fts, rowid, command, description, tags)
		VALUES ('delete', old.id, old.command, old.description, old.tags);
		INSERT INTO patterns_fts(rowid, command, description, tags)
		VALUES (new.id, new.command, new.description, new.tags);
	END;`,
}

// SQLite is a Store backed by a local SQLite database file.
type SQLite struct {
	db  *sql.DB
	fts bool
}

var _ Store = (*SQLite)(nil)

// OpenSQLite opens (creating if necessary) the database at path,
// applies pending migrations, and sets up FTS5 when available.
func OpenSQLite(path string) (*SQLite, error) {
	dsn := fmt.Sprintf("file:%s?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on", path)
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	s := &SQLite{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.ensureFTS(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLite) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("bump schema version: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLite) ensureFTS() error {
	var n int
	err := s.db.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'patterns_fts'`,
	).Scan(&n)
	if err != nil {
		return fmt.Errorf("check fts table: %w", err)
	}

	created := false
	if n == 0 {
		if _, err := s.db.Exec(ftsSchema); err != nil {
			if strings.Contains(err.Error(), "no such module: fts5") {
				// Binary built without -tags sqlite_fts5: run degraded.
				s.fts = false
				return nil
			}
			return fmt.Errorf("create fts table: %w", err)
		}
		created = true
	}

	for _, trg := range ftsTriggers {
		if _, err := s.db.Exec(trg); err != nil {
			return fmt.Errorf("create fts trigger: %w", err)
		}
	}
	if created {
		// Backfill the index from existing rows.
		if _, err := s.db.Exec(`INSERT INTO patterns_fts(patterns_fts) VALUES ('rebuild')`); err != nil {
			return fmt.Errorf("rebuild fts index: %w", err)
		}
	}
	s.fts = true
	return nil
}

// SupportsFTS reports whether full-text search is available in this
// build/database.
func (s *SQLite) SupportsFTS() bool { return s.fts }

func (s *SQLite) Add(p pattern.Pattern) (int64, error) {
	res, err := s.db.Exec(
		`INSERT INTO patterns (command, description, tags, created_at, updated_at)
		 VALUES (?, ?, ?, strftime('%Y-%m-%d %H:%M:%f','now'), strftime('%Y-%m-%d %H:%M:%f','now'))`,
		p.Command, p.Description, p.TagString(),
	)
	if err != nil {
		return 0, fmt.Errorf("insert pattern: %w", err)
	}
	return res.LastInsertId()
}

func (s *SQLite) Update(p pattern.Pattern) error {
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
	return checkAffected(res)
}

func (s *SQLite) Delete(id int64) error {
	res, err := s.db.Exec(`DELETE FROM patterns WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete pattern: %w", err)
	}
	return checkAffected(res)
}

// Touch records a use of the pattern; List orders by recency of use.
func (s *SQLite) Touch(id int64) error {
	_, err := s.db.Exec(
		`UPDATE patterns
		    SET use_count = use_count + 1,
		        last_used_at = strftime('%Y-%m-%d %H:%M:%f','now')
		  WHERE id = ?`, id,
	)
	return err
}

func (s *SQLite) Get(id int64) (pattern.Pattern, error) {
	row := s.db.QueryRow(
		`SELECT id, command, description, tags FROM patterns WHERE id = ?`, id,
	)
	p, err := scanPattern(row)
	if err == sql.ErrNoRows {
		return pattern.Pattern{}, ErrNotFound
	}
	return p, err
}

// List returns all patterns: recently used first, then newest.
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
	return collect(rows)
}

// SearchFTS runs a full-text query. Match offsets index rune starts in
// the command (byte offsets), compatible with the fuzzy highlighter.
func (s *SQLite) SearchFTS(query string) ([]FTSMatch, error) {
	if !s.fts {
		return nil, ErrNoFTS
	}
	ftsQuery := buildFTSQuery(query)
	if ftsQuery == "" {
		return nil, nil
	}

	rows, err := s.db.Query(
		`SELECT p.id, p.command, p.description, p.tags,
		        highlight(patterns_fts, 0, char(1), char(2))
		   FROM patterns_fts
		   JOIN patterns p ON p.id = patterns_fts.rowid
		  WHERE patterns_fts MATCH ?
		  ORDER BY bm25(patterns_fts, 5.0, 2.0, 3.0)
		  LIMIT 500`, ftsQuery,
	)
	if err != nil {
		return nil, fmt.Errorf("fts search: %w", err)
	}
	defer rows.Close()

	var out []FTSMatch
	for rows.Next() {
		var p pattern.Pattern
		var tags, highlighted string
		if err := rows.Scan(&p.ID, &p.Command, &p.Description, &tags, &highlighted); err != nil {
			return nil, err
		}
		p.Tags = pattern.ParseTags(tags)
		out = append(out, FTSMatch{
			Pattern:        p,
			CommandMatches: highlightOffsets(highlighted),
		})
	}
	return out, rows.Err()
}

// buildFTSQuery turns free text into a safe FTS5 query: each token is
// quoted (so -, ., " etc. in commands can't break syntax), tokens are
// AND-ed implicitly, and the final token becomes a prefix match so
// results appear as you type.
func buildFTSQuery(query string) string {
	tokens := strings.Fields(query)
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, len(tokens))
	for i, tok := range tokens {
		quoted := `"` + strings.ReplaceAll(tok, `"`, `""`) + `"`
		if i == len(tokens)-1 {
			quoted += "*"
		}
		parts[i] = quoted
	}
	return strings.Join(parts, " ")
}

// highlightOffsets parses highlight() output using \x01/\x02 sentinels
// and returns the byte offsets of matched rune starts.
func highlightOffsets(h string) []int {
	var offsets []int
	var b strings.Builder
	inMatch := false
	for _, r := range h {
		switch r {
		case '\x01':
			inMatch = true
		case '\x02':
			inMatch = false
		default:
			if inMatch {
				offsets = append(offsets, b.Len())
			}
			b.WriteRune(r)
		}
	}
	return offsets
}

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
