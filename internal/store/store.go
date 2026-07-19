// Package store abstracts pattern persistence. The TUI and CLI only
// depend on the Store interface, so swapping SQLite for Turso/libsql
// (or anything else) means adding one file that satisfies Store.
package store

import (
	"errors"

	"htf/internal/history"
	"htf/internal/pattern"
)

// ErrNotFound is returned when an operation references a pattern ID
// that does not exist.
var ErrNotFound = errors.New("pattern not found")

// ImportResult summarizes an atomic merge into a store.
type ImportResult struct {
	Added   int
	Skipped int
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
	// AppendHistory persists one command completion and prunes old events.
	AppendHistory(entry history.Entry) error
	// ListHistory returns retained events newest first.
	ListHistory() ([]history.Entry, error)
	// DeleteHistory removes one retained event.
	DeleteHistory(id int64) error
	// Merge atomically adds non-empty patterns whose commands are not present.
	Merge(patterns []pattern.Pattern) (ImportResult, error)
	// Close releases any underlying resources.
	Close() error
}
