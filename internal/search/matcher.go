package search

import (
	"slices"
	"strings"
	"unicode"
)

// These values retain fzf's balance between compact matches and useful word
// boundaries. Command delimiters get their own bonus so flags, paths, shell
// operators, and assignments behave like command tokens.
const (
	scoreMatch               = 16
	scoreGapStart            = -3
	scoreGapExtension        = -1
	bonusBoundaryWhite       = 10
	bonusBoundaryDelimiter   = 9
	bonusBoundary            = 8
	bonusCamel123            = 7
	bonusConsecutive         = 4
	bonusFirstCharMultiplier = 2
	bonusExactCase           = 1
	commandDelimiters        = "-_/\\.:=|;,&()<>"
)

const negativeInfinity = -int(^uint(0)>>1) / 2

type trace uint8

const (
	traceNone trace = iota
	traceStart
	traceMatch
	traceGap
)

type cell struct {
	score       int
	consecutive int
	trace       trace
}

type alignment struct {
	score   int
	offsets []int
	ok      bool
}

// fuzzyMatch finds the highest-scoring ordered alignment using a simplified
// form of fzf's modified Smith-Waterman algorithm. Unlike classic
// Smith-Waterman, every query rune must match; only gaps in the candidate are
// allowed. The full matrix is intentional: htf searches short, in-memory
// command strings and direct backtracking is easier to verify than fzf's
// allocation and fallback optimizations.
func fuzzyMatch(query, text string) alignment {
	patternRunes := []rune(query)
	textRunes := []rune(text)
	if len(patternRunes) == 0 || len(patternRunes) > len(textRunes) {
		return alignment{}
	}

	byteOffsets := make([]int, 0, len(textRunes))
	for offset := range text {
		byteOffsets = append(byteOffsets, offset)
	}
	bonuses := make([]int, len(textRunes))
	for i := range textRunes {
		bonuses[i] = bonusAt(textRunes, i)
	}

	width := len(textRunes)
	matrix := make([]cell, len(patternRunes)*width)
	for i := range matrix {
		matrix[i].score = negativeInfinity
	}

	bestScore := negativeInfinity
	bestColumn := -1
	for row, queryRune := range patternRunes {
		for column, textRune := range textRunes {
			index := row*width + column
			best := cell{score: negativeInfinity}

			if column > 0 {
				left := matrix[index-1]
				if left.trace != traceNone {
					penalty := scoreGapStart
					if left.trace == traceGap {
						penalty = scoreGapExtension
					}
					best = cell{score: left.score + penalty, trace: traceGap}
				}
			}

			if runesEqualFold(queryRune, textRune) {
				matchScore := negativeInfinity
				consecutive := 1
				bonus := bonuses[column]
				matchTrace := traceStart
				if row == 0 {
					matchScore = scoreMatch + bonus*bonusFirstCharMultiplier
				} else if column > 0 {
					diagonal := matrix[(row-1)*width+column-1]
					if diagonal.trace != traceNone {
						matchScore = diagonal.score + scoreMatch
						matchTrace = traceMatch
						if diagonal.trace != traceGap {
							consecutive = diagonal.consecutive + 1
							firstBonus := bonuses[column-consecutive+1]
							if bonus >= bonusBoundary && bonus > firstBonus {
								consecutive = 1
							} else {
								bonus = max(bonus, bonusConsecutive, firstBonus)
							}
						}
						matchScore += bonus
					}
				}
				if matchScore != negativeInfinity && queryRune == textRune {
					matchScore += bonusExactCase
				}
				// Diagonal matches win ties, producing compact deterministic paths.
				if matchScore != negativeInfinity && matchScore >= best.score {
					best = cell{score: matchScore, consecutive: consecutive, trace: matchTrace}
				}
			}

			matrix[index] = best
			if row == len(patternRunes)-1 && best.trace != traceNone && best.score > bestScore {
				bestScore = best.score
				bestColumn = column
			}
		}
	}

	if bestColumn < 0 {
		return alignment{}
	}

	positions := make([]int, 0, len(patternRunes))
	row, column := len(patternRunes)-1, bestColumn
	for row >= 0 && column >= 0 {
		current := matrix[row*width+column]
		switch current.trace {
		case traceGap:
			column--
		case traceStart:
			positions = append(positions, byteOffsets[column])
			row = -1
		case traceMatch:
			positions = append(positions, byteOffsets[column])
			row--
			column--
		default:
			return alignment{}
		}
	}
	slices.Reverse(positions)
	return alignment{score: bestScore, offsets: positions, ok: len(positions) == len(patternRunes)}
}

// bonusAt identifies boundaries that matter in shell commands while keeping
// fzf's generic punctuation, camel-case, and numeric transition behavior.
func bonusAt(text []rune, index int) int {
	if index == 0 {
		return bonusBoundaryWhite
	}
	previous, current := text[index-1], text[index]
	if unicode.IsSpace(previous) {
		return bonusBoundaryWhite
	}
	if strings.ContainsRune(commandDelimiters, previous) {
		return bonusBoundaryDelimiter
	}
	if !isWordRune(previous) {
		return bonusBoundary
	}
	if unicode.IsLower(previous) && unicode.IsUpper(current) ||
		!unicode.IsNumber(previous) && unicode.IsNumber(current) {
		return bonusCamel123
	}
	if !isWordRune(current) {
		return bonusBoundary
	}
	return 0
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

func runesEqualFold(a, b rune) bool {
	return strings.EqualFold(string(a), string(b))
}
