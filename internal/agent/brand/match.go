package brand

import (
	"html"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type foundNumber struct {
	value float64
	at    int
}

const nutritionWindowBytes = 2000

var (
	numberPattern  = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
	hiddenBlocks   = regexp.MustCompile(`(?is)<(?:script|style)\b.*?</(?:script|style)\s*>`)
	htmlComments   = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlTags       = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceLikeRunes = strings.NewReplacer(" ", " ", " ", " ", " ", " ", "​", "")
)

func visibleText(markup string) string {
	markup = hiddenBlocks.ReplaceAllString(markup, " ")
	markup = htmlComments.ReplaceAllString(markup, " ")
	markup = htmlTags.ReplaceAllString(markup, " ")
	markup = spaceLikeRunes.Replace(html.UnescapeString(markup))
	return strings.Join(strings.Fields(markup), " ")
}

func numbersIn(text string) []foundNumber {
	var out []foundNumber
	for _, span := range numberPattern.FindAllStringIndex(text, -1) {
		value, err := strconv.ParseFloat(strings.Replace(text[span[0]:span[1]], ",", ".", 1), 64)
		if err == nil {
			out = append(out, foundNumber{value: value, at: span[0]})
		}
	}
	return out
}

func sameNumber(printed, claimed float64) bool {
	return math.Abs(printed-claimed) < 1e-6 || printed == math.Round(claimed)
}

func hasNumber(numbers []foundNumber, claimed float64) bool {
	for _, n := range numbers {
		if sameNumber(n.value, claimed) {
			return true
		}
	}
	return false
}

func macroClaims(p printedFigures) [3]float64 {
	return [3]float64{p.Protein, p.Fat, p.Carbs}
}

func quoteSupports(c candidate) bool {
	numbers := numbersIn(c.Quote)
	if !hasNumber(numbers, c.Printed.Kcal) {
		return false
	}
	matched := 0
	for _, claimed := range macroClaims(c.Printed) {
		if hasNumber(numbers, claimed) {
			matched++
		}
	}
	return matched >= 2
}

func printedTogether(numbers []foundNumber, p printedFigures) bool {
	for i, anchor := range numbers {
		if sameNumber(anchor.value, p.Kcal) && windowHolds(numbers, i, p) {
			return true
		}
	}
	return false
}

func windowHolds(numbers []foundNumber, anchor int, p printedFigures) bool {
	at := numbers[anchor].at
	first := sort.Search(len(numbers), func(i int) bool { return numbers[i].at >= at-nutritionWindowBytes })
	baseSeen := false
	var macroSeen [3]bool
	claims := macroClaims(p)
	for i := first; i < len(numbers) && numbers[i].at <= at+nutritionWindowBytes; i++ {
		baseSeen = baseSeen || sameNumber(numbers[i].value, p.Base)
		for k, claimed := range claims {
			macroSeen[k] = macroSeen[k] || sameNumber(numbers[i].value, claimed)
		}
	}
	matched := 0
	for _, seen := range macroSeen {
		if seen {
			matched++
		}
	}
	return baseSeen && matched >= 2
}

func mentionsBrand(pageText string, q Query) bool {
	squashed := squash(pageText)
	for _, name := range []string{q.Brand, q.Said} {
		if needle := squash(name); needle != "" && strings.Contains(squashed, needle) {
			return true
		}
	}
	return false
}
