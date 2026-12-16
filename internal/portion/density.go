package portion

import (
	"fmt"
	"sort"
	"strings"
)

const (
	densityMatchLeast  = 0.55
	densityAcceptLeast = 0.5
	stateEqualBonus    = 0.1
	stateConflictCut   = 0.3
	groupEqualBonus    = 0.1
	groupDifferentCut  = 0.1
	kindNearFit        = 0.85
	kindFarFit         = 0.5
	tableDensitySigma  = 0.10
	nearKindExtraSigma = 0.10
	groupDensitySigma  = 0.25
	anyDensitySigma    = 0.40
	unitMatchLeast     = 0.6
)

type DensityRow struct {
	NameRU     string
	NameEN     string
	Group      Group
	State      State
	Kind       DensityKind
	GramsPerML float64
	Source     string
	phrases    [][]string
}

type Density struct {
	GramsPerML float64
	LogSigma   float64
	Row        *DensityRow
	Origin     string
}

const (
	originTable = "table"
	originGroup = "group"
	originKind  = "kind"
)

func (t *Tables) readDensities(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		v, err := r.number("g_per_ml")
		if err != nil {
			return err
		}
		kind := DensityKind(r["kind"])
		if kind != KindBulk && kind != KindSolid && kind != KindLiquid {
			return fmt.Errorf("%s: неизвестный вид плотности %q", r["name_en"], r["kind"])
		}
		if _, ok := t.byGroup[Group(r["group"])]; !ok {
			return fmt.Errorf("%s: неизвестная группа %q", r["name_en"], r["group"])
		}
		t.Densities = append(t.Densities, DensityRow{
			NameRU: r["name_ru"], NameEN: r["name_en"], Group: Group(r["group"]), State: ParseState(r["state"]), Kind: kind,
			GramsPerML: v, Source: r["source"], phrases: r.phrases(),
		})
	}
	return nil
}

func kindFit(want, have DensityKind) float64 {
	switch {
	case want == have:
		return 1
	case want == KindBulk && have == KindLiquid, want == KindLiquid && have == KindBulk:
		return kindNearFit
	}
	return kindFarFit
}

func (t *Tables) Density(names []string, group Group, state State, want DensityKind) Density {
	query := contentWords(strings.Join(names, " "))
	var best *DensityRow
	bestScore := 0.0
	for i := range t.Densities {
		row := &t.Densities[i]
		score := nameScore(query, row.phrases)
		if score < densityMatchLeast {
			continue
		}
		switch {
		case row.State == state && state != StateUnknown:
			score += stateEqualBonus
		case !row.State.Compatible(state):
			score -= stateConflictCut
		}
		if row.Group == group {
			score += groupEqualBonus
		} else if group != OtherFood {
			score -= groupDifferentCut
		}
		score *= kindFit(want, row.Kind)
		if score > bestScore {
			best, bestScore = row, score
		}
	}
	if best != nil && bestScore >= densityAcceptLeast {
		sigma := tableDensitySigma
		if best.Kind != want {
			sigma += nearKindExtraSigma
		}
		return Density{GramsPerML: best.GramsPerML, LogSigma: sigma, Row: best, Origin: originTable}
	}
	if v, ok := t.medianDensity(func(r DensityRow) bool { return r.Group == group && r.Kind == want }); ok {
		return Density{GramsPerML: v, LogSigma: groupDensitySigma, Origin: originGroup}
	}
	v, _ := t.medianDensity(func(r DensityRow) bool { return r.Kind == want })
	return Density{GramsPerML: v, LogSigma: anyDensitySigma, Origin: originKind}
}

func (t *Tables) medianDensity(keep func(DensityRow) bool) (float64, bool) {
	var values []float64
	for _, r := range t.Densities {
		if keep(r) {
			values = append(values, r.GramsPerML)
		}
	}
	if len(values) == 0 {
		return 0, false
	}
	sort.Float64s(values)
	mid := len(values) / 2
	if len(values)%2 == 1 {
		return values[mid], true
	}
	return (values[mid-1] + values[mid]) / 2, true
}

type Unit string

const (
	UnitPiece        Unit = "piece"
	UnitSlice        Unit = "slice"
	UnitTeaspoon     Unit = "tsp"
	UnitDessertSpoon Unit = "dessert_spoon"
	UnitTablespoon   Unit = "tbsp"
	UnitGlass        Unit = "glass"
	UnitCup          Unit = "cup"
	UnitPack         Unit = "pack"
	UnitPortion      Unit = "portion"
)

var unitAliases = map[string]Unit{
	"шт": UnitPiece, "штука": UnitPiece, "штуки": UnitPiece, "штук": UnitPiece, "piece": UnitPiece, "pieces": UnitPiece, "pcs": UnitPiece, "pc": UnitPiece,
	"item": UnitPiece, "items": UnitPiece, "кусок": UnitPiece, "куска": UnitPiece, "кусочек": UnitPiece, "кусочка": UnitPiece, "": UnitPiece,
	"кольцо": UnitSlice, "кольца": UnitSlice, "колечко": UnitSlice, "колечка": UnitSlice, "колец": UnitSlice,
	"ломтик": UnitSlice, "ломтика": UnitSlice, "ломтиков": UnitSlice, "slice": UnitSlice, "slices": UnitSlice, "долька": UnitSlice, "дольки": UnitSlice,
	"ч. л.": UnitTeaspoon, "ч.л.": UnitTeaspoon, "чайная ложка": UnitTeaspoon, "tsp": UnitTeaspoon, "teaspoon": UnitTeaspoon, "teaspoons": UnitTeaspoon,
	"дес. л.": UnitDessertSpoon, "десертных": UnitDessertSpoon, "десертная": UnitDessertSpoon, "десертные": UnitDessertSpoon, "десертная ложка": UnitDessertSpoon, "dessert_spoon": UnitDessertSpoon,
	"ст. л.": UnitTablespoon, "ст.л.": UnitTablespoon, "столовая ложка": UnitTablespoon, "tbsp": UnitTablespoon, "tablespoon": UnitTablespoon, "tablespoons": UnitTablespoon,
	"ложка": UnitTablespoon, "ложки": UnitTablespoon, "ложек": UnitTablespoon, "ложку": UnitTablespoon,
	"чайных": UnitTeaspoon, "стаканов": UnitGlass, "чашек": UnitCup, "кусков": UnitPiece, "кусочков": UnitPiece,
	"стакан": UnitGlass, "стакана": UnitGlass, "glass": UnitGlass, "чашка": UnitCup, "чашки": UnitCup, "cup": UnitCup, "cups": UnitCup,
	"упаковка": UnitPack, "пачка": UnitPack, "pack": UnitPack, "package": UnitPack, "банка": UnitPack,
	"порция": UnitPortion, "portion": UnitPortion, "serving": UnitPortion,
}

func knownUnit(word string) (Unit, bool) {
	if word == "" {
		return UnitPiece, false
	}
	if u, ok := unitAliases[word]; ok {
		return u, true
	}
	return UnitPack, containerWord.MatchString(word)
}

func ParseUnit(text string) Unit {
	if u, ok := knownUnit(strings.ToLower(strings.TrimSpace(text))); ok {
		return u
	}
	return UnitPiece
}

func (u Unit) Volumetric() bool {
	switch u {
	case UnitTeaspoon, UnitDessertSpoon, UnitTablespoon, UnitGlass, UnitCup:
		return true
	}
	return false
}

type UnitRow struct {
	NameRU     string
	NameEN     string
	Unit       Unit
	Amount     float64
	AmountUnit string
	Source     string
	phrases    [][]string
}

func (t *Tables) readUnits(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		v, err := r.number("amount")
		if err != nil {
			return err
		}
		if r["amount_unit"] != "g" && r["amount_unit"] != "ml" {
			return fmt.Errorf("%s: единица %q", r["name_en"], r["amount_unit"])
		}
		t.Units = append(t.Units, UnitRow{
			NameRU: r["name_ru"], NameEN: r["name_en"], Unit: Unit(r["unit"]), Amount: v, AmountUnit: r["amount_unit"], Source: r["source"], phrases: r.phrases(),
		})
	}
	return nil
}

func (t *Tables) MeasureML(u Unit) (float64, bool) {
	for _, r := range t.Units {
		if r.Unit == u && r.AmountUnit == "ml" {
			return r.Amount, true
		}
	}
	return 0, false
}

func (t *Tables) UnitGrams(names []string, u Unit) (float64, bool) {
	query := contentWords(strings.Join(names, " "))
	best, bestScore := 0.0, 0.0
	for _, r := range t.Units {
		if r.Unit != u || r.AmountUnit != "g" {
			continue
		}
		if score := nameScore(query, r.phrases); score >= unitMatchLeast && score > bestScore {
			best, bestScore = r.Amount, score
		}
	}
	return best, bestScore > 0
}

type ReferenceRow struct {
	Kind      string
	NameRU    string
	NameEN    string
	Dimension string
	TypicalMM float64
	MinMM     float64
	MaxMM     float64
	Source    string
	phrases   [][]string
}

func (r ReferenceRow) Fixed() bool { return r.MinMM == r.MaxMM }

func (t *Tables) readReferences(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		row := ReferenceRow{Kind: r["kind"], NameRU: r["name_ru"], NameEN: r["name_en"], Dimension: r["dimension"], Source: r["source"], phrases: r.phrases()}
		var errs [3]error
		row.TypicalMM, errs[0] = r.number("typical_mm")
		row.MinMM, errs[1] = r.number("min_mm")
		row.MaxMM, errs[2] = r.number("max_mm")
		for _, err := range errs {
			if err != nil {
				return err
			}
		}
		t.References = append(t.References, row)
	}
	return nil
}

func (t *Tables) ReferenceBounds(kind, what, dimension string) (ReferenceRow, bool) {
	query := contentWords(what)
	var best ReferenceRow
	found := false
	bestScore := -1.0
	for _, r := range t.References {
		if r.Kind != kind || (dimension != "" && r.Dimension != dimension) {
			continue
		}
		if score := nameScore(query, r.phrases); score > bestScore {
			best, bestScore, found = r, score, true
		}
	}
	return best, found
}
