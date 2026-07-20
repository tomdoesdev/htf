// Package search ranks patterns entirely in memory with command-aware fuzzy
// matching and lower-weight metadata matches.
package search

import (
	"sort"
	"strings"

	"github.com/tomdoesdev/htf/internal/pattern"
)

const (
	commandFieldBonus     = 16
	tagFieldBonus         = 8
	descriptionFieldBonus = 0
)

// Match is a ranked pattern with its score and command highlight offsets.
type Match struct {
	Pattern        pattern.Pattern
	CommandMatches []int
	Score          int
}

type candidate struct {
	match    Match
	coverage int
	exact    bool
	score    int
	order    int
}

// Rank returns coverage-first deterministic matches, using input order
// (normally recency) as the final tie-breaker. An empty query returns every
// pattern unchanged.
func Rank(query string, patterns []pattern.Pattern) []Match {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		out := make([]Match, len(patterns))
		for i, p := range patterns {
			out[i] = Match{Pattern: p}
		}
		return out
	}

	normalizedQuery := strings.Join(terms, " ")
	candidates := make([]candidate, 0, len(patterns))
	for order, p := range patterns {
		coverage, score, offsets := rankPattern(terms, normalizedQuery, p)
		if coverage == 0 {
			continue
		}
		candidates = append(candidates, candidate{
			match:    Match{Pattern: p, CommandMatches: offsets, Score: score},
			coverage: coverage,
			exact:    strings.EqualFold(p.Command, normalizedQuery),
			score:    score,
			order:    order,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].coverage != candidates[j].coverage {
			return candidates[i].coverage > candidates[j].coverage
		}
		if candidates[i].exact != candidates[j].exact {
			return candidates[i].exact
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

// rankPattern scores each term against each field. Field order deliberately
// resolves equal adjusted scores in favor of commands, then tags, then the
// description, while command offsets are retained even if metadata scores
// the term more strongly.
func rankPattern(terms []string, normalizedQuery string, p pattern.Pattern) (int, int, []int) {
	coverage := 0
	total := 0
	var commandOffsets []int

	for _, term := range terms {
		bestScore := 0
		matched := false

		if match := fuzzyMatch(term, p.Command); match.ok {
			bestScore = match.score + commandFieldBonus
			matched = true
			commandOffsets = append(commandOffsets, match.offsets...)
		}
		for _, tag := range p.Tags {
			if match := fuzzyMatch(term, tag); match.ok {
				adjusted := match.score + tagFieldBonus
				if !matched || adjusted > bestScore {
					bestScore = adjusted
					matched = true
				}
			}
		}
		if match := fuzzyMatch(term, p.Description); match.ok {
			adjusted := match.score + descriptionFieldBonus
			if !matched || adjusted > bestScore {
				bestScore = adjusted
				matched = true
			}
		}

		if matched {
			coverage++
			total += bestScore
		}
	}

	// A whole-query command alignment rewards ordered command-shaped input.
	// Individual terms still provide partial and reordered matching.
	if len(terms) > 1 {
		if phrase := fuzzyMatch(normalizedQuery, p.Command); phrase.ok {
			total += phrase.score
			return coverage, total, phrase.offsets
		}
	}
	return coverage, total, uniqueSorted(commandOffsets)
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
