package portion

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

const gramsStep = 10.0

var countedBasis = regexp.MustCompile(`^(\d+(?:,\d+)?) (?:шт|уп\.) по \d`)

var (
	ErrNoMeasure = errors.New("нечем измерить")
	ErrNoCount   = errors.New("в like нужно ровно одно из двух: pieces (сколько штук) или times (во сколько раз от всей позиции)")
)

type Position struct {
	Name  string
	Grams float64
	Basis string
}

type Comparison struct {
	Name   string
	Pieces float64
	Times  float64
	Volume bool
}

type Compared struct {
	Grams float64
	Words string
}

func (p Position) piece() float64 {
	found := countedBasis.FindStringSubmatch(p.Basis)
	if found == nil {
		return p.Grams
	}
	count, ok := parseNumber(found[1])
	if !ok || count <= 0 {
		return p.Grams
	}
	return p.Grams / count
}

func (p Position) Settled() bool {
	if strings.Contains(p.Basis, originLabel) || strings.Contains(p.Basis, originByContents) {
		return true
	}
	_, after, found := strings.Cut(p.Basis, originBase)
	dish, _, _ := strings.Cut(after, ";")
	return found && Mentioned(p.Name, dish)
}

func Mentioned(name, text string) bool {
	return coverage(contentWords(text), contentWords(name)) >= sameStem
}

func kindWords(text string) []string {
	all := contentWords(text)
	tables, err := loadTables()
	if err != nil {
		return all
	}
	sizes := tables.SizeNames(text)
	kept := slices.DeleteFunc(slices.Clone(all), func(word string) bool { return slices.Contains(sizes, word) })
	if len(kept) == 0 {
		return all
	}
	return kept
}

func SameProduct(was, now, brand string) bool {
	ownOf := func(name string) []string {
		return slices.DeleteFunc(kindWords(name), func(word string) bool { return mentions(word, brand) })
	}
	before, after := ownOf(was), ownOf(now)
	if len(before) == 0 || len(after) == 0 {
		return len(before) == len(after)
	}
	return coverage(before, after) > itemMatchMoreThan
}

func Named(names []string, query string) (int, bool) {
	wanted, kind := contentWords(query), kindWords(query)
	best, bestScore := -1, 0.0
	for i, name := range names {
		phrase := contentWords(name)
		named := coverage(kindWords(name), kind)
		if named <= itemMatchMoreThan {
			continue
		}
		if score := named + ownShare*coverage(wanted, phrase); score > bestScore {
			best, bestScore = i, score
		}
	}
	return best, best >= 0
}

func (t *Tables) OnePiece(name string) (float64, bool) {
	estimator := &Estimator{Tables: t}
	r, item := estimator.read(Line{Name: name, Amount: "1"}, nil, nil)
	if grams, _, ok := estimator.pieceGrams(&item, r); ok {
		return grams, true
	}
	if r.portions {
		return r.portion.Mid, true
	}
	return 0, false
}

func (t *Tables) density(name string) (float64, bool) {
	found := t.Density([]string{name}, OtherFood, StateUnknown, KindSolid)
	return found.GramsPerML, found.Origin == originTable && found.GramsPerML > 0
}

func (t *Tables) Compare(meal []Position, target int, like Comparison) (Compared, error) {
	if (like.Pieces > 0) == (like.Times > 0) {
		return Compared{}, ErrNoCount
	}
	names := make([]string, len(meal))
	for i, p := range meal {
		names[i] = p.Name
	}
	multiple := like.Pieces
	if like.Times > 0 {
		multiple = like.Times
	}
	var measure float64
	var reference, what string
	if found, ok := Named(names, like.Name); ok {
		reference = meal[found].Name
		if like.Pieces > 0 {
			measure = meal[found].piece()
			what = fmt.Sprintf("%s × %s по %s г", number(multiple), reference, number(measure))
		} else {
			measure = meal[found].Grams
			what = fmt.Sprintf("%s × вся позиция «%s», %s г", number(math.Round(multiple*100)/100), reference, number(measure))
		}
	} else {
		grams, known := t.OnePiece(like.Name)
		if !known {
			return Compared{}, fmt.Errorf("%w: сколько весит «%s», неизвестно — в этой еде его нет и в таблицах порций тоже", ErrNoMeasure, like.Name)
		}
		reference, measure = like.Name, grams
		what = fmt.Sprintf("%s × %s по %s г из таблиц порций", number(math.Round(multiple*100)/100), reference, number(measure))
	}
	out := Compared{Grams: multiple * measure, Words: what}
	if like.Volume && !strings.EqualFold(reference, meal[target].Name) {
		own, knownOwn := t.density(meal[target].Name)
		other, knownOther := t.density(reference)
		if knownOwn && knownOther {
			out.Grams = out.Grams / other * own
			out.Words += ", по объёму с учётом плотности"
		} else {
			out.Words += ", по весу: плотности для сравнения объёма нет"
		}
	}
	out.Grams = math.Round(out.Grams*gramsStep) / gramsStep
	return out, nil
}
