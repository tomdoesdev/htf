// Package store abstracts pattern persistence. The TUI and CLI only
// depend on the Store interface, so swapping SQLite for Turso/libsql
// (or anything else) means adding one file that satisfies Store.
package store

import (
	"errors"

	"htf/internal/pattern"
)

// ErrNotFound is returned when an operation references a pattern ID
// that does not exist.
var ErrNotFound = errors.New("pattern not found")

// ErrNoFTS is returned by SearchFTS when the binary was built without
// FTS5 support (build with -tags sqlite_fts5).
var ErrNoFTS = errors.New("full-text search unavailable in this build")

// FTSMatch is a full-text search hit. CommandMatches holds byte offsets
// of matched rune starts within Pattern.Command, for highlighting.
type FTSMatch struct {
	Pattern        pattern.Pattern
	CommandMatches []int
}

// Store is the persistence contract for htf.
type Store interface {
	// Add saves a new pattern and returns its assigned ID.
	Add(p pattern.Pattern) (int64, error)
	// Update replaces the stored pattern with the same ID.
	Update(p pattern.Pattern) error
	// Delete removes a pattern by ID.
	Delete(id int64) error
	// Get fetches a single pattern by ID.
	Get(id int64) (pattern.Pattern, error)
	// List returns all patterns, most recently used first.
	List() ([]pattern.Pattern, error)
	// Touch records that a pattern was used (affects List ordering).
	Touch(id int64) error
	// SupportsFTS reports whether SearchFTS is available.
	SupportsFTS() bool
	// SearchFTS runs a ranked full-text query over commands,
	// descriptions, and tags. Returns ErrNoFTS when unsupported.
	SearchFTS(query string) ([]FTSMatch, error)
	// Close releases any underlying resources.
	Close() error
}

// Searcher is the read-only subset of Store the TUI's view screen uses
// for live querying. Mutations still flow through root-handled intents.
type Searcher interface {
	SupportsFTS() bool
	SearchFTS(query string) ([]FTSMatch, error)
}
