package portion

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
)

const (
	dishMatchLeast = 0.6
	dishMatchSure  = 0.8
	unitPortion    = "portion"
	unitCupServed  = "cup"
)

var (
	//go:embed data/canteen.tsv
	canteenData string
	//go:embed data/cafe.tsv
	cafeData string
	//go:embed data/ordinary.txt
	ordinaryData string
)

type DishRow struct {
	NameRU    string
	NameEN    string
	Group     Group
	Unit      string
	Low       float64
	Mid       float64
	High      float64
	Per100    Nutrients
	Documents float64
	Canteen   bool
	Source    string
	phrases   [][]string
}

func (r DishRow) portion() PortionRow {
	context := contextHome
	if r.Canteen {
		context = contextCanteen
	}
	return PortionRow{NameRU: r.NameRU, Group: r.Group, Dish: true, Low: r.Low, Mid: r.Mid, High: r.High, Context: context, Source: r.Source, phrases: r.phrases}
}

func (r DishRow) Served() bool { return r.Unit == unitPortion || r.Unit == unitCupServed }

func (r DishRow) Single() bool { return r.Unit == string(UnitPiece) || r.Unit == string(UnitSlice) }

func (t *Tables) readDishes(text string, canteen bool) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		row := DishRow{NameRU: r["name_ru"], NameEN: r["name_en"], Group: Group(r["group"]), Unit: r["unit"], Canteen: canteen, Source: r["source"], Per100: Nutrients{}, phrases: r.phrases()}
		if row.Unit == "" {
			row.Unit = unitPortion
		}
		if _, ok := t.byGroup[row.Group]; !ok {
			return fmt.Errorf("%s: неизвестная группа %q", row.NameRU, row.Group)
		}
		for name, into := range map[string]*float64{"grams_low": &row.Low, "grams_mid": &row.Mid, "grams_high": &row.High, "documents": &row.Documents} {
			if *into, err = r.number(name); err != nil {
				return fmt.Errorf("%s: %w", row.NameRU, err)
			}
		}
		if !(row.Low > 0 && row.Low <= row.Mid && row.Mid <= row.High) {
			return fmt.Errorf("%s: порции %v %v %v", row.NameRU, row.Low, row.Mid, row.High)
		}
		for _, key := range []string{Kcal, Protein, Fat, Carbs, Fiber, AddedSugar} {
			if strings.TrimSpace(r[key]) == "" {
				continue
			}
			v, err := r.number(key)
			if err != nil {
				return fmt.Errorf("%s: %w", row.NameRU, err)
			}
			row.Per100[key] = v
		}
		t.Dishes = append(t.Dishes, row)
	}
	return nil
}

func dishUnitFits(row DishRow, u Unit) bool {
	switch u {
	case UnitPortion:
		return row.Served()
	case UnitPack:
		return row.Unit == string(UnitPack)
	case UnitPiece, UnitSlice, UnitRing:
		return row.Unit == string(UnitPiece) || row.Unit == string(UnitSlice)
	}
	return false
}

func (t *Tables) FindDish(query []string, group Group, fits func(DishRow) bool) (DishRow, float64) {
	var best DishRow
	bestScore, bestRank := 0.0, 0.0
	for _, r := range t.Dishes {
		if fits != nil && !fits(r) || !carried(r.Group, group) {
			continue
		}
		score := nameScore(query, r.phrases)
		if score < dishMatchLeast {
			continue
		}
		if !t.akin(r.Group, group) && (len(query) < 2 || score < foodSure) {
			score *= foreignGroup
		}
		rank := score
		switch {
		case r.Group == group:
			rank += sameGroupBonus
		case group != OtherFood:
			rank -= otherGroupCut
		}
		if rank > bestRank {
			best, bestScore, bestRank = r, score, rank
		}
	}
	return best, bestScore
}

func (t *Tables) Reference(name string) (DishRow, bool) {
	query := contentWords(servedAt.ReplaceAllString(name, " "))
	var best DishRow
	sure := 0.0
	for _, r := range t.Dishes {
		for _, phrase := range r.phrases {
			if score := min(coverage(query, phrase), coverage(phrase, query)); score > sure {
				best, sure = r, score
			}
		}
	}
	return best, sure >= dishMatchSure && best.Per100[Kcal] > 0
}

func (t *Tables) Generic(word string) bool {
	found := words(word)
	if len(found) == 0 {
		return true
	}
	for _, w := range found {
		if !t.vocabulary.has(w) {
			return false
		}
	}
	return true
}

func (t *Tables) Unknown(name string) []string {
	name, _ = t.halved(name)
	return slices.DeleteFunc(contentWords(name), func(w string) bool {
		return len([]rune(w)) < stemLeast || strings.ContainsAny(w, "0123456789") || adjective(w) || t.vocabulary.has(w)
	})
}

type vocabulary map[string][]string

func (v vocabulary) has(word string) bool {
	for _, known := range v[stemKey(word)] {
		if word == known || latin(word) && closeness(word, known) > 0 || inflected(word, known) {
			return true
		}
	}
	return false
}

func (v vocabulary) misspelt(word string) bool {
	written := []rune(word)
	if len(written) < typoLeast {
		return false
	}
	for _, words := range v {
		for _, known := range words {
			if k := []rune(known); len(k) >= typoLeast && k[0] == written[0] && slipped(written, k) {
				return true
			}
		}
	}
	return false
}

func slipped(a, b []rune) bool {
	head, tail := 0, 0
	for head < min(len(a), len(b)) && a[head] == b[head] {
		head++
	}
	for tail < min(len(a), len(b))-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	return max(len(a), len(b))-head-tail <= oneSlip
}

const (
	typoLeast    = 6
	oneSlip      = 1
	shortWord    = 6
	endingShared = 2
)

var wordEndings = strings.Fields("а я о е ы и у ю й ь ой ей ью ом ем ам ям ах ях ов ев ами ями ый ий ая яя ое ее ые ие ого его ому ему ым им ых их ую юю ими ыми " +
	"ек ок ка ки ку ке ко кой ком ков кам ками ках ец ца цы цу це цом цем цов цев цам цами цах ень ня ни ню не ней нем нями нях")

func inflected(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	common := 0
	for common < min(len(ra), len(rb)) && ra[common] == rb[common] {
		common++
	}
	ending := func(tail []rune) bool { return len(tail) == 0 || slices.Contains(wordEndings, string(tail)) }
	least := stemLeast
	if max(len(ra), len(rb)) > shortWord {
		least++
	}
	for cut := common; cut >= max(least, common-endingShared); cut-- {
		if ending(ra[cut:]) && ending(rb[cut:]) {
			return true
		}
	}
	return false
}

func stemKey(word string) string {
	r := []rune(word)
	return string(r[:min(len(r), stemLeast)])
}

func (v vocabulary) add(phrases [][]string) {
	for _, phrase := range phrases {
		for _, w := range phrase {
			v[stemKey(w)] = append(v[stemKey(w)], w)
		}
	}
}

func (t *Tables) readVocabulary() {
	t.vocabulary = vocabulary{}
	t.vocabulary.add([][]string{words(ordinaryData)})
	for _, r := range t.Dishes {
		t.vocabulary.add(r.phrases)
	}
	for _, r := range t.words.Portions {
		t.vocabulary.add(r.phrases)
	}
	for _, r := range t.words.Pieces {
		t.vocabulary.add(r.phrases)
	}
	for _, r := range t.words.Sizes {
		t.vocabulary.add(r.Phrases)
	}
	for _, r := range t.words.Modifiers {
		t.vocabulary.add(r.Phrases)
	}
	for _, r := range t.Densities {
		t.vocabulary.add(r.phrases)
	}
	for _, r := range t.Powders {
		t.vocabulary.add(r.phrases)
	}
	for _, g := range t.Groups {
		t.vocabulary.add([][]string{contentWords(g.Title)})
	}
}
