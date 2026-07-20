package history

import (
	"errors"
	"testing"

	"github.com/tomdoesdev/htf/internal/pattern"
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

func TestAdHocAndLegacyPipelineValidation(t *testing.T) {
	adHoc := AdHoc("echo typed").WithAction(ActionStdout)
	if adHoc.Kind != KindAdHoc || len(adHoc.Stages) != 0 {
		t.Fatalf("ad-hoc entry = %+v", adHoc)
	}
	if err := adHoc.Validate(); err != nil {
		t.Fatalf("validate ad-hoc entry: %v", err)
	}

	legacy := Entry{
		Kind:    KindPipeline,
		Command: "grep error | sort",
		Stages: []Stage{
			{Pattern: pattern.Pattern{Command: "grep error"}},
			{Pattern: pattern.Pattern{Command: "sort"}},
		},
	}.WithAction(ActionClipboard)
	if err := legacy.Validate(); err != nil {
		t.Fatalf("validate legacy pipeline: %v", err)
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
