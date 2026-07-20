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

func TestRankReturnsMatchScore(t *testing.T) {
	ps := patterns()
	got := Rank("gitlog", ps)
	_, want, _ := rankPattern([]string{"gitlog"}, "gitlog", ps[0])
	if len(got) == 0 || got[0].Score != want || got[0].Score == 0 {
		t.Fatalf("match score = %+v, want %d", got, want)
	}
}

func TestRankExactCommandBeforeLongerMatch(t *testing.T) {
	ps := []pattern.Pattern{
		{ID: 2, Command: "git log --oneline"},
		{ID: 1, Command: "git log"},
	}
	got := Rank("git log", ps)
	if len(got) != 2 || got[0].Pattern.ID != 1 {
		t.Fatalf("exact command did not outrank longer match: %+v", got)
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

func TestRankCoverageBeforeAlignmentQuality(t *testing.T) {
	ps := []pattern.Pattern{
		{ID: 1, Command: "delete"},
		{ID: 2, Command: "git branch", Description: "remove stale branches"},
		{ID: 3, Command: "unrelated"},
	}
	got := Rank("git delete branch", ps)
	if len(got) != 2 || got[0].Pattern.ID != 2 || got[1].Pattern.ID != 1 {
		t.Fatalf("coverage-first results = %+v", got)
	}
}

func TestRankPrefersCommandThenTagThenDescription(t *testing.T) {
	ps := []pattern.Pattern{
		{ID: 3, Command: "echo three", Description: "deploy"},
		{ID: 2, Command: "echo two", Tags: []string{"deploy"}},
		{ID: 1, Command: "deploy"},
	}
	got := Rank("deploy", ps)
	want := []int64{1, 2, 3}
	for i, id := range want {
		if got[i].Pattern.ID != id {
			t.Fatalf("field ranking = %+v, want IDs %v", got, want)
		}
	}
	if got[1].CommandMatches != nil || got[2].CommandMatches != nil {
		t.Fatalf("metadata-only matches were highlighted: %+v", got)
	}
}

func TestRankOrderedCommandPhraseBonus(t *testing.T) {
	ps := []pattern.Pattern{
		{ID: 2, Command: "branch delete git"},
		{ID: 1, Command: "git branch delete later"},
	}
	got := Rank("git branch delete", ps)
	if len(got) != 2 || got[0].Pattern.ID != 1 {
		t.Fatalf("ordered command did not win: %+v", got)
	}
}

func TestRankCommandBoundaries(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		command string
	}{
		{name: "subcommand", query: "kga", command: "kubectl get pods -A"},
		{name: "long flag", query: "onel", command: "git log --oneline"},
		{name: "path", query: "usbin", command: "ls /usr/local/bin"},
		{name: "assignment", query: "pah", command: "env PATH=/bin sh"},
		{name: "pipeline", query: "ger", command: "cat app.log | grep error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Rank(tt.query, []pattern.Pattern{{Command: tt.command}})
			if len(got) != 1 || len(got[0].CommandMatches) != len([]rune(tt.query)) {
				t.Fatalf("command match = %+v", got)
			}
		})
	}
}

func TestRankExactCaseBreaksFoldedTie(t *testing.T) {
	ps := []pattern.Pattern{{ID: 2, Command: "echo path"}, {ID: 1, Command: "echo PATH"}}
	got := Rank("PATH", ps)
	if got[0].Pattern.ID != 1 {
		t.Fatalf("exact case did not win: %+v", got)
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

func TestRankUnicodeFuzzyHighlightOffsets(t *testing.T) {
	got := Rank("écf", []pattern.Pattern{{Command: "écho café"}})
	want := []int{0, 6, 8}
	if len(got) != 1 || !reflect.DeepEqual(got[0].CommandMatches, want) {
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

func TestFuzzyMatchScoring(t *testing.T) {
	tests := []struct {
		name   string
		query  string
		better string
		worse  string
	}{
		{name: "word boundary", query: "ff", better: "fuzzy-finder", worse: "fuzzyfinder"},
		{name: "first character boundary", query: "br", better: "fo-bar", worse: "foob-r"},
		{name: "consecutive run", query: "foob", better: "foobar", worse: "foo-bar"},
		{name: "camel case", query: "fb", better: "fooBar", worse: "foobaz"},
		{name: "numeric boundary", query: "f2", better: "foo2bar", worse: "fooobar2"},
		{name: "gap extension", query: "ff", better: "fuzzy-finder", worse: "fuzzy-very-blurry-finder"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			better := fuzzyMatch(tt.query, tt.better)
			worse := fuzzyMatch(tt.query, tt.worse)
			if !better.ok || !worse.ok || better.score <= worse.score {
				t.Fatalf("scores: better=%+v worse=%+v", better, worse)
			}
		})
	}
}

func TestFuzzyMatchUsesOptimalLaterOccurrence(t *testing.T) {
	got := fuzzyMatch("abc", "a_____b__c__abc")
	want := []int{12, 13, 14}
	if !got.ok || !reflect.DeepEqual(got.offsets, want) {
		t.Fatalf("alignment = %+v, want offsets %v", got, want)
	}
}

func TestFuzzyMatchPrefersEarlierEqualAlignment(t *testing.T) {
	got := fuzzyMatch("ab", "ab ab")
	want := []int{0, 1}
	if !got.ok || !reflect.DeepEqual(got.offsets, want) {
		t.Fatalf("alignment = %+v, want offsets %v", got, want)
	}
}

func TestFuzzyMatchRequiresEveryQueryRuneInOrder(t *testing.T) {
	for _, query := range []string{"ba", "abc"} {
		if got := fuzzyMatch(query, "ab"); got.ok {
			t.Fatalf("query %q unexpectedly matched: %+v", query, got)
		}
	}
}
