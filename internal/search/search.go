// Package search ranks patterns entirely in memory. It combines predictable
// exact and word-prefix matches with fuzzy abbreviation matching.
package search

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sahilm/fuzzy"

	"github.com/tomdoesdev/htf/internal/pattern"
)

// Match is a ranked pattern and the command byte offsets to highlight.
type Match struct {
	Pattern        pattern.Pattern
	CommandMatches []int
}

type candidate struct {
	match Match
	tier  int
	score int
	order int
}

type patternSource []pattern.Pattern

func (s patternSource) String(i int) string { return s[i].SearchText() }
func (s patternSource) Len() int            { return len(s) }

// Rank returns deterministic matches, using input order (normally recency) as
// the final tie-breaker. An empty query returns every pattern unchanged.
func Rank(query string, patterns []pattern.Pattern) []Match {
	query = strings.TrimSpace(query)
	if query == "" {
		out := make([]Match, len(patterns))
		for i, p := range patterns {
			out[i] = Match{Pattern: p}
		}
		return out
	}

	fuzzyMatches := fuzzy.FindFrom(query, patternSource(patterns))
	fuzzyByIndex := make(map[int]fuzzy.Match, len(fuzzyMatches))
	for _, match := range fuzzyMatches {
		fuzzyByIndex[match.Index] = match
	}

	candidates := make([]candidate, 0, len(patterns))
	for i, p := range patterns {
		tier, score, offsets, matched := classify(query, p)
		fuzzyMatch, fuzzyOK := fuzzyByIndex[i]
		if !matched && !fuzzyOK {
			continue
		}
		if !matched {
			tier = 4
			score = fuzzyMatch.Score
			offsets = commandFuzzyOffsets(p.Command, fuzzyMatch.MatchedIndexes)
		} else if fuzzyOK {
			score += fuzzyMatch.Score
		}
		candidates = append(candidates, candidate{
			match: Match{Pattern: p, CommandMatches: offsets},
			tier:  tier,
			score: score,
			order: i,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].tier != candidates[j].tier {
			return candidates[i].tier < candidates[j].tier
		}
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].order < candidates[j].order
	})

	out := make([]Match, len(candidates))
	for i, candidate := range candidates {
		out[i] = candidate.match
	}
	return out
}

// classify assigns the non-fuzzy ranking tiers and highlighting information.
func classify(query string, p pattern.Pattern) (tier, score int, offsets []int, matched bool) {
	if strings.EqualFold(p.Command, query) {
		return 0, 1000, allRuneOffsets(p.Command), true
	}
	if start, end, ok := foldSubstring(p.Command, query); ok {
		score := 500
		if start == 0 {
			score = 700
		}
		return 1, score, offsetsBetween(p.Command, start, end), true
	}

	tokens := strings.Fields(query)
	if len(tokens) > 0 {
		covered := true
		weight := 0
		var commandOffsets []int
		for _, token := range tokens {
			if offsets := wordPrefixOffsets(p.Command, token); offsets != nil {
				weight += 30
				commandOffsets = append(commandOffsets, offsets...)
			} else if wordPrefixOffsets(strings.Join(p.Tags, " "), token) != nil {
				weight += 20
			} else if wordPrefixOffsets(p.Description, token) != nil {
				weight += 10
			} else {
				covered = false
			}
		}
		if covered {
			return 2, weight, uniqueSorted(commandOffsets), true
		}
	}

	if _, _, ok := foldSubstring(strings.Join(p.Tags, " "), query); ok {
		return 3, 20, nil, true
	}
	if _, _, ok := foldSubstring(p.Description, query); ok {
		return 3, 10, nil, true
	}
	return 0, 0, nil, false
}

func commandFuzzyOffsets(command string, indexes []int) []int {
	out := make([]int, 0, len(indexes))
	for _, index := range indexes {
		if index < len(command) {
			out = append(out, index)
		}
	}
	return out
}

func allRuneOffsets(s string) []int {
	out := make([]int, 0, utf8.RuneCountInString(s))
	for index := range s {
		out = append(out, index)
	}
	return out
}

func offsetsBetween(s string, start, end int) []int {
	var out []int
	for index := range s {
		if index >= start && index < end {
			out = append(out, index)
		}
	}
	return out
}

// foldSubstring locates a case-insensitive rune substring while retaining byte
// offsets into the original text for terminal highlighting.
func foldSubstring(haystack, needle string) (int, int, bool) {
	needleRunes := []rune(needle)
	if len(needleRunes) == 0 {
		return 0, 0, true
	}
	haystackRunes := []rune(haystack)
	byteOffsets := make([]int, 0, len(haystackRunes)+1)
	for index := range haystack {
		byteOffsets = append(byteOffsets, index)
	}
	byteOffsets = append(byteOffsets, len(haystack))
	for start := 0; start+len(needleRunes) <= len(haystackRunes); start++ {
		matches := true
		for offset, queryRune := range needleRunes {
			if !runesEqualFold(haystackRunes[start+offset], queryRune) {
				matches = false
				break
			}
		}
		if matches {
			return byteOffsets[start], byteOffsets[start+len(needleRunes)], true
		}
	}
	return 0, 0, false
}

func wordPrefixOffsets(text, token string) []int {
	tokenRunes := []rune(token)
	if len(tokenRunes) == 0 {
		return nil
	}
	runes := []rune(text)
	byteOffsets := make([]int, 0, len(runes)+1)
	for index := range text {
		byteOffsets = append(byteOffsets, index)
	}
	byteOffsets = append(byteOffsets, len(text))
	for start := 0; start+len(tokenRunes) <= len(runes); start++ {
		if start > 0 && isWordRune(runes[start-1]) {
			continue
		}
		matched := true
		for offset, tokenRune := range tokenRunes {
			if !runesEqualFold(runes[start+offset], tokenRune) {
				matched = false
				break
			}
		}
		if matched {
			return offsetsBetween(text, byteOffsets[start], byteOffsets[start+len(tokenRunes)])
		}
	}
	return nil
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

func runesEqualFold(a, b rune) bool {
	return strings.EqualFold(string(a), string(b))
}

func uniqueSorted(offsets []int) []int {
	if len(offsets) == 0 {
		return nil
	}
	sort.Ints(offsets)
	out := offsets[:0]
	for _, offset := range offsets {
		if len(out) == 0 || out[len(out)-1] != offset {
			out = append(out, offset)
		}
	}
	return out
}
