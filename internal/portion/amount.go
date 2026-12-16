package portion

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	gramsPerKg   = 1000.0
	mlPerLiter   = 1000.0
	maxStatedAmt = 20000.0
)

var (
	amountPattern     = regexp.MustCompile(`(\d+/\d+|\d+(?:[.,]\d+)?)\s*(%?)\s*([\p{L}]+)?`)
	multipliedPattern = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*(?:[\p{L}]+\s+)?(?:по|x|х|×|\*)\s*(\d+(?:[.,]\d+)?)\s*([\p{L}]+)`)
	rangePattern      = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*[-–—]\s*(\d+(?:[.,]\d+)?)\s*([\p{L}]+)?`)
	halfPattern       = regexp.MustCompile(`пол\s*(стакан\p{L}*|чашк\p{L}*|ложк\p{L}*|литр\p{L}*)`)
)

var spoonAbbreviations = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(^|[^\p{L}])ст\s*\.\s*л\.?`), "${1}ложек"},
	{regexp.MustCompile(`(^|[^\p{L}])ч\s*\.\s*л\.?`), "${1}чайных"},
	{regexp.MustCompile(`(^|[^\p{L}])дес\s*\.\s*л\.?`), "${1}десертных"},
}

type Amount struct {
	Raw      string
	Grams    float64
	ML       float64
	Count    float64
	Unit     Unit
	UnitWord string
	Sizing   Sizing
}

func (a Amount) Stated() bool { return a.Grams > 0 || a.ML > 0 }

func (a Amount) Counted() bool { return a.Count > 0 }

func parseNumber(text string) (float64, bool) {
	if num, den, ok := strings.Cut(text, "/"); ok {
		n, err1 := strconv.ParseFloat(num, 64)
		d, err2 := strconv.ParseFloat(den, 64)
		if err1 != nil || err2 != nil || d == 0 {
			return 0, false
		}
		return n / d, true
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 64)
	return v, err == nil
}

func measureWord(word string) (grams, ml float64, ok bool) {
	switch {
	case word == "кг" || strings.HasPrefix(word, "килогр") || word == "kg":
		return gramsPerKg, 0, true
	case word == "г" || word == "гр" || word == "g" || strings.HasPrefix(word, "грамм"):
		return 1, 0, true
	case word == "мл" || word == "ml" || strings.HasPrefix(word, "миллил"):
		return 0, 1, true
	case word == "л" || word == "l" || strings.HasPrefix(word, "литр"):
		return 0, mlPerLiter, true
	}
	return 0, 0, false
}

func middleOf(span string) string {
	m := rangePattern.FindStringSubmatch(span)
	low, ok1 := parseNumber(m[1])
	high, ok2 := parseNumber(m[2])
	if !ok1 || !ok2 {
		return span
	}
	return strconv.FormatFloat((low+high)/2, 'f', -1, 64) + " " + m[3]
}

func (t *Tables) ParseAmount(text string) Amount {
	lower := strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	lower = halfPattern.ReplaceAllString(lower, "0,5 $1")
	for _, abbreviation := range spoonAbbreviations {
		lower = abbreviation.pattern.ReplaceAllString(lower, abbreviation.replacement)
	}
	out := Amount{Raw: text, Unit: UnitPiece}
	out.Sizing = t.ReadSizes(words(lower))
	if m := multipliedPattern.FindStringSubmatch(lower); m != nil {
		count, ok1 := parseNumber(m[1])
		each, ok2 := parseNumber(m[2])
		if grams, ml, isMeasure := measureWord(m[3]); ok1 && ok2 && isMeasure {
			out.Grams, out.ML = count*each*grams, count*each*ml
			return out
		}
	}
	lower = rangePattern.ReplaceAllStringFunc(lower, middleOf)
	for _, m := range amountPattern.FindAllStringSubmatch(lower, -1) {
		if m[2] != "" {
			continue
		}
		value, ok := parseNumber(m[1])
		if !ok || value <= 0 || value > maxStatedAmt {
			continue
		}
		if grams, ml, isMeasure := measureWord(m[3]); isMeasure {
			out.Grams, out.ML = value*grams, value*ml
			return out
		}
		out.Count, out.UnitWord = value, m[3]
		out.Unit = ParseUnit(m[3])
		return out
	}
	if out.Sizing.Count > 0 {
		out.Count = out.Sizing.Count
		for _, tok := range out.Sizing.Remain {
			if u := ParseUnit(tok); u != UnitPiece {
				out.Unit, out.UnitWord = u, tok
			}
		}
	}
	return out
}
