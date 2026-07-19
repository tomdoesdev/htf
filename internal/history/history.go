// Package history defines persistent snapshots of commands completed through
// htf. Snapshots retain templates and resolved values so old uses remain
// structurally reusable after their library patterns change or disappear.
package history

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"htf/internal/pattern"
	commandpipeline "htf/internal/pipeline"
)

const RetentionLimit = 1000

var ErrInvalidEntry = errors.New("invalid history entry")

// Action identifies how a rendered command left the TUI.
type Action string

const (
	ActionStdout    Action = "stdout"
	ActionClipboard Action = "clipboard"
)

// Kind preserves whether a command came from one pattern or the pipeline
// builder, including the meaningful one-stage pipeline case.
type Kind string

const (
	KindSingle   Kind = "single"
	KindPipeline Kind = "pipeline"
)

// Stage is one snapshotted source template and its effective editable values.
type Stage struct {
	Pattern pattern.Pattern   `json:"pattern"`
	Values  map[string]string `json:"values,omitempty"`
}

// Entry is one chronological command completion. ID and CreatedAt are assigned
// by persistence; callers construct drafts with Single or Pipeline.
type Entry struct {
	ID        int64     `json:"-"`
	CreatedAt time.Time `json:"-"`
	Action    Action    `json:"-"`
	Kind      Kind      `json:"-"`
	Command   string    `json:"-"`
	Stages    []Stage   `json:"stages"`
}

// Single creates a history draft from one pattern and its explicit values.
func Single(source pattern.Pattern, values map[string]string, command string) Entry {
	return Entry{
		Kind:    KindSingle,
		Command: command,
		Stages: []Stage{{
			Pattern: clonePattern(source),
			Values:  source.ResolveValues(values),
		}},
	}
}

// Pipeline creates a history draft from the ordered stages rendered by the
// builder. Defaulted values are resolved now rather than at later reuse time.
func Pipeline(stages []commandpipeline.Stage, command string) Entry {
	out := Entry{Kind: KindPipeline, Command: command, Stages: make([]Stage, len(stages))}
	for i, stage := range stages {
		source := stage.Pattern()
		out.Stages[i] = Stage{Pattern: source, Values: source.ResolveValues(stage.Values())}
	}
	return out
}

// WithAction returns a fresh event draft for a particular completion path.
// It also clears persisted identity so replaying an entry always appends.
func (e Entry) WithAction(action Action) Entry {
	copy := e.Clone()
	copy.ID = 0
	copy.CreatedAt = time.Time{}
	copy.Action = action
	return copy
}

// Clone returns a deep copy safe to retain while editors mutate working state.
func (e Entry) Clone() Entry {
	copy := e
	copy.Stages = make([]Stage, len(e.Stages))
	for i, stage := range e.Stages {
		copy.Stages[i] = Stage{
			Pattern: clonePattern(stage.Pattern),
			Values:  cloneValues(stage.Values),
		}
	}
	return copy
}

// Validate rejects malformed or unsafe persisted history data.
func (e Entry) Validate() error {
	if e.Action != ActionStdout && e.Action != ActionClipboard {
		return fmt.Errorf("%w: unknown action %q", ErrInvalidEntry, e.Action)
	}
	if e.Kind != KindSingle && e.Kind != KindPipeline {
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidEntry, e.Kind)
	}
	if strings.TrimSpace(e.Command) == "" || !validText(e.Command) {
		return fmt.Errorf("%w: invalid rendered command", ErrInvalidEntry)
	}
	if len(e.Stages) == 0 || (e.Kind == KindSingle && len(e.Stages) != 1) {
		return fmt.Errorf("%w: kind %q has %d stages", ErrInvalidEntry, e.Kind, len(e.Stages))
	}
	for _, stage := range e.Stages {
		if err := stage.Pattern.Validate(); err != nil {
			return fmt.Errorf("%w: source pattern: %v", ErrInvalidEntry, err)
		}
		for name, value := range stage.Values {
			if !validText(name) || !validText(value) {
				return fmt.Errorf("%w: invalid field value", ErrInvalidEntry)
			}
		}
	}
	return nil
}

// PatternIDs returns source IDs in occurrence order for usage accounting.
func (e Entry) PatternIDs() []int64 {
	ids := make([]int64, len(e.Stages))
	for i, stage := range e.Stages {
		ids[i] = stage.Pattern.ID
	}
	return ids
}

// SearchPattern projects an entry into the existing shared ranker. The exact
// command remains primary while source metadata and values stay searchable.
func (e Entry) SearchPattern() pattern.Pattern {
	var metadata []string
	var tags []string
	for _, stage := range e.Stages {
		metadata = append(metadata, stage.Pattern.Command, stage.Pattern.Description)
		tags = append(tags, stage.Pattern.Tags...)
		names := make([]string, 0, len(stage.Values))
		for name := range stage.Values {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			metadata = append(metadata, name, stage.Values[name])
		}
	}
	return pattern.Pattern{
		ID:          e.ID,
		Command:     e.Command,
		Description: strings.Join(metadata, " "),
		Tags:        pattern.NormalizeTags(tags),
	}
}

func validText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, '\x00')
}

func clonePattern(source pattern.Pattern) pattern.Pattern {
	copy := source
	copy.Tags = append([]string(nil), source.Tags...)
	return copy
}

func cloneValues(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	copy := make(map[string]string, len(values))
	for name, value := range values {
		copy[name] = value
	}
	return copy
}
