package printed

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	grouped      = `\d{1,3}(?:[ \x{a0}\x{2009}\x{202f}]\d{3})+(?:[.,]\d+)?`
	plain        = `\d+(?:[.,]\d+)?`
	longFigure   = 3
	placesMost   = 3
	placeBefore  = 60
	placeAfter   = 12
	energyNear   = 24
	energyApart  = 1.0
	portionApart = 0.02
	hundred      = 100
)

var (
	figureRe  = regexp.MustCompile(grouped + `|` + plain)
	plainRe   = regexp.MustCompile(plain)
	dottedRe  = regexp.MustCompile(`\d{1,3}(?:[.,]\d{3})+`)
	addressRe = regexp.MustCompile(`https?://[^\s<>"«»)\]]+`)
	dateRe    = regexp.MustCompile(`^(?:0[1-9]|[12]\d|3[01])\.(?:0[1-9]|1[0-2])$`)
	energyRe  = regexp.MustCompile(`(?i)ккал|kcal|калори|calor`)
	spaces    = strings.NewReplacer("\u00a0", " ", "\u2009", " ", "\u202f", " ")
	weightRe  = regexp.MustCompile(`(?i)(` + plain + `)\s*(?:гр?|g|мл|ml)(?:[^\p{L}]|$)`)
)

var measures = map[string]bool{
	"₸": true, "тг": true, "тенге": true, "₽": true, "р": true, "руб": true, "$": true, "€": true, "£": true, "%": true, "°": true, "ккал": true, "г": true, "кг": true,
	"мл": true, "л": true, "мг": true, "мкг": true, "км": true, "м": true, "kcal": true, "g": true, "kg": true, "ml": true, "mg": true,
}

type otherUnit struct {
	unit  string
	times float64
}

var otherUnits = map[string]otherUnit{
	"г": {"кг", 1000}, "g": {"kg", 1000}, "мл": {"л", 1000}, "ml": {"l", 1000}, "кг": {"г", 0.001}, "kg": {"g", 0.001}, "л": {"мл", 0.001}, "l": {"ml", 0.001},
}

type Figure struct {
	Text  string
	Value float64
	Unit  string
}

type Set map[float64]bool

func value(text string) (float64, bool) {
	squeezed := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	v, err := strconv.ParseFloat(strings.Replace(squeezed, ",", ".", 1), 64)
	return v, err == nil
}

func Of(text string) Set {
	out := Set{}
	for _, re := range []*regexp.Regexp{figureRe, plainRe} {
		for _, found := range re.FindAllString(text, -1) {
			if v, ok := value(found); ok {
				out[v] = true
			}
		}
	}
	for _, found := range figureRe.FindAllString(text, -1) {
		for parts := strings.Fields(spaces.Replace(found)); len(parts) > 1; parts = parts[1:] {
			if v, ok := value(strings.Join(parts, "")); ok {
				out[v] = true
			}
		}
	}
	for _, found := range dottedRe.FindAllString(text, -1) {
		if v, ok := undotted(found); ok {
			out[v] = true
		}
	}
	return out
}

func undotted(text string) (float64, bool) {
	if dottedRe.FindString(text) != text {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.NewReplacer(".", "", ",", "").Replace(text), 64)
	return v, err == nil
}

func (s Set) Has(v float64) bool {
	if s[v] {
		return true
	}
	for known := range s {
		if math.Abs(known-v) < 1e-6 || v == math.Round(v) && math.Round(known) == v {
			return true
		}
	}
	return false
}

func Addresses(line string) []string {
	var out []string
	for _, found := range addressRe.FindAllString(line, -1) {
		out = append(out, strings.TrimRight(found, ".,;:!?'*"))
	}
	return out
}

func Claims(line string) []Figure {
	line = addressRe.ReplaceAllString(line, " ")
	var out []Figure
	for _, at := range figureRe.FindAllStringIndex(line, -1) {
		if at[0] > 0 && glued(line[:at[0]]) {
			continue
		}
		text := line[at[0]:at[1]]
		if dateRe.MatchString(text) && !measures[unitAfter(line[at[1]:])] {
			continue
		}
		v, ok := value(text)
		if !ok {
			continue
		}
		unit := unitAfter(line[at[1]:])
		if !measures[unit] && len(digits(text)) < longFigure {
			continue
		}
		out = append(out, Figure{Text: text, Value: v, Unit: unit})
	}
	return out
}

func glued(before string) bool {
	last := []rune(before)
	r := last[len(last)-1]
	return unicode.IsLetter(r) || r == '-' && len(last) > 1 && unicode.IsLetter(last[len(last)-2])
}

func digits(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, text)
}

func unitAfter(rest string) string {
	rest = strings.ToLower(strings.TrimLeft(rest, " \u00a0\u2009\u202f"))
	for i, r := range rest {
		if unicode.IsLetter(r) {
			continue
		}
		if i == 0 && (unicode.IsSymbol(r) || r == '%') {
			return string(r)
		}
		return rest[:i]
	}
	return rest
}

func Missing(claims []Figure, page string) []Figure {
	known := Of(page)
	var out []Figure
	for _, c := range claims {
		whole, dotted := undotted(c.Text)
		if !known.Has(c.Value) && !(dotted && known.Has(whole)) && !inAnotherUnit(c, page) {
			out = append(out, c)
		}
	}
	return out
}

func inAnotherUnit(claim Figure, page string) bool {
	other, known := otherUnits[claim.Unit]
	if !known {
		return false
	}
	for _, at := range figureRe.FindAllStringIndex(page, -1) {
		if v, ok := value(page[at[0]:at[1]]); ok && unitAfter(page[at[1]:]) == other.unit && math.Abs(v*other.times-claim.Value) < 1e-6*claim.Value {
			return true
		}
	}
	return false
}

func Beside(page string, missing []Figure) []string {
	units := map[string]bool{}
	for _, m := range missing {
		if measures[m.Unit] {
			units[m.Unit] = true
		}
	}
	var out []string
	last := -1
	for _, at := range figureRe.FindAllStringIndex(page, -1) {
		if at[0] < last || len(out) == placesMost || !units[unitAfter(page[at[1]:])] {
			continue
		}
		out, last = append(out, around(page, at[0], at[1])), at[1]+placeAfter
	}
	return out
}

func around(page string, from, to int) string {
	before, after := []rune(page[:from]), []rune(page[to:])
	return strings.TrimSpace(string(before[max(0, len(before)-placeBefore):]) + page[from:to] + string(after[:min(len(after), placeAfter)]))
}

func Energy(page string) Set {
	out := Set{}
	for _, at := range energyRe.FindAllStringIndex(page, -1) {
		before, after := []rune(page[:at[0]]), []rune(page[at[1]:])
		near := string(before[max(0, len(before)-energyNear):]) + " | " + string(after[:min(len(after), energyNear)])
		for v := range Of(near) {
			out[v] = true
		}
	}
	return out
}

func HoldsEnergy(page string, per100 float64) (holds, readable bool) {
	energy := Energy(page)
	if len(energy) == 0 {
		return false, false
	}
	var weights []float64
	for _, found := range weightRe.FindAllStringSubmatch(page, -1) {
		if v, ok := value(found[1]); ok && v > 0 {
			weights = append(weights, v)
		}
	}
	for v := range energy {
		if math.Abs(v-per100) <= energyApart {
			return true, true
		}
		for _, w := range weights {
			if math.Abs(v/w*hundred-per100) <= portionApart*per100 {
				return true, true
			}
		}
	}
	return false, true
}
