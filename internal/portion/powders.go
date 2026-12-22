package portion

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
)

const (
	formDry      = "dry"
	formDrink    = "drink"
	dryDrinkMost = 50.0
	dryWaterMost = 15.0
)

var (
	//go:embed data/powders.tsv
	powdersData string
)

var (
	vesselStems = []string{"стакан", "чашк", "чашеч", "кружк", "бутыл"}
	scoopStems  = []string{"мерн", "скуп"}
)

type PowderRow struct {
	NameRU  string
	Group   Group
	Form    string
	Spoon   float64
	Serving float64
	Per100  Nutrients
	Source  string
	phrases [][]string
}

func (t *Tables) readPowders(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		row := PowderRow{NameRU: r["name_ru"], Group: Group(r["group"]), Form: r["form"], Source: r["source"], Per100: Nutrients{}, phrases: r.phrases()}
		if _, ok := t.byGroup[row.Group]; !ok {
			return fmt.Errorf("%s: неизвестная группа %q", row.NameRU, row.Group)
		}
		if row.Form != formDry && row.Form != formDrink {
			return fmt.Errorf("%s: вид %q", row.NameRU, row.Form)
		}
		if strings.TrimSpace(r["spoon_g"]) != "" {
			if row.Spoon, err = r.number("spoon_g"); err != nil {
				return fmt.Errorf("%s: %w", row.NameRU, err)
			}
		}
		if row.Serving, err = r.number("serving_g"); err != nil {
			return fmt.Errorf("%s: %w", row.NameRU, err)
		}
		for _, key := range []string{Kcal, Protein, Fat, Carbs, Fiber, waterKey} {
			if strings.TrimSpace(r[key]) == "" {
				continue
			}
			if row.Per100[key], err = r.number(key); err != nil {
				return fmt.Errorf("%s: %w", row.NameRU, err)
			}
		}
		t.Powders = append(t.Powders, row)
	}
	return nil
}

func alike(word string, list []string) bool {
	return slices.ContainsFunc(list, func(other string) bool { return closeness(word, other) > 0 })
}

func namedBy(tokens, phrase []string) bool {
	if len(phrase) == 0 {
		return false
	}
	for _, p := range phrase {
		if !alike(p, tokens) {
			return false
		}
	}
	for _, w := range tokens {
		if !adjective(w) && !alike(w, phrase) {
			return false
		}
	}
	return true
}

func (t *Tables) powderOf(name, brand string) (PowderRow, bool) {
	tokens := t.nameTokens(name, words(brand))
	var best PowderRow
	width := 0
	for _, row := range t.Powders {
		for _, phrase := range row.phrases {
			if len(phrase) > width && namedBy(tokens, phrase) {
				best, width = row, len(phrase)
			}
		}
	}
	return best, width > 0
}

func startsAny(tokens, stems []string) bool {
	return slices.ContainsFunc(tokens, func(token string) bool {
		return slices.ContainsFunc(stems, func(s string) bool { return strings.HasPrefix(token, s) })
	})
}

func spoonOf(tokens []string) (Unit, bool) {
	unit := unitAmong(tokens)
	return unit, unit == UnitTeaspoon || unit == UnitDessertSpoon || unit == UnitTablespoon
}

func (t *Tables) formOf(line Line, amount Amount) (row PowderRow, dry, poured bool) {
	row, known := t.powderOf(line.Name, line.Brand)
	if !known {
		return row, false, false
	}
	said := words(spokenSpoons(strings.ToLower(line.Amount)))
	liquid := amount.ML > 0 || amount.Unit == UnitGlass || amount.Unit == UnitCup || startsAny(said, vesselStems) || startsAny(words(line.Name), vesselStems)
	grams := max(line.Grams, amount.Grams)
	_, spooned := spoonOf(said)
	measuredDry := spooned || startsAny(said, scoopStems) || grams > 0 && grams <= dryDrinkMost
	dry = !liquid && (row.Form == formDry || measuredDry)
	return row, dry, !dry
}

func dryFood(f Food) bool {
	water, known := f.Per100[waterKey]
	return known && water <= dryWaterMost
}

func (r reading) sameForm(last Nutrients) bool {
	if !r.dry && !r.drunk {
		return true
	}
	return withinShare(last[Kcal], r.powder.Per100[Kcal], sameEnergyShare) == r.dry
}

func (e *Estimator) dryGrams(r reading, count float64) (float64, Evidence, string, bool) {
	said := words(spokenSpoons(strings.ToLower(r.line.Amount)))
	mult := r.scale * r.share
	evidence := EvidenceUsual
	if count > 0 {
		evidence = EvidenceCount
	}
	if unit, spooned := spoonOf(said); spooned && !startsAny(said, scoopStems) {
		spoon, ok := e.Tables.MeasureML(unit)
		table, okTable := e.Tables.MeasureML(UnitTablespoon)
		if !ok || !okTable || r.powder.Spoon == 0 {
			return 0, "", "", false
		}
		each := r.powder.Spoon * spoon / table
		return countOrOne(count) * each * mult, evidence, fmt.Sprintf("%s ложк. по %s г", number(countOrOne(count)*r.share), number(each*r.scale)), true
	}
	if count > 0 {
		return count * r.powder.Serving * mult, evidence, countBasis(count*r.share, r.powder.Serving*r.scale, r.amount.Sizing.Found, "мерная порция"), true
	}
	if r.known {
		return 0, "", "", false
	}
	return r.powder.Serving * mult, evidence, fmt.Sprintf("обычная порция порошка, %s г", number(r.powder.Serving*mult)), true
}

func powderOrigin(row PowderRow) string { return originBase + row.NameRU }
