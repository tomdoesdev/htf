// Package pattern defines the core domain type for htf: a saved CLI
// pattern with an optional description and tags.
package pattern

import "strings"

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
	parts := strings.Split(s, ",")
	tags := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			tags = append(tags, t)
		}
	}
	return tags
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
