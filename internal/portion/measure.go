package portion

import (
	"regexp"
	"slices"
	"strings"
)

const nameTrim = " ,;:—–-("

var (
	measurePattern  = regexp.MustCompile(`(` + decimalText + `)\s*(?:кг|килограм\p{L}*|кило|г|гр|грамм\p{L}*|мл|миллилитр\p{L}*|л|литр\p{L}*|g|kg|ml|l)($|[^\p{L}])`)
	fractionOnly    = regexp.MustCompile(`^\s*\d*[.,]\d+\s*$`)
	lackingPattern  = regexp.MustCompile(`(?i)\s+без\s+\p{L}+(?:\s+и\s+(?:без\s+)?\p{L}+)?`)
	additionPattern = regexp.MustCompile(`(?i)\s+(?:с|со|без|на|в|под)\s+`)
)

func (t *Tables) Measured(line Line) (said Amount, poured float64, found bool) {
	said, poured = t.AmountOf(line)
	if !measurePattern.MatchString(t.plain(line.Amount)) && !t.litresOnly(line, said) {
		return Amount{}, 0, false
	}
	return said, poured, said.Stated()
}

func (t *Tables) litresOnly(line Line, said Amount) bool {
	return said.Grams == 0 && said.ML > 0 && fractionOnly.MatchString(t.plain(line.Amount))
}

func (t *Tables) OnlyMeasure(line Line) bool {
	if said, _ := t.AmountOf(line); t.litresOnly(line, said) {
		return true
	}
	return len(contentWords(measurePattern.ReplaceAllString(t.plain(line.Amount), "$2"))) == 0
}

func (t *Tables) Quotes(amount, words string) bool {
	quoted := Figures(t.plain(amount))
	said := Figures(t.plain(words))
	return len(quoted) > 0 && !slices.ContainsFunc(quoted, func(figure float64) bool { return !slices.Contains(said, figure) })
}

func WithoutUnsaid(name, words string) string {
	at := additionPattern.FindStringIndex(name)
	if at == nil || at[0] == 0 {
		return name
	}
	head, tail := strings.TrimRight(name[:at[0]], nameTrim), name[at[0]:]
	if strings.Count(name[:at[0]], "(") > strings.Count(name[:at[0]], ")") {
		return name
	}
	said := contentWords(words)
	added := contentWords(tail)
	if anyOf(added, said) || sharedStart(added, said) || !anyOf(contentWords(head), said) {
		return name
	}
	return head
}

func Dropped(was, now string) []string {
	kept := contentWords(now)
	return slices.DeleteFunc(contentWords(was), func(word string) bool { return anyOf([]string{word}, kept) })
}

func Within(name, whole string) bool {
	known := contentWords(whole)
	return !slices.ContainsFunc(contentWords(name), func(word string) bool { return !anyOf([]string{word}, known) })
}

func Mentions(name string, words []string) bool { return anyOf(contentWords(name), words) }

func ContentWords(text string) []string { return contentWords(text) }

func anyOf(words, known []string) bool {
	return slices.ContainsFunc(words, func(word string) bool {
		return slices.ContainsFunc(known, func(other string) bool { return closeness(word, other) > 0 })
	})
}

func sharedStart(words, known []string) bool {
	return slices.ContainsFunc(words, func(word string) bool {
		head := []rune(word)
		return len(head) >= rootLeast && slices.ContainsFunc(known, func(other string) bool { return strings.HasPrefix(other, string(head[:rootLeast])) })
	})
}

func (t *Tables) PieceWeight(name, brand string, unit Unit) (float64, bool) {
	row, score := t.pieceOf(t.wordings(name, brand), unit)
	return row.Grams, score > 0
}
