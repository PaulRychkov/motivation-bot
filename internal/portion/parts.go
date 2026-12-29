package portion

import (
	"regexp"
	"slices"
	"strings"
)

const (
	UnitLeaf  Unit = "leaf"
	UnitClove Unit = "clove"
	UnitSprig Unit = "sprig"
	UnitRing  Unit = "ring"
)

type partWord struct {
	pattern *regexp.Regexp
	unit    Unit
	labels  []string
}

var partWords = []partWord{
	{regexp.MustCompile(`^(?:лист(?:а|у|ы|ов|ом|ами|ья|ьев|ик\p{L}*|оч\p{L}*)?|leaf|leaves)$`), UnitLeaf, []string{"leaf"}},
	{regexp.MustCompile(`^(?:зубч\p{L}*|зубок|зубка|зубков|clove|cloves)$`), UnitClove, []string{"clove"}},
	{regexp.MustCompile(`^(?:веточ\p{L}*|sprig|sprigs)$`), UnitSprig, []string{"sprig"}},
	{regexp.MustCompile(`^(?:кольц\p{L}*|колец|колеч\p{L}*|ring|rings)$`), UnitRing, []string{"ring"}},
	{regexp.MustCompile(`^(?:ломт\p{L}*|дольк\p{L}*|долек|пластин\p{L}*|слайс\p{L}*|кружок|кружоч\p{L}*|slice|slices)$`), UnitSlice, []string{"slice", "wedge", "section"}},
}

var oneMeasure = regexp.MustCompile(`^(?:ложк[ау]|ложечк[ау]|стакан|чашк[ау]|чашечк[ау]|кружк[ау]|ломтик|ломоть|дольк[ау]|лист|листик|листочек|зубчик|зубок|веточк[ау]|кольцо|колечко|пластинк[ау]|слайс|кружок|кружочек)$`)

func partUnit(word string) (Unit, bool) {
	for _, part := range partWords {
		if part.pattern.MatchString(word) {
			return part.unit, true
		}
	}
	return UnitPiece, false
}

func (u Unit) part() bool {
	return slices.ContainsFunc(partWords, func(part partWord) bool { return part.unit == u })
}

func vegetable(group Group) bool { return strings.HasPrefix(string(group), "vegetables") }

func (u Unit) cut() bool { return u == UnitSlice || u == UnitRing }

func oneOfMeasure(text string) (Unit, bool) {
	tokens := words(text)
	if !slices.ContainsFunc(tokens, oneMeasure.MatchString) {
		return UnitPiece, false
	}
	return unitAmong(tokens), true
}

func measureOfName(name string) (Unit, bool) {
	tokens := words(name)
	at := slices.IndexFunc(tokens, oneMeasure.MatchString)
	if at < 0 || at > 1 || at == len(tokens)-1 {
		return UnitPiece, false
	}
	if _, kind := spoonKind(tokens[0]); at == 1 && !kind {
		return UnitPiece, false
	}
	return unitAmong(tokens[:at+1]), true
}

func (t *Tables) slicedByNature(forms []wording, group Group) (float64, bool) {
	if !slices.Contains([]Group{Cheese, RefinedGrains, WholeGrains, ProcessedMeat}, group) {
		return 0, false
	}
	piece, fit := t.pieceOf(forms, UnitSlice)
	return piece.Grams, fit > 0 && piece.Unit == pieceSliceUnit
}

func partOfFood(f Food, unit Unit) (float64, bool) {
	at := slices.IndexFunc(partWords, func(part partWord) bool { return part.unit == unit })
	if at < 0 {
		return 0, false
	}
	for _, p := range f.Portions {
		label := words(p.Name)
		if p.Grams > 0 && slices.ContainsFunc(partWords[at].labels, func(name string) bool { return slices.Contains(label, name) }) {
			return p.Grams, true
		}
	}
	return 0, false
}

func (t *Tables) partGrams(u Unit, group Group) (float64, bool) {
	if !u.part() || baked(group) {
		return 0, false
	}
	at := slices.IndexFunc(t.Units, func(r UnitRow) bool { return r.Unit == u && r.AmountUnit == "g" })
	if at < 0 {
		return 0, false
	}
	return t.Units[at].Amount, true
}
