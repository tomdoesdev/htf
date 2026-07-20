package search

import (
	"reflect"
	"testing"

	"github.com/tomdoesdev/htf/internal/pattern"
)

func patterns() []pattern.Pattern {
	return []pattern.Pattern{
		{ID: 1, Command: "git log --oneline --graph", Description: "branch history", Tags: []string{"git"}},
		{ID: 2, Command: "tar -xzvf archive.tar.gz", Description: "extract gzipped tarball", Tags: []string{"archive"}},
		{ID: 3, Command: "kubectl get pods -A", Description: "list workloads", Tags: []string{"k8s", "kubernetes"}},
	}
}

func TestRankExactAndFuzzy(t *testing.T) {
	got := Rank("git log --oneline --graph", patterns())
	if len(got) == 0 || got[0].Pattern.ID != 1 {
		t.Fatalf("exact command did not rank first: %+v", got)
	}
	got = Rank("gitlog", patterns())
	if len(got) == 0 || got[0].Pattern.ID != 1 {
		t.Fatalf("fuzzy abbreviation did not match git log: %+v", got)
	}
}

func TestRankDescriptionTagsAndRecency(t *testing.T) {
	if got := Rank("extract tarb", patterns()); len(got) == 0 || got[0].Pattern.ID != 2 {
		t.Fatalf("multi-token description match failed: %+v", got)
	}
	if got := Rank("kubernetes", patterns()); len(got) == 0 || got[0].Pattern.ID != 3 {
		t.Fatalf("tag match failed: %+v", got)
	}

	ps := []pattern.Pattern{{ID: 2, Command: "echo two"}, {ID: 1, Command: "echo one"}}
	got := Rank("echo", ps)
	if got[0].Pattern.ID != 2 {
		t.Fatalf("input recency did not break tie: %+v", got)
	}
}

func TestRankUnicodeHighlightOffsets(t *testing.T) {
	ps := []pattern.Pattern{{Command: "echo café"}}
	got := Rank("CAFÉ", ps)
	if len(got) != 1 {
		t.Fatalf("unicode match missing: %+v", got)
	}
	want := []int{5, 6, 7, 8}
	if !reflect.DeepEqual(got[0].CommandMatches, want) {
		t.Fatalf("offsets = %v, want %v", got[0].CommandMatches, want)
	}
}

func TestRankEmptyPreservesOrder(t *testing.T) {
	ps := patterns()
	got := Rank("  ", ps)
	for i := range ps {
		if got[i].Pattern.ID != ps[i].ID {
			t.Fatalf("empty query changed order: %+v", got)
		}
	}
}
