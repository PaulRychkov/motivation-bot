package portion

import (
	_ "embed"
	"fmt"
	"math"
	"slices"
	"strings"
)

const (
	portionMatchLeast  = 0.55
	pieceMatchLeast    = 0.55
	sameGroupBonus     = 0.1
	otherGroupCut      = 0.1
	portionLeastSigma  = 0.25
	portionMostSigma   = 0.35
	intervalZ          = 1.2816
	rowDishKind        = "dish"
	rowGroupKind       = "group"
	sizeScaleKind      = "scale"
	sizeNumberKind     = "number"
	sizeSameKind       = "same"
	sizeShareKind      = "share"
	modifierLeanKind   = "lean"
	modifierRichKind   = "rich"
	pieceSpoonUnit     = "spoon"
	pieceSliceUnit     = "slice"
	phraseNoMatch      = -1
	sizeScaleLeast     = 0.1
	sizeScaleMost      = 4.0
	servingSmallest    = 0.5
	servingLargest     = 2.0
	contextDelivery    = "diet_delivery"
	contextHome        = "home"
	contextCanteen     = "canteen"
	contextRankDefault = 3
)

var (
	//go:embed data/portions.tsv
	portionsData string
	//go:embed data/pieces.tsv
	piecesData string
	//go:embed data/sizes.tsv
	sizesData string
	//go:embed data/modifiers.tsv
	modifiersData string
	//go:embed data/profiles.tsv
	profilesData string
)

var contextRank = map[string]int{contextCanteen: 0, contextHome: 1, contextDelivery: 2}

type PortionRow struct {
	NameRU  string
	Group   Group
	Dish    bool
	Low     float64
	Mid     float64
	High    float64
	Context string
	Source  string
	phrases [][]string
}

func (r PortionRow) Sigma() float64 {
	if r.Low <= 0 || r.High <= r.Low {
		return portionMostSigma
	}
	return min(portionMostSigma, max(portionLeastSigma, math.Log(r.High/r.Low)/(2*intervalZ)))
}

type PieceRow struct {
	NameRU  string
	Unit    string
	Grams   float64
	Edible  bool
	Source  string
	phrases [][]string
}

type SizeRow struct {
	Phrases [][]string
	Factor  float64
	Kind    string
	Source  string
}

type ModifierRow struct {
	Phrases     [][]string
	Kind        string
	FatFactor   float64
	SugarFactor float64
	Energy      float64
	Source      string
}

type wordTables struct {
	Portions  []PortionRow
	Pieces    []PieceRow
	Sizes     []SizeRow
	Modifiers []ModifierRow
	Profiles  map[Group]Nutrients
	Numerals  map[string]float64
}

func phrasesOf(list string) [][]string {
	var out [][]string
	for _, p := range strings.Split(list, ",") {
		if w := words(p); len(w) > 0 {
			out = append(out, w)
		}
	}
	return out
}

func (t *Tables) readWords() error {
	t.words = &wordTables{Profiles: map[Group]Nutrients{}, Numerals: map[string]float64{}}
	if err := t.readPortions(portionsData); err != nil {
		return fmt.Errorf("portions.tsv: %w", err)
	}
	if err := t.readPieces(piecesData); err != nil {
		return fmt.Errorf("pieces.tsv: %w", err)
	}
	if err := t.readSizes(sizesData); err != nil {
		return fmt.Errorf("sizes.tsv: %w", err)
	}
	if err := t.readModifiers(modifiersData); err != nil {
		return fmt.Errorf("modifiers.tsv: %w", err)
	}
	if err := t.readProfiles(profilesData); err != nil {
		return fmt.Errorf("profiles.tsv: %w", err)
	}
	return nil
}

func (t *Tables) readPortions(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		low, err1 := r.number("grams_low")
		mid, err2 := r.number("grams_mid")
		high, err3 := r.number("grams_high")
		for _, err := range []error{err1, err2, err3} {
			if err != nil {
				return fmt.Errorf("%s: %w", r["name_ru"], err)
			}
		}
		if !(low <= mid && mid <= high) || low <= 0 {
			return fmt.Errorf("%s: порции %v %v %v", r["name_ru"], low, mid, high)
		}
		group := Group(r["group"])
		if _, ok := t.byGroup[group]; !ok {
			return fmt.Errorf("%s: неизвестная группа %q", r["name_ru"], r["group"])
		}
		if r["kind"] != rowDishKind && r["kind"] != rowGroupKind {
			return fmt.Errorf("%s: вид строки %q", r["name_ru"], r["kind"])
		}
		t.words.Portions = append(t.words.Portions, PortionRow{
			NameRU: r["name_ru"], Group: group, Dish: r["kind"] == rowDishKind, Low: low, Mid: mid, High: high,
			Context: r["context"], Source: r["source"], phrases: r.phrases(),
		})
	}
	return nil
}

func (t *Tables) readPieces(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		grams, err := r.number("grams")
		if err != nil {
			return fmt.Errorf("%s: %w", r["name_ru"], err)
		}
		if grams <= 0 {
			return fmt.Errorf("%s: вес %v", r["name_ru"], grams)
		}
		t.words.Pieces = append(t.words.Pieces, PieceRow{
			NameRU: r["name_ru"], Unit: r["unit"], Grams: grams, Edible: r["basis"] == "edible part", Source: r["source"], phrases: r.phrases(),
		})
	}
	return nil
}

func (t *Tables) readSizes(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		factor, err := r.number("factor")
		if err != nil {
			return fmt.Errorf("%s: %w", r["words"], err)
		}
		if !slices.Contains([]string{sizeScaleKind, sizeNumberKind, sizeSameKind, sizeShareKind}, r["kind"]) {
			return fmt.Errorf("%s: вид %q", r["words"], r["kind"])
		}
		row := SizeRow{Phrases: phrasesOf(r["words"]), Factor: factor, Kind: r["kind"], Source: r["source"]}
		t.words.Sizes = append(t.words.Sizes, row)
		if row.Kind != sizeNumberKind {
			continue
		}
		for _, phrase := range row.Phrases {
			if len(phrase) == 1 {
				t.words.Numerals[phrase[0]] = factor
			}
		}
	}
	return nil
}

func (t *Tables) readModifiers(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		fat, err1 := r.number("fat_factor")
		sugar, err2 := r.number("sugar_factor")
		energy, err3 := r.number("energy_factor")
		for _, err := range []error{err1, err2, err3} {
			if err != nil {
				return fmt.Errorf("%s: %w", r["words"], err)
			}
		}
		if r["kind"] != modifierLeanKind && r["kind"] != modifierRichKind {
			return fmt.Errorf("%s: вид %q", r["words"], r["kind"])
		}
		t.words.Modifiers = append(t.words.Modifiers, ModifierRow{Phrases: phrasesOf(r["words"]), Kind: r["kind"], FatFactor: fat, SugarFactor: sugar, Energy: energy, Source: r["source"]})
	}
	return nil
}

func (t *Tables) readProfiles(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		group := Group(r["group"])
		if _, ok := t.byGroup[group]; !ok {
			return fmt.Errorf("неизвестная группа %q", r["group"])
		}
		n := Nutrients{}
		for key := range r {
			if key == "group" {
				continue
			}
			v, err := r.number(key)
			if err != nil {
				return fmt.Errorf("%s: %w", group, err)
			}
			n[key] = v
		}
		t.words.Profiles[group] = n
	}
	return nil
}

func (t *Tables) Profile(group Group) (Nutrients, bool) {
	n, ok := t.words.Profiles[group]
	return n.Clone(), ok
}

func findPhrase(tokens, phrase []string) int {
	for start := 0; start+len(phrase) <= len(tokens); start++ {
		if slices.Equal(tokens[start:start+len(phrase)], phrase) {
			return start
		}
	}
	for start := 0; start+len(phrase) <= len(tokens); start++ {
		ok := true
		for i, p := range phrase {
			if closeness(tokens[start+i], p) == 0 {
				ok = false
				break
			}
		}
		if ok {
			return start
		}
	}
	return phraseNoMatch
}

func (r PortionRow) rank() int {
	if v, ok := contextRank[r.Context]; ok {
		return v
	}
	return contextRankDefault
}

func (t *Tables) FindPortion(query []string, group Group) (PortionRow, float64) {
	var best PortionRow
	bestScore, bestRank := 0.0, 0.0
	for _, r := range t.words.Portions {
		if !r.Dish || !carried(r.Group, group) {
			continue
		}
		score := nameScore(query, r.phrases)
		if score < portionMatchLeast {
			continue
		}
		if !t.akin(r.Group, group) {
			score *= foreignGroup
		}
		rank := score
		switch {
		case r.Group == group:
			rank += sameGroupBonus
		case group != OtherFood:
			rank -= otherGroupCut
		}
		if rank > bestRank || (rank == bestRank && r.rank() < best.rank()) {
			best, bestScore, bestRank = r, score, rank
		}
	}
	return best, bestScore
}

func (t *Tables) GroupPortion(group Group) (PortionRow, bool) {
	var best PortionRow
	found := false
	for _, r := range t.words.Portions {
		if r.Dish || r.Group != group {
			continue
		}
		if !found || r.rank() < best.rank() {
			best, found = r, true
		}
	}
	return best, found
}

func pieceUnitFits(rowUnit string, u Unit) bool {
	switch u {
	case UnitPiece:
		return rowUnit == "piece" || rowUnit == "segment" || rowUnit == "serving"
	case UnitSlice, UnitRing:
		return rowUnit == string(u) || rowUnit == pieceSliceUnit || rowUnit == "piece"
	case UnitLeaf:
		return rowUnit == string(u) || rowUnit == pieceSliceUnit
	case UnitClove, UnitSprig:
		return rowUnit == string(u)
	case UnitTeaspoon, UnitDessertSpoon, UnitTablespoon:
		return rowUnit == pieceSpoonUnit
	case UnitPack:
		return rowUnit == "pack" || rowUnit == "cup" || rowUnit == "bar"
	}
	return false
}

func (t *Tables) FindPiece(query []string, u Unit) (PieceRow, float64) {
	var best PieceRow
	bestScore := 0.0
	for _, r := range t.words.Pieces {
		if !pieceUnitFits(r.Unit, u) {
			continue
		}
		if score := nameScore(query, r.phrases); score >= pieceMatchLeast && (score > bestScore || score == bestScore && r.Unit == string(u) && best.Unit != r.Unit) {
			best, bestScore = r, score
		}
	}
	return best, bestScore
}

type Sizing struct {
	Scale  float64
	Share  float64
	Count  float64
	Same   bool
	Found  []string
	Remain []string
	Rows   []SizeRow
}

func (t *Tables) ReadSizes(tokens []string) Sizing {
	out := Sizing{Scale: 1, Share: whole}
	used := make([]bool, len(tokens))
	type hit struct {
		row   SizeRow
		start int
		width int
		exact bool
	}
	var hits []hit
	for _, row := range t.words.Sizes {
		for _, ph := range row.Phrases {
			if start := findPhrase(tokens, ph); start != phraseNoMatch {
				hits = append(hits, hit{row, start, len(ph), slices.Equal(tokens[start:start+len(ph)], ph)})
			}
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		if a.width != b.width {
			return b.width - a.width
		}
		if a.exact != b.exact && a.exact {
			return -1
		}
		if a.exact != b.exact {
			return 1
		}
		return 0
	})
	for _, h := range hits {
		clash := false
		for k := h.start; k < h.start+h.width; k++ {
			if used[k] {
				clash = true
			}
		}
		if clash {
			continue
		}
		for k := h.start; k < h.start+h.width; k++ {
			used[k] = true
		}
		out.Found = append(out.Found, strings.Join(tokens[h.start:h.start+h.width], " "))
		out.Rows = append(out.Rows, h.row)
		switch h.row.Kind {
		case sizeScaleKind:
			out.Scale *= h.row.Factor
		case sizeShareKind:
			out.Share *= h.row.Factor
		case sizeNumberKind:
			if out.Count == 0 {
				out.Count = h.row.Factor
			}
		case sizeSameKind:
			out.Same = true
		}
	}
	out.Scale = min(sizeScaleMost, max(sizeScaleLeast, out.Scale))
	for i, tok := range tokens {
		if !used[i] {
			out.Remain = append(out.Remain, tok)
		}
	}
	return out
}

func (t *Tables) FindModifiers(tokens []string) ([]ModifierRow, []string) {
	var out []ModifierRow
	used := make([]bool, len(tokens))
	for _, row := range t.words.Modifiers {
		for _, ph := range row.Phrases {
			if start := findPhrase(tokens, ph); start != phraseNoMatch {
				out = append(out, row)
				for k := start; k < start+len(ph); k++ {
					used[k] = true
				}
				break
			}
		}
	}
	var rest []string
	for i, tok := range tokens {
		if !used[i] {
			rest = append(rest, tok)
		}
	}
	return out, rest
}
