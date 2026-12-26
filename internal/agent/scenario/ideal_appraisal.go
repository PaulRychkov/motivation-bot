package scenario

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	idealLower  = 0.85
	idealHigher = 1.15
)

var (
	sheetRow    = regexp.MustCompile(`(?m)^(\d+)\. (.+?)(?: — «(.*)»)?$`)
	sheetBefore = regexp.MustCompile(`было: (\d+) г, (\d+) ккал`)
)

var idealFoods = map[string][4]float64{"греч": {110, 4, 1, 21}, "груд": {165, 31, 3.6, 0}, "огур": {15, 0.7, 0.1, 3}}

func idealComposition(name string, usual portion.Nutrients) [4]float64 {
	for _, word := range strings.Fields(strings.ToLower(name)) {
		for stem, per100 := range idealFoods {
			if strings.HasPrefix(word, stem) {
				return per100
			}
		}
	}
	return [4]float64{usual[portion.Kcal], usual[portion.Protein], usual[portion.Fat], usual[portion.Carbs]}
}

func idealShift(text string) float64 {
	switch {
	case strings.Contains(text, "должно стать меньше"):
		return idealLower
	case strings.Contains(text, "должно стать больше"):
		return idealHigher
	}
	return 1
}

func idealAppraisal(matter string) string {
	_, rows, _ := strings.Cut(matter, "## Строки\n")
	rows, whole, _ := strings.Cut(rows, "\nВся запись (")
	tables, err := portion.DefaultTables()
	if err != nil {
		return err.Error()
	}
	estimator := portion.Estimator{Tables: tables}
	found := sheetRow.FindAllStringSubmatchIndex(rows, -1)
	items := make([]map[string]any, 0, len(found))
	for i, at := range found {
		end := len(rows)
		if i+1 < len(found) {
			end = found[i+1][0]
		}
		row, said := rows[at[0]:end], ""
		if at[6] >= 0 {
			said = rows[at[6]:at[7]]
		}
		item := estimator.One(portion.Line{Name: rows[at[4]:at[5]], Amount: said}, nil)
		usual := idealComposition(item.Name, item.Per100)
		grams, kcal100 := item.Grams.Mid, usual[0]
		if was := sheetBefore.FindStringSubmatch(row); was != nil {
			before, _ := strconv.ParseFloat(was[1], 64)
			kcal, _ := strconv.ParseFloat(was[2], 64)
			grams, kcal100 = before*idealShift(row)*idealShift(whole), kcal/before*100
		}
		k := kcal100 / max(usual[0], 1)
		items = append(items, map[string]any{
			"n": i + 1, "grams": grams, "low": grams * idealLower, "high": grams * idealHigher, "kcal100": kcal100, "kcal": grams * kcal100 / 100,
			"protein100": usual[1] * k, "fat100": usual[2] * k, "carbs100": usual[3] * k,
			"why": "обычная порция",
		})
	}
	raw, err := json.Marshal(map[string]any{"items": items})
	if err != nil {
		return err.Error()
	}
	return string(raw)
}
