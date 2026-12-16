package portion

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	gramsPerKg   = 1000.0
	mlPerLiter   = 1000.0
	maxStatedAmt = 20000.0
	whole        = 1.0
	bareLitres   = 3.0
	bareGrams    = 30.0
)

const (
	decimalText  = `\d+(?:[.,]\d+)?`
	perHundred   = `100\s*(?:г|гр|мл|грамм\p{L}*|миллил\p{L}*)`
	energyWord   = `к?кал\p{L}*`
	containerRaw = `(?:упаков|пачк|пачек|банк|банок|бутыл|короб|пакет|плитк|плиток|батончик|стаканчик)\p{L}*`
)

var (
	amountPattern     = regexp.MustCompile(`(\d+/\d+|` + decimalText + `)\s*(%?)\s*([\p{L}]+)?`)
	multipliedPattern = regexp.MustCompile(`(` + decimalText + `)\s*(?:[\p{L}]+\s+)?(?:по|x|х|×|\*)\s*(` + decimalText + `)\s*([\p{L}]+)`)
	rangePattern      = regexp.MustCompile(`(` + decimalText + `)\s*[-–—]\s*(` + decimalText + `)\s*([\p{L}]+)?`)
	halfPattern       = regexp.MustCompile(`пол\s*(стакан\p{L}*|чашк\p{L}*|ложк\p{L}*|литр\p{L}*)`)
	energyPerHundred  = regexp.MustCompile(`(` + decimalText + `)\s*` + energyWord + `\s*(?:/|на|в|за|[-–—:])?\s*` + perHundred)
	hundredOfEnergy   = regexp.MustCompile(perHundred + `\s*(?:/|это|[-–—:=])?\s*(` + decimalText + `)\s*` + energyWord)
	energyTotal       = regexp.MustCompile(`(` + decimalText + `)\s*` + energyWord)
	eatenPattern      = regexp.MustCompile(`(?:^|[^\p{L}])(?:съе(?:л|ден|шь)\p{L}*|поел\p{L}*|выпи(?:л|т)\p{L}*|доел\p{L}*|допи(?:л|т)\p{L}*)`)
	containerPattern  = regexp.MustCompile(`(?:^|[^\p{L}])` + containerRaw)
	containerWord     = regexp.MustCompile(`^` + containerRaw + `$`)
	likePattern       = regexp.MustCompile(`(?:^|[^\p{L}])(?:как|словно|размером\s+с|величиной\s+с)\s+(.+)$`)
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
	Share    float64
	Parts    float64
	OfPack   bool
	Bare     bool
	Kcal     float64
	Kcal100  float64
	Like     []string
}

func (a Amount) Stated() bool { return a.Grams > 0 || a.ML > 0 }

func (a Amount) Counted() bool { return a.Count > 0 }

var figurePattern = regexp.MustCompile(decimalText)

func Figures(text string) []float64 {
	var out []float64
	for _, found := range figurePattern.FindAllString(text, -1) {
		if v, ok := parseNumber(found); ok {
			out = append(out, v)
		}
	}
	return out
}

func (t *Tables) Numbers(text string) []float64 {
	out := Figures(text)
	tokens := words(strings.ToLower(text))
	for _, row := range t.words.Sizes {
		if row.Kind == sizeSameKind {
			continue
		}
		for _, phrase := range row.Phrases {
			if findPhrase(tokens, phrase) != phraseNoMatch {
				out = append(out, row.Factor)
				break
			}
		}
	}
	return out
}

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

func cutNumber(text string, pattern *regexp.Regexp) (float64, string) {
	at := pattern.FindStringSubmatchIndex(text)
	if at == nil {
		return 0, text
	}
	v, ok := parseNumber(text[at[2]:at[3]])
	if !ok {
		return 0, text
	}
	return v, text[:at[0]] + " " + text[at[1]:]
}

type quantity struct {
	grams, ml  float64
	count      float64
	share      float64
	parts      float64
	unit       Unit
	unitWord   string
	bare       bool
	container  bool
	multiplied bool
}

func (q quantity) measured() bool { return q.grams > 0 || q.ml > 0 }

func (q quantity) named() bool { return q.measured() || q.count > 0 || q.share > 0 }

func unitAmong(tokens []string) (Unit, string) {
	for _, tok := range tokens {
		if u, ok := knownUnit(tok); ok {
			return u, tok
		}
	}
	return UnitPiece, ""
}

func (t *Tables) readQuantity(text string) quantity {
	out := quantity{unit: UnitPiece, container: containerPattern.MatchString(text)}
	if m := multipliedPattern.FindStringSubmatch(text); m != nil {
		count, ok1 := parseNumber(m[1])
		each, ok2 := parseNumber(m[2])
		if grams, ml, isMeasure := measureWord(m[3]); ok1 && ok2 && isMeasure {
			out.grams, out.ml, out.multiplied = count*each*grams, count*each*ml, true
			return out
		}
	}
	text = rangePattern.ReplaceAllStringFunc(text, middleOf)
	for _, at := range amountPattern.FindAllStringSubmatchIndex(text, -1) {
		if at[4] != at[5] {
			continue
		}
		raw, word := text[at[2]:at[3]], ""
		if at[6] >= 0 {
			word = text[at[6]:at[7]]
		}
		value, ok := parseNumber(raw)
		if !ok || value <= 0 || value > maxStatedAmt {
			continue
		}
		if grams, ml, isMeasure := measureWord(word); isMeasure {
			if !out.measured() {
				out.grams, out.ml = value*grams, value*ml
			}
			continue
		}
		if word == "" && value >= bareGrams && !out.measured() {
			out.grams = value
			continue
		}
		unit, unitWord := unitAmong(words(text[at[3]:]))
		if strings.Contains(raw, "/") && value < whole && !unit.Volumetric() {
			if out.share == 0 {
				out.share = value
				if numerator, denominator, _ := strings.Cut(raw, "/"); numerator == "1" {
					out.parts, _ = parseNumber(denominator)
				}
			}
			continue
		}
		if out.count == 0 {
			out.count, out.unit, out.unitWord = value, unit, unitWord
			out.bare = word == "" && strings.ContainsAny(raw, ".,")
		}
	}
	sizing := t.ReadSizes(words(text))
	if out.share == 0 && sizing.Share < whole {
		out.share = sizing.Share
	}
	if out.count == 0 && sizing.Count > 0 {
		out.count = sizing.Count
		out.unit, out.unitWord = unitAmong(sizing.Remain)
	}
	return out
}

func (t *Tables) ParseAmount(text string) Amount {
	lower := strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	lower = halfPattern.ReplaceAllString(lower, "0,5 $1")
	for _, abbreviation := range spoonAbbreviations {
		lower = abbreviation.pattern.ReplaceAllString(lower, abbreviation.replacement)
	}
	out := Amount{Raw: text, Unit: UnitPiece, Share: whole}
	out.Sizing = t.ReadSizes(words(lower))
	if at := likePattern.FindStringSubmatch(lower); at != nil && !out.Sizing.Same {
		like := t.ParseAmount(at[1])
		like.Raw, like.Like, like.Count = text, t.nameTokens(at[1], nil), max(like.Count, 0)
		if like.Count == 0 {
			like.Count = whole
		}
		like.Like = slices.DeleteFunc(like.Like, func(token string) bool { return len(figurePattern.FindString(token)) == len(token) })
		return like
	}
	if out.Kcal100, lower = cutNumber(lower, energyPerHundred); out.Kcal100 == 0 {
		out.Kcal100, lower = cutNumber(lower, hundredOfEnergy)
	}
	out.Kcal, lower = cutNumber(lower, energyTotal)
	eaten, container := quantity{}, quantity{}
	if at := eatenPattern.FindStringIndex(lower); at != nil {
		container, eaten = t.readQuantity(lower[:at[0]]), t.readQuantity(lower[at[1]:])
	}
	if !eaten.named() {
		eaten, container = t.readQuantity(lower), quantity{}
	}
	if !eaten.measured() && eaten.share > 0 && container.measured() {
		eaten.grams, eaten.ml, eaten.container = container.grams, container.ml, true
	}
	out.Count, out.Unit, out.UnitWord, out.Bare = eaten.count, eaten.unit, eaten.unitWord, eaten.bare
	out.OfPack = eaten.container
	if eaten.share > 0 {
		out.Share = eaten.share
	}
	if eaten.parts > 1 && eaten.count > 0 && eaten.unit != UnitPack {
		out.Share, out.Parts = whole, eaten.parts
	}
	if out.OfPack && out.Count == 0 {
		out.Unit = UnitPack
	}
	if eaten.measured() {
		times := whole
		if eaten.container {
			times = out.Share
			if eaten.unit == UnitPack && eaten.count > whole {
				times *= eaten.count
			}
		}
		out.Grams, out.ML, out.Count, out.Share, out.Parts = eaten.grams*times, eaten.ml*times, 0, whole, 0
	}
	return out
}

func (a Amount) inLitres() float64 {
	if a.Bare && a.Count <= bareLitres {
		return a.Count * mlPerLiter
	}
	return 0
}
