package brand

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	pairReachRunes = 30
	boxesLeast     = 3
	boxPieceSpread = 0.03
)

var (
	countedPattern = regexp.MustCompile(`(?i)(\d{1,3})[\s\p{Z}]*(шт\p{L}*|pcs|pieces?|mints?|конфет\p{L}*|шоколадк\p{L}*|пластин\p{L}*|дол(?:ек|ьк\p{L}*))(?:[^\p{L}]|$)`)
	timesPattern   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])[x×х*][\s\p{Z}]*(\d{1,3})(?:[^\d\p{L}.,]|$)`)
	portionPattern = regexp.MustCompile(`(?i)(?:^|[^\d.,])(\d{1,2})[\s\p{Z}]*[x×х*][\s\p{Z}]*\d+(?:[.,]\d+)?[\s\p{Z}]*(?:г|гр|g|gr)(?:[^\p{L}]|$)`)
	bracketPattern = regexp.MustCompile(`\([\s\p{Z}]*(\d{1,3})[\s\p{Z}]*\)`)
	apiecePattern  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:[x×х*]|по)(?:[^\p{L}]|$)`)
	pairBreak      = regexp.MustCompile(`\d|…|\.\.\.`)
	figureAlone    = regexp.MustCompile(`(\d+(?:[.,]\d+)?)`)
	openedBetween  = regexp.MustCompile(`^\.?[\s\p{Z}]*\([\s\p{Z}]*$`)
	closedBetween  = regexp.MustCompile(`^\.?[\s\p{Z}]*\)[\s\p{Z}]*$`)
	equatedBetween = regexp.MustCompile(`^\.?[\s\p{Z}]*[=/][\s\p{Z}]*$`)
	openingBefore  = regexp.MustCompile(`\([\s\p{Z}]*$`)
	closingAfter   = regexp.MustCompile(`^\.?[\s\p{Z}]*\)`)
	servingBefore  = regexp.MustCompile(`(?i)(?:порци|serving)[^.\d]{0,15}$`)
	markedBetween  = regexp.MustCompile(`^\.?[\s\p{Z}]*[)\]]?[\s\p{Z}]*[=/:,\-–—]?[\s\p{Z}]*[(\[]?[\s\p{Z}]*$`)
)

type mention struct {
	value    float64
	from, to int
	times    bool
}

type pairing struct {
	first, second mention
	gap           string
}

func mentions(text string, pattern *regexp.Regexp, from, to int) []mention {
	var out []mention
	for _, at := range pattern.FindAllStringSubmatchIndex(text, -1) {
		value, err := strconv.ParseFloat(strings.Replace(text[at[2]:at[3]], ",", ".", 1), 64)
		if err == nil {
			out = append(out, mention{value: value, from: at[from], to: at[to]})
		}
	}
	return out
}

func weightMentions(text string, grams float64) []mention {
	other := func(m mention) bool { return !sameNumber(m.value, grams) }
	if inGrams := slices.DeleteFunc(mentions(text, gramsPattern, 2, 5), other); len(inGrams) > 0 {
		return inGrams
	}
	return slices.DeleteFunc(mentions(text, figureAlone, 0, 1), other)
}

func countMentions(text string) []mention {
	out := mentions(text, countedPattern, 2, 5)
	for _, times := range mentions(text, timesPattern, 0, 3) {
		times.times = true
		out = append(out, times)
	}
	out = append(out, mentions(text, portionPattern, 2, 3)...)
	return append(out, mentions(text, bracketPattern, 0, 1)...)
}

func pairings(text string, grams, count float64) []pairing {
	var out []pairing
	for _, weight := range weightMentions(text, grams) {
		for _, counted := range countMentions(text) {
			first, second := weight, counted
			if counted.from < weight.from {
				first, second = counted, weight
			}
			if counted.value != count || first.to > second.from {
				continue
			}
			gap := text[first.to:second.from]
			if utf8.RuneCountInString(gap) <= pairReachRunes && !pairBreak.MatchString(gap) {
				out = append(out, pairing{first: first, second: second, gap: gap})
			}
		}
	}
	return out
}

func (p pairing) apiece() bool {
	return p.first.times || p.second.times || apiecePattern.MatchString(p.gap)
}

func (p pairing) equated(text string) bool {
	switch {
	case servingBefore.MatchString(text[:p.first.from]) && markedBetween.MatchString(p.gap):
		return true
	case openedBetween.MatchString(p.gap):
		return closingAfter.MatchString(text[p.second.to:])
	case closedBetween.MatchString(p.gap):
		return openingBefore.MatchString(text[:p.first.from])
	}
	return equatedBetween.MatchString(p.gap)
}

func pieceOfBoxes(text string) float64 {
	type box struct{ grams, count float64 }
	var boxes []box
	for _, counted := range countMentions(text) {
		if counted.value < 2 || counted.times {
			continue
		}
		for _, weight := range mentions(text, gramsPattern, 2, 5) {
			first, second := counted, weight
			if weight.from < counted.from {
				first, second = weight, counted
			}
			if first.to > second.from {
				continue
			}
			p := pairing{first: first, second: second, gap: text[first.to:second.from]}
			if utf8.RuneCountInString(p.gap) <= pairReachRunes && !pairBreak.MatchString(p.gap) && !p.apiece() {
				boxes = append(boxes, box{grams: weight.value, count: counted.value})
			}
		}
	}
	for _, b := range boxes {
		one := b.grams / b.count
		counts := map[float64]bool{}
		for _, other := range boxes {
			if math.Abs(other.grams/other.count-one) <= boxPieceSpread*one {
				counts[other.count] = true
			}
		}
		if len(counts) >= boxesLeast && one > 0 && one <= pieceGramsAtMost {
			return rounded(one)
		}
	}
	return 0
}

func printedBeside(text string, grams, count float64) bool {
	return grams > 0 && len(pairings(text, grams, count)) > 0
}

func packedTogether(text string, grams, count float64) bool {
	return grams > 0 && count > 1 && slices.ContainsFunc(pairings(text, grams, count), func(p pairing) bool { return !p.apiece() })
}

func servingCount(text string, grams float64) float64 {
	if grams <= 0 {
		return 1
	}
	for _, counted := range countMentions(text) {
		if counted.value < 2 || counted.times {
			continue
		}
		if slices.ContainsFunc(pairings(text, grams, counted.value), func(p pairing) bool { return !p.apiece() && p.equated(text) }) {
			return counted.value
		}
	}
	return 1
}

func boundWeights(text string, pack, piece, pieces float64) (float64, float64) {
	claimed := piece
	if several := servingCount(text, piece); several > 1 {
		piece = rounded(piece / several)
		if pieces == several {
			claimed = 0
		}
	}
	if pieces > 1 && !packedTogether(text, pack, pieces) && !printedBeside(text, claimed, pieces) {
		pieces = 0
	}
	return piece, pieces
}
