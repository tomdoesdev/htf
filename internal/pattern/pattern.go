// Package pattern defines the core domain type for htf: a saved CLI
// pattern with an optional description and tags.
package pattern

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	// ErrEmptyCommand is returned when a pattern has no executable content.
	ErrEmptyCommand = errors.New("command cannot be empty")
	// ErrInvalidText is returned when persisted text is not valid UTF-8 or contains NUL.
	ErrInvalidText = errors.New("pattern text must be valid UTF-8 without NUL bytes")
	// ErrInvalidTag is returned when a tag cannot round-trip through storage.
	ErrInvalidTag = errors.New("tags cannot contain commas")
)

// Pattern is a single saved command-line pattern.
type Pattern struct {
	ID          int64
	Command     string
	Description string
	Tags        []string
}

// ParseTags splits a comma-separated tag string into a normalised slice.
// Whitespace is trimmed and empty entries are dropped.
func ParseTags(s string) []string {
	return NormalizeTags(strings.Split(s, ","))
}

// NormalizeTags trims tags, removes empty entries, and de-duplicates exact
// spellings while preserving the user's original order and capitalization.
func NormalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

// Normalize returns the canonical representation persisted by every backend.
func (p Pattern) Normalize() Pattern {
	p.Command = strings.TrimSpace(p.Command)
	p.Description = strings.TrimSpace(p.Description)
	p.Tags = NormalizeTags(p.Tags)
	return p
}

// Validate enforces invariants required by storage, search, and terminal rendering.
func (p Pattern) Validate() error {
	if strings.TrimSpace(p.Command) == "" {
		return ErrEmptyCommand
	}
	texts := make([]string, 0, len(p.Tags)+2)
	texts = append(texts, p.Command, p.Description)
	texts = append(texts, p.Tags...)
	for _, text := range texts {
		if !utf8.ValidString(text) || strings.ContainsRune(text, '\x00') {
			return ErrInvalidText
		}
	}
	for _, tag := range p.Tags {
		if strings.ContainsRune(tag, ',') {
			return ErrInvalidTag
		}
	}
	return nil
}

// TagString renders the tags back to a comma-separated string, suitable
// for storage or for pre-filling an edit form.
func (p Pattern) TagString() string {
	return strings.Join(p.Tags, ", ")
}

// SearchText is the haystack used for fuzzy matching. The command comes
// first so that matched-character indexes below len(Command) can be
// mapped back onto the command for highlighting.
func (p Pattern) SearchText() string {
	var b strings.Builder
	b.WriteString(p.Command)
	if p.Description != "" {
		b.WriteString(" ")
		b.WriteString(p.Description)
	}
	if len(p.Tags) > 0 {
		b.WriteString(" ")
		b.WriteString(strings.Join(p.Tags, " "))
	}
	return b.String()
}
