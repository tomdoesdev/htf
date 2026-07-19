package pattern

import (
	"regexp"
	"strings"
)

// Placeholders let patterns act as templates:
//
//	tar -xzvf {{archive}}
//	kubectl logs -n {{namespace:default}} {{pod}}
//
// {{name}} marks a blank; {{name:default}} pre-fills it. The TUI opens
// a fill screen for these before handing the command back.

var placeholderRe = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+?)\s*(?::([^{}]*))?\}\}`)

// Placeholder is a single named blank in a command template.
type Placeholder struct {
	Name    string
	Default string
}

// Placeholders extracts the placeholders from the command in order of
// first appearance, de-duplicated by name. The first non-empty default
// wins for repeated names.
func (p Pattern) Placeholders() []Placeholder {
	matches := placeholderRe.FindAllStringSubmatch(p.Command, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]int, len(matches))
	out := make([]Placeholder, 0, len(matches))
	for _, m := range matches {
		name, def := m[1], m[2]
		if idx, ok := seen[name]; ok {
			if out[idx].Default == "" && def != "" {
				out[idx].Default = def
			}
			continue
		}
		seen[name] = len(out)
		out = append(out, Placeholder{Name: name, Default: def})
	}
	return out
}

// HasPlaceholders reports whether the command contains any blanks.
func (p Pattern) HasPlaceholders() bool {
	return placeholderRe.MatchString(p.Command)
}

// Fill substitutes values into the command. Every occurrence of a named
// placeholder is replaced with values[name]; names missing from the map
// fall back to their declared default.
func Fill(command string, values map[string]string) string {
	defaults := placeholderDefaults(command)
	return placeholderRe.ReplaceAllStringFunc(command, func(m string) string {
		sub := placeholderRe.FindStringSubmatch(m)
		name := sub[1]
		if v, ok := values[name]; ok {
			return v
		}
		return defaults[name]
	})
}

// FillPreview is Fill, but names without a value or default render as
// ⟨name⟩ so the fill screen can show a live preview of what's missing.
func FillPreview(command string, values map[string]string) string {
	defaults := placeholderDefaults(command)
	return placeholderRe.ReplaceAllStringFunc(command, func(m string) string {
		sub := placeholderRe.FindStringSubmatch(m)
		name := sub[1]
		if v, ok := values[name]; ok && strings.TrimSpace(v) != "" {
			return v
		}
		def := defaults[name]
		if def != "" {
			return def
		}
		return "⟨" + name + "⟩"
	})
}

// placeholderDefaults resolves repeated placeholders once so every occurrence
// uses the same first non-empty default shown by the fill form.
func placeholderDefaults(command string) map[string]string {
	defaults := make(map[string]string)
	for _, placeholder := range (Pattern{Command: command}).Placeholders() {
		defaults[placeholder.Name] = placeholder.Default
	}
	return defaults
}
