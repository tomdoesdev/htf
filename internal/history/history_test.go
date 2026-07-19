package history

import (
	"errors"
	"testing"

	"htf/internal/pattern"
	commandpipeline "htf/internal/pipeline"
)

func TestSingleCapturesResolvedDefaultsAndClones(t *testing.T) {
	t.Setenv("HTF_HISTORY_USER", "alice")
	source := pattern.Pattern{
		ID:      7,
		Command: `ssh {{user:.env("HTF_HISTORY_USER")}}@{{host:localhost}}`,
		Tags:    []string{"ssh"},
	}
	entry := Single(source, map[string]string{"host": "example.com"}, "ssh alice@example.com").WithAction(ActionStdout)
	source.Tags[0] = "changed"

	if got := entry.Stages[0].Values["user"]; got != "alice" {
		t.Fatalf("resolved environment default = %q", got)
	}
	if got := entry.Stages[0].Values["host"]; got != "example.com" {
		t.Fatalf("explicit value = %q", got)
	}
	if got := entry.Stages[0].Pattern.Tags[0]; got != "ssh" {
		t.Fatalf("snapshot tag changed through source alias: %q", got)
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestPipelinePreservesKindAndIndependentStages(t *testing.T) {
	var built commandpipeline.Pipeline
	source := pattern.Pattern{ID: 3, Command: "grep {{term}}"}
	built.Add(source, map[string]string{"term": "error"})
	built.Add(source, map[string]string{"term": "timeout"})
	entry := Pipeline(built.Stages(), built.Command()).WithAction(ActionClipboard)

	if entry.Kind != KindPipeline || len(entry.Stages) != 2 {
		t.Fatalf("pipeline entry = %+v", entry)
	}
	if entry.Stages[0].Values["term"] == entry.Stages[1].Values["term"] {
		t.Fatal("duplicate stages lost independent values")
	}
	clone := entry.Clone()
	clone.Stages[0].Values["term"] = "changed"
	if entry.Stages[0].Values["term"] != "error" {
		t.Fatal("Clone shares stage values")
	}
}

func TestEntryValidationAndSearchProjection(t *testing.T) {
	entry := Single(pattern.Pattern{
		ID:          9,
		Command:     "kubectl logs {{pod}}",
		Description: "show pod output",
		Tags:        []string{"k8s"},
	}, map[string]string{"pod": "api-123"}, "kubectl logs api-123").WithAction(ActionStdout)
	entry.ID = 42
	projection := entry.SearchPattern()
	if projection.ID != 42 || projection.Command != entry.Command || projection.Description == "" {
		t.Fatalf("search projection = %+v", projection)
	}

	bad := entry
	bad.Action = "unknown"
	if err := bad.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("invalid action error = %v", err)
	}
	bad = entry
	bad.Command = "bad\x00command"
	if err := bad.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("invalid command error = %v", err)
	}
}
