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

func (t *Tables) withMeasure(amount, fragment string) string {
	own, said := t.ParseAmount(amount), t.ParseAmount(fragment)
	if own.Stated() || own.Count == 0 || said.Count > 0 && said.Count != own.Count {
		return amount
	}
	if slices.ContainsFunc(words(amount), func(word string) bool { _, known := knownUnit(word); return known }) {
		return amount
	}
	for _, word := range words(fragment) {
		if _, ok := partUnit(word); ok {
			return amount + " " + word
		}
	}
	return amount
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

const sauceTitleWords = 2

var plentyWord = regexp.MustCompile(`^(?:не)?(?:много|мало|чуть\p{L}*|капл\p{L}*|полит\p{L}*|налит\p{L}*)$`)

func (t *Tables) TitleOfSauce(name string, others []string, messages ...string) string {
	own := contentWords(name)
	if len(own) == 0 || closeness(own[len(own)-1], sauceWord) == 0 {
		return name
	}
	for _, message := range messages {
		_, part := fragmentAbout(t.spokenText(message), name, "", others)
		spans := spokenPattern.FindAllString(part, -1)
		at := slices.IndexFunc(spans, func(span string) bool { return closeness(strings.ToLower(span), sauceWord) > 0 })
		if at < 0 {
			continue
		}
		title := name
		for _, span := range spans[at+1 : min(len(spans), at+1+sauceTitleWords)] {
			if !t.titles(span, others) {
				break
			}
			title += " " + span
		}
		return title
	}
	return name
}

func (t *Tables) titles(span string, others []string) bool {
	word := strings.ToLower(span)
	if stopWords[word] || plentyWord.MatchString(word) || len([]rune(word)) < prefixLeast || figurePattern.MatchString(word) {
		return false
	}
	if _, measure := knownUnit(word); measure || oneMeasure.MatchString(word) || len(t.ReadSizes([]string{word}).Rows) > 0 {
		return false
	}
	if mods, _ := t.FindModifiers([]string{word}); len(mods) > 0 {
		return false
	}
	return !spanLike(word, rivalsOf(nil, others))
}
