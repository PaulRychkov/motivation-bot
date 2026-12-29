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
	halfShare    = 0.5
	bareLitres   = 3.0
	bareGrams    = 30.0
)

const (
	decimalText  = `\d+(?:[.,]\d+)?`
	perHundred   = `100\s*(?:г|гр|мл|грамм\p{L}*|миллил\p{L}*)`
	energyWord   = `(?:к?кал\p{L}*|кк)(?:$|[^\p{L}])`
	singleRaw    = `(?:батончик|стаканчик)\p{L}*`
	containerRaw = `(?:` + singleRaw + `|(?:упаков|пачк|пачек|банк|банок|бутыл|короб|пакет|плитк|плиток)\p{L}*)`
)

const mixedFigure = `\d+\s+\d+/\d+`

var (
	amountPattern     = regexp.MustCompile(`(` + mixedFigure + `|\d+/\d+|` + decimalText + `)\s*(%?)\s*([\p{L}]+)?`)
	multipliedPattern = regexp.MustCompile(`(` + decimalText + `)\s*(?:[\p{L}]+\s+)?(?:по|x|х|×|\*)\s*(` + decimalText + `)\s*([\p{L}]+)`)
	rangePattern      = regexp.MustCompile(`(` + decimalText + `)\s*[-–—]\s*(` + decimalText + `)\s*([\p{L}]+)?`)
	mixedPattern      = regexp.MustCompile(mixedFigure)
	fractionPattern   = regexp.MustCompile(`\d+/\d+`)
	sharedOfPattern   = regexp.MustCompile(`(?:^|[^\p{L}])(?:от|из)\s+\d`)
	energyPerHundred  = regexp.MustCompile(`(` + decimalText + `)\s*` + energyWord + `\s*(?:/|на|в|за|[-–—:])?\s*` + perHundred)
	hundredOfEnergy   = regexp.MustCompile(perHundred + `\s*(?:/|это|[-–—:=])?\s*(` + decimalText + `)\s*` + energyWord)
	energyTotal       = regexp.MustCompile(`(` + decimalText + `)\s*` + energyWord)
	eatenPattern      = regexp.MustCompile(`(?:^|[^\p{L}])(?:съе(?:л|ден|шь)\p{L}*|поел\p{L}*|выпи(?:л|т)\p{L}*|доел\p{L}*|допи(?:л|т)\p{L}*)`)
	containerPattern  = regexp.MustCompile(`(?:^|[^\p{L}])(` + containerRaw + `)`)
	containerWord     = regexp.MustCompile(`^` + containerRaw + `$`)
	singleWord        = regexp.MustCompile(`^` + singleRaw + `$`)
	servedIn          = regexp.MustCompile(`порци|тарел|миск|стакан|чаш|круж`)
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
	Grams   float64
	ML      float64
	Count   float64
	Unit    Unit
	Sizing  Sizing
	Share   float64
	Parts   float64
	Each    float64
	OfPack  bool
	Single  bool
	Bare    bool
	Kcal    float64
	Kcal100 float64
	Like    []string

	Nutrient StatedNutrient
}

func (a Amount) Stated() bool { return a.Grams > 0 || a.ML > 0 }

func (a Amount) Unweighed() bool { return !a.Stated() && !a.Unit.Volumetric() }

func (a Amount) partOfOne() bool {
	return a.Share < whole && a.Count == 0 && !a.OfPack && !a.Stated() && !slices.ContainsFunc(a.Sizing.Found, servedIn.MatchString)
}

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
	lower := strings.ToLower(text)
	return append(t.numbersIn(lower), t.numbersIn(t.plain(lower))...)
}

func (t *Tables) numbersIn(lower string) []float64 {
	out := Figures(lower)
	for _, found := range mixedPattern.FindAllString(lower, -1) {
		if v, ok := parseNumber(found); ok {
			out = append(out, v)
		}
	}
	for _, found := range fractionPattern.FindAllString(lower, -1) {
		if v, ok := parseNumber(found); ok {
			out = append(out, v)
		}
	}
	_, spelled := t.spelledNumbers(lower)
	out = append(out, spelled...)
	tokens := words(lower)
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
	if integer, fraction, ok := strings.Cut(strings.TrimSpace(text), " "); ok && strings.Contains(fraction, "/") {
		base, okBase := parseNumber(integer)
		part, okPart := parseNumber(strings.TrimSpace(fraction))
		return base + part, okBase && okPart
	}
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
	case word == "кило":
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
	grams, ml float64
	count     float64
	share     float64
	parts     float64
	unit      Unit
	bare      bool
	container bool
	single    bool
	apart     bool
}

func (q quantity) part() float64 {
	if q.count > 0 && q.count < whole && (q.unit == UnitPack || q.single) {
		return q.count
	}
	return countOrOne(q.share)
}

func (q quantity) measured() bool { return q.grams > 0 || q.ml > 0 }

func (q quantity) named() bool { return q.measured() || q.count > 0 || q.share > 0 }

func (t *Tables) readQuantity(text string) quantity {
	out := quantity{unit: UnitPiece}
	if held := containerPattern.FindStringSubmatch(text); held != nil {
		out.single = singleWord.MatchString(held[1])
		out.container = !out.single
	}
	if m := multipliedPattern.FindStringSubmatch(text); m != nil {
		count, ok1 := parseNumber(m[1])
		each, ok2 := parseNumber(m[2])
		if grams, ml, isMeasure := measureWord(m[3]); ok1 && ok2 && isMeasure {
			out.grams, out.ml = count*each*grams, count*each*ml
			return out
		}
	}
	text = rangePattern.ReplaceAllStringFunc(text, middleOf)
	for _, at := range amountPattern.FindAllStringSubmatchIndex(text, -1) {
		if at[4] != at[5] {
			continue
		}
		raw, word := text[at[2]:at[3]], ""
		if at[6] >= 0 && !stopWords[text[at[6]:at[7]]] {
			word = text[at[6]:at[7]]
		}
		value, ok := parseNumber(raw)
		if !ok || value <= 0 || value > maxStatedAmt {
			continue
		}
		if grams, ml, isMeasure := measureWord(word); isMeasure {
			if !out.measured() {
				out.grams, out.ml, out.apart = value*grams, value*ml, !weighsContainer(text, at[2])
			}
			continue
		}
		if word == "" && value >= bareGrams && !out.measured() {
			out.grams = value
			continue
		}
		unit := unitAmong(words(text[at[3]:]))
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
			out.count, out.unit = value, unit
			out.bare = word == "" && strings.ContainsAny(raw, ".,")
		}
	}
	sizing := t.ReadSizes(words(text))
	if out.share == 0 && sizing.Share < whole {
		out.share = sizing.Share
	}
	if out.count == 0 && sizing.Count > 0 {
		out.count = sizing.Count
		out.unit = unitAmong(sizing.Remain)
	}
	return out
}

func (t *Tables) ParseAmount(text string) Amount {
	lower, each := t.cutEach(spokenSpoons(t.plain(text)))
	return t.readAmount(lower).times(each)
}

func (t *Tables) readAmount(lower string) Amount {
	out := Amount{Unit: UnitPiece, Share: whole}
	out.Sizing = t.ReadSizes(words(lower))
	if at := likePattern.FindStringSubmatch(lower); at != nil && !out.Sizing.Same {
		like := t.ParseAmount(at[1])
		like.Like, like.Count = t.nameTokens(at[1], nil), max(like.Count, 0)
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
	out.Nutrient, lower = cutNutrient(lower)
	eaten, container := quantity{}, quantity{}
	if at := eatenPattern.FindStringIndex(lower); at != nil {
		container, eaten = t.readQuantity(lower[:at[0]]), t.readQuantity(lower[at[1]:])
	}
	if !eaten.named() {
		eaten, container = t.readQuantity(lower), quantity{}
	}
	if !eaten.measured() && eaten.part() < whole && container.measured() {
		eaten.grams, eaten.ml, eaten.container = container.grams, container.ml, true
	}
	out.Count, out.Unit, out.Bare = eaten.count, eaten.unit, eaten.bare
	out.OfPack, out.Single = eaten.container, eaten.single
	if eaten.share > 0 {
		out.Share = eaten.share
	}
	if eaten.parts > 1 && eaten.count > 0 && eaten.unit != UnitPack {
		out.Share, out.Parts = whole, eaten.parts
	}
	switch {
	case out.Count > 0:
	case out.OfPack:
		out.Unit = UnitPack
	case out.Single:
		out.Count = whole
	case !eaten.measured() && out.Share == whole:
		if unit, one := oneOfMeasure(lower); one {
			out.Count, out.Unit = whole, unit
		}
	}
	if eaten.measured() {
		times := whole
		switch {
		case (eaten.container || eaten.single) && eaten.apart && eaten.part() < whole:
		case eaten.container || eaten.single:
			times = eaten.part()
			if (eaten.unit == UnitPack || eaten.single) && eaten.count > whole {
				times *= eaten.count
			}
		case sharedOfPattern.MatchString(lower):
			times = out.Share
		}
		out.Grams, out.ML, out.Count, out.Share, out.Parts = eaten.grams*times, eaten.ml*times, 0, whole, 0
	}
	return out
}

func (a Amount) inLitres() float64 {
	if a.Bare && a.Count <= bareLitres {
		return a.Count * a.Share * mlPerLiter
	}
	return 0
}

func (a Amount) told() bool {
	return a.Stated() || a.Count > 0 || a.OfPack || a.Share != whole || a.Sizing.Same || a.Sizing.Scale != whole || a.Kcal > 0 || a.Kcal100 > 0 || a.Nutrient.Grams > 0
}
