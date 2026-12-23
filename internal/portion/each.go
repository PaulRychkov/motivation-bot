package portion

import (
	"regexp"
	"strings"
)

const (
	eachFrom  = " из "
	eachWords = " на каждый из "
)

var (
	perEach     = regexp.MustCompile(`(?i)(^|[^\p{L}])((?:на|в|к)\s+кажд\p{L}*)(?:(?:\s+\p{L}+)?\s+из\s+(\p{L}+|\d+))?($|[^\p{L}\d])`)
	eachItself  = regexp.MustCompile(`(?:^|[,\s]+)кажд\p{L}*(?:$|\s+)`)
	eachTotal   = regexp.MustCompile(`^.*(?:всего|итого|в\s+сумме|суммарно)\s+(?:это\s+)?(\d+|\p{L}+)`)
	eachOfTimes = regexp.MustCompile(`^\s*(?:день|дня|раз|час|утро|вечер|недел|прием|приём)`)
)

func (t *Tables) PerEach(amount string) (bare string, of float64, found bool) {
	at := perEach.FindStringSubmatchIndex(amount)
	if at == nil || eachOfTimes.MatchString(strings.ToLower(amount[at[5]:])) {
		return amount, 0, false
	}
	if at[6] >= 0 {
		word := strings.ReplaceAll(strings.ToLower(amount[at[6]:at[7]]), "ё", "е")
		value, ok := parseNumber(word)
		if !ok {
			value = t.words.Numerals[word]
		}
		of = value
	}
	return strings.TrimSpace(amount[:at[5]] + amount[at[8]:]), of, true
}

func (t *Tables) EachOf(amount string, of float64) string {
	bare, _, found := t.PerEach(amount)
	if of <= whole {
		return bare
	}
	if !found {
		return bare + eachWords + spokenFigure(of)
	}
	at := perEach.FindStringSubmatchIndex(bare)
	return bare[:at[5]] + eachFrom + spokenFigure(of) + bare[at[5]:]
}

func (t *Tables) cutEach(text string) (string, float64) {
	at := perEach.FindStringSubmatchIndex(text)
	if total := eachTotal.FindStringSubmatchIndex(text); at != nil && total != nil && t.counts(text[total[2]:total[3]]) {
		return text[total[2]:], 0
	}
	if at == nil {
		return eachItself.ReplaceAllString(text, " "), 0
	}
	_, of, found := t.PerEach(text)
	if !found {
		return text, 0
	}
	return text[:at[4]] + text[at[8]:], max(of, whole)
}

func (t *Tables) counts(word string) bool {
	if _, ok := parseNumber(word); ok {
		return true
	}
	_, ok := t.words.Numerals[word]
	return ok
}

func (a Amount) times(of float64) Amount {
	if of == 0 {
		return a
	}
	a.Each = of
	a.Grams, a.ML = a.Grams*of, a.ML*of
	a.Kcal *= of
	a.Nutrient.Grams *= of
	if !a.Stated() {
		a.Count = countOrOne(a.Count) * of
	}
	return a
}
