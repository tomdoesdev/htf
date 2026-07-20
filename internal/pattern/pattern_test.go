package pattern

import (
	"errors"
	"reflect"
	"testing"
)

func TestNormalizeAndValidate(t *testing.T) {
	p := (Pattern{
		Command:     "  git status  ",
		Description: "  working tree  ",
		Tags:        []string{" git ", "", "git", " status "},
	}).Normalize()
	if p.Command != "git status" || p.Description != "working tree" {
		t.Fatalf("unexpected normalized text: %+v", p)
	}
	if want := []string{"git", "status"}; !reflect.DeepEqual(p.Tags, want) {
		t.Fatalf("tags = %v, want %v", p.Tags, want)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestValidateRejectsInvalidPatterns(t *testing.T) {
	if err := (Pattern{Command: "   "}).Validate(); !errors.Is(err, ErrEmptyCommand) {
		t.Fatalf("empty command error = %v", err)
	}
	if err := (Pattern{Command: "echo\x00secret"}).Validate(); !errors.Is(err, ErrInvalidText) {
		t.Fatalf("NUL command error = %v", err)
	}
	if err := (Pattern{Command: "echo ok", Tags: []string{"prod,critical"}}).Validate(); !errors.Is(err, ErrInvalidTag) {
		t.Fatalf("comma tag error = %v", err)
	}
}
