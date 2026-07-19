package pattern

import (
	"os"
	"regexp"
	"strings"
)

// Placeholders let patterns act as templates:
//
//	tar -xzvf {{archive}}
//	kubectl logs -n {{namespace:default}} {{pod}}
//	ssh {{username:.env("USER")}}@{{server:localhost}}
//
// {{name}} marks a blank, {{name:default}} gives it a default, and
// .env("NAME") resolves an environment variable at render time. Environment
// expressions can stand alone or be used within a field's default value.

var (
	templateTokenRe   = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	placeholderNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	envCallRe         = regexp.MustCompile(`\.env\(\s*"([A-Za-z_][A-Za-z0-9_]*)"\s*\)`)
	envExpressionRe   = regexp.MustCompile(`^\.env\(\s*"([A-Za-z_][A-Za-z0-9_]*)"\s*\)$`)
)

type templateTokenKind uint8

const (
	placeholderToken templateTokenKind = iota
	environmentToken
)

// templateToken is the parsed representation of one {{...}} construct.
// Invalid constructs are deliberately left untouched by the renderer.
type templateToken struct {
	kind       templateTokenKind
	name       string
	defaultRaw string
}

// Placeholder is a single named blank in a command template.
type Placeholder struct {
	Name    string
	Default string
}

// Placeholders extracts fill fields from the command in order of first
// appearance, excluding standalone expressions. Repeated names are
// de-duplicated and use the first non-empty evaluated default.
func (p Pattern) Placeholders() []Placeholder {
	matches := templateTokenRe.FindAllString(p.Command, -1)
	if len(matches) == 0 {
		return nil
	}

	seen := make(map[string]int, len(matches))
	out := make([]Placeholder, 0, len(matches))
	for _, match := range matches {
		token, ok := parseTemplateToken(match)
		if !ok || token.kind != placeholderToken {
			continue
		}

		defaultValue := expandEnvironmentCalls(token.defaultRaw)
		if idx, exists := seen[token.name]; exists {
			if out[idx].Default == "" && defaultValue != "" {
				out[idx].Default = defaultValue
			}
			continue
		}
		seen[token.name] = len(out)
		out = append(out, Placeholder{Name: token.name, Default: defaultValue})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// HasPlaceholders reports whether the command contains any user-fillable
// fields. Automatic expressions alone do not require the fill screen.
func (p Pattern) HasPlaceholders() bool {
	for _, match := range templateTokenRe.FindAllString(p.Command, -1) {
		if token, ok := parseTemplateToken(match); ok && token.kind == placeholderToken {
			return true
		}
	}
	return false
}

// ResolveValues returns the effective value used for every editable field.
// Capturing evaluated defaults here lets history reuse what the user saw at
// completion time instead of re-evaluating field defaults later.
func (p Pattern) ResolveValues(values map[string]string) map[string]string {
	placeholders := p.Placeholders()
	if len(placeholders) == 0 {
		return nil
	}
	resolved := make(map[string]string, len(placeholders))
	for _, placeholder := range placeholders {
		if value, exists := values[placeholder.Name]; exists {
			resolved[placeholder.Name] = value
		} else {
			resolved[placeholder.Name] = placeholder.Default
		}
	}
	return resolved
}

// Fill renders a command template. Named placeholders use values[name] or
// their evaluated default, while standalone expressions resolve directly.
func Fill(command string, values map[string]string) string {
	return renderTemplate(command, values, false)
}

// FillPreview is Fill, but fields without a value or default render as
// ⟨name⟩ so the fill screen can show what's still missing.
func FillPreview(command string, values map[string]string) string {
	return renderTemplate(command, values, true)
}

// renderTemplate resolves all supported token types in a single pass. Parsing
// each complete token avoids collisions between field and expression syntax.
func renderTemplate(command string, values map[string]string, preview bool) string {
	defaults := placeholderDefaults(command)
	return templateTokenRe.ReplaceAllStringFunc(command, func(match string) string {
		token, ok := parseTemplateToken(match)
		if !ok {
			return match
		}
		if token.kind == environmentToken {
			return os.Getenv(token.name)
		}
		if value, exists := values[token.name]; exists && (!preview || strings.TrimSpace(value) != "") {
			return value
		}
		if defaultValue := defaults[token.name]; defaultValue != "" {
			return defaultValue
		}
		if preview {
			return "⟨" + token.name + "⟩"
		}
		return ""
	})
}

// parseTemplateToken distinguishes automatic environment expressions from
// named fill fields while preserving the established {{name:default}} syntax.
func parseTemplateToken(raw string) (templateToken, bool) {
	match := templateTokenRe.FindStringSubmatch(raw)
	if len(match) == 0 || match[0] != raw {
		return templateToken{}, false
	}
	content := strings.TrimSpace(match[1])
	if envMatch := envExpressionRe.FindStringSubmatch(content); len(envMatch) != 0 {
		return templateToken{kind: environmentToken, name: envMatch[1]}, true
	}

	name, defaultValue, hasDefault := strings.Cut(content, ":")
	name = strings.TrimSpace(name)
	if !placeholderNameRe.MatchString(name) {
		return templateToken{}, false
	}
	if hasDefault {
		defaultValue = strings.TrimSpace(defaultValue)
	}
	return templateToken{kind: placeholderToken, name: name, defaultRaw: defaultValue}, true
}

// expandEnvironmentCalls evaluates every .env("NAME") expression within a
// default, which supports both pure and composed defaults without shelling out.
func expandEnvironmentCalls(value string) string {
	return envCallRe.ReplaceAllStringFunc(value, func(expression string) string {
		match := envCallRe.FindStringSubmatch(expression)
		return os.Getenv(match[1])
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
