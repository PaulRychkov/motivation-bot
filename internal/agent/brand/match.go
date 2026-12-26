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
	pageTitle      = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title\s*>`)
	pageHeading    = regexp.MustCompile(`(?is)<h1\b[^>]*>(.*?)</h1\s*>`)
	spaceLikeRunes = strings.NewReplacer(" ", " ", " ", " ", " ", " ", "​", "")
)

type page struct {
	name string
	text string
}

func pageName(markup string) string {
	var parts []string
	for _, pattern := range []*regexp.Regexp{pageTitle, pageHeading} {
		for _, found := range pattern.FindAllStringSubmatch(hiddenBlocks.ReplaceAllString(markup, " "), -1) {
			parts = append(parts, visibleText(found[1]))
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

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

func (p page) about(q Query, address string) bool {
	where, _, _ := strings.Cut(address, "?")
	if p.name == "" {
		return mentionsBrand(p.text+" "+where, q)
	}
	return mentionsBrand(p.name+" "+where, q)
}

func mentionsBrand(text string, q Query) bool {
	squashed := sounded(text)
	for _, name := range []string{q.Brand, q.Said} {
		if needle := sounded(name); needle != "" && strings.Contains(squashed, needle) {
			return true
		}
	}
	return false
}

var latinSounds = strings.NewReplacer(
	"а", "a", "б", "b", "в", "v", "г", "g", "д", "d", "е", "e", "ж", "zh", "з", "z", "и", "i", "й", "i", "к", "k", "л", "l", "м", "m",
	"н", "n", "о", "o", "п", "p", "р", "r", "с", "s", "т", "t", "у", "u", "ф", "f", "х", "h", "ц", "ts", "ч", "ch", "ш", "sh", "щ", "sh",
	"ъ", "", "ы", "i", "ь", "", "э", "e", "ю", "iu", "я", "ia",
	"ck", "k", "ch", "ch", "ph", "f", "c", "k", "q", "k", "w", "v", "x", "ks", "y", "i",
)

func sounded(text string) string {
	var b strings.Builder
	var last rune
	for _, r := range latinSounds.Replace(squash(text)) {
		if r != last {
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}
