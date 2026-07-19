package pipeline

import (
	"reflect"
	"testing"

	"htf/internal/pattern"
)

func TestPipelineRendersOrderedIndependentStages(t *testing.T) {
	var p Pipeline
	filter := pattern.Pattern{ID: 7, Command: "grep {{term}}", Tags: []string{"text"}}
	p.Add(pattern.Pattern{ID: 3, Command: "cat {{file:app.log}}"}, nil)
	p.Add(filter, map[string]string{"term": "error"})
	p.Add(filter, map[string]string{"term": "timeout"})

	if got, want := p.Command(), "cat app.log | grep error | grep timeout"; got != want {
		t.Fatalf("Command() = %q, want %q", got, want)
	}
	if p.Len() != 3 {
		t.Fatalf("Len() = %d, want 3", p.Len())
	}
}

func TestPipelineUpdatesRemovesAndMovesStages(t *testing.T) {
	var p Pipeline
	p.Add(pattern.Pattern{Command: "one {{value}}"}, map[string]string{"value": "1"})
	p.Add(pattern.Pattern{Command: "two"}, nil)
	p.Add(pattern.Pattern{Command: "three"}, nil)

	if !p.UpdateValues(0, map[string]string{"value": "updated"}) {
		t.Fatal("UpdateValues rejected a valid stage")
	}
	if !p.Move(2, 0) {
		t.Fatal("Move rejected valid indexes")
	}
	if !p.Remove(1) {
		t.Fatal("Remove rejected a valid index")
	}
	if got, want := p.Command(), "three | two"; got != want {
		t.Fatalf("Command() = %q, want %q", got, want)
	}
	if !p.Move(0, 1) {
		t.Fatal("Move rejected a valid forward move")
	}
	if got, want := p.Command(), "two | three"; got != want {
		t.Fatalf("forward-moved Command() = %q, want %q", got, want)
	}
}

func TestPipelineBoundsAreSafe(t *testing.T) {
	var p Pipeline
	p.Add(pattern.Pattern{Command: "one"}, nil)

	if p.UpdateValues(-1, nil) || p.UpdateValues(1, nil) {
		t.Fatal("UpdateValues accepted an invalid index")
	}
	if p.Remove(-1) || p.Remove(1) {
		t.Fatal("Remove accepted an invalid index")
	}
	if p.Move(0, 1) || p.Move(2, 0) {
		t.Fatal("Move accepted an invalid index")
	}
	if got := p.Command(); got != "one" {
		t.Fatalf("invalid operations changed pipeline: %q", got)
	}
}

func TestPipelineSnapshotsInputsAndOutputs(t *testing.T) {
	source := pattern.Pattern{Command: "echo {{value}}", Tags: []string{"original"}}
	values := map[string]string{"value": "before"}
	var p Pipeline
	p.Add(source, values)

	source.Command = "changed"
	source.Tags[0] = "changed"
	values["value"] = "after"
	stage := p.Stages()[0]
	returnedValues := stage.Values()
	returnedValues["value"] = "mutated"
	returnedPattern := stage.Pattern()
	returnedPattern.Tags[0] = "mutated"

	if got := p.Command(); got != "echo before" {
		t.Fatalf("snapshot changed through an alias: %q", got)
	}
	if got := p.Stages()[0].Pattern().Tags; !reflect.DeepEqual(got, []string{"original"}) {
		t.Fatalf("snapshotted tags = %v", got)
	}
}

func TestPipelineUsesEnvironmentAndDefaultRendering(t *testing.T) {
	t.Setenv("HTF_PIPELINE_USER", "alice")
	var p Pipeline
	p.Add(pattern.Pattern{Command: `printf '%s' {{user:.env("HTF_PIPELINE_USER")}}`}, nil)
	p.Add(pattern.Pattern{Command: "head -n {{lines:10}}"}, nil)

	if got, want := p.Command(), "printf '%s' alice | head -n 10"; got != want {
		t.Fatalf("Command() = %q, want %q", got, want)
	}
}
