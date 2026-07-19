// Package pipeline models an ordered, session-only composition of command
// patterns. It deliberately knows nothing about TUI focus or persistence.
package pipeline

import (
	"strings"

	"htf/internal/pattern"
)

// Stage is one independently filled occurrence of a saved pattern.
// The source and values are snapshots so later library edits cannot silently
// change a pipeline the user has already assembled.
type Stage struct {
	source pattern.Pattern
	values map[string]string
}

// Pattern returns a defensive copy of the source pattern.
func (s Stage) Pattern() pattern.Pattern { return clonePattern(s.source) }

// Values returns a defensive copy of the explicit placeholder values.
func (s Stage) Values() map[string]string { return cloneValues(s.values) }

// Command renders this stage using the same placeholder semantics as a single
// selected pattern.
func (s Stage) Command() string { return pattern.Fill(s.source.Command, s.values) }

// Pipeline holds command stages in shell execution order.
type Pipeline struct {
	stages []Stage
}

// Clone returns an independent pipeline suitable for preserving a session
// draft while a temporary history pipeline is edited.
func (p Pipeline) Clone() Pipeline {
	copy := Pipeline{stages: make([]Stage, len(p.stages))}
	for i, stage := range p.stages {
		copy.stages[i] = Stage{source: clonePattern(stage.source), values: cloneValues(stage.values)}
	}
	return copy
}

// Len reports the number of stages in the pipeline.
func (p Pipeline) Len() int { return len(p.stages) }

// Add appends an independent occurrence of a pattern and returns its index.
func (p *Pipeline) Add(source pattern.Pattern, values map[string]string) int {
	p.stages = append(p.stages, Stage{
		source: clonePattern(source),
		values: cloneValues(values),
	})
	return len(p.stages) - 1
}

// UpdateValues replaces the explicit values for an existing stage. It returns
// false for an invalid index so callers can safely handle stale UI intents.
func (p *Pipeline) UpdateValues(index int, values map[string]string) bool {
	if !p.valid(index) {
		return false
	}
	p.stages[index].values = cloneValues(values)
	return true
}

// Remove deletes a stage while preserving the order of the remaining stages.
func (p *Pipeline) Remove(index int) bool {
	if !p.valid(index) {
		return false
	}
	copy(p.stages[index:], p.stages[index+1:])
	last := len(p.stages) - 1
	p.stages[last] = Stage{}
	p.stages = p.stages[:last]
	return true
}

// Move relocates a stage to another valid index and preserves relative order
// for all stages between the two positions.
func (p *Pipeline) Move(from, to int) bool {
	if !p.valid(from) || !p.valid(to) {
		return false
	}
	if from == to {
		return true
	}
	stage := p.stages[from]
	if from < to {
		copy(p.stages[from:to], p.stages[from+1:to+1])
	} else {
		copy(p.stages[to+1:from+1], p.stages[to:from])
	}
	p.stages[to] = stage
	return true
}

// Stages returns defensive copies for rendering and usage accounting without
// exposing the pipeline's ordering or placeholder maps to mutation.
func (p Pipeline) Stages() []Stage {
	out := make([]Stage, len(p.stages))
	for i, stage := range p.stages {
		out[i] = Stage{source: clonePattern(stage.source), values: cloneValues(stage.values)}
	}
	return out
}

// Command renders every stage and joins them with a literal shell pipe.
func (p Pipeline) Command() string {
	commands := make([]string, len(p.stages))
	for i, stage := range p.stages {
		commands[i] = stage.Command()
	}
	return strings.Join(commands, " | ")
}

func (p Pipeline) valid(index int) bool { return index >= 0 && index < len(p.stages) }

func clonePattern(source pattern.Pattern) pattern.Pattern {
	copy := source
	copy.Tags = append([]string(nil), source.Tags...)
	return copy
}

func cloneValues(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	copy := make(map[string]string, len(values))
	for name, value := range values {
		copy[name] = value
	}
	return copy
}
