package portion

import (
	"fmt"
	"math"
	"strings"
)

const (
	FoodGuess     = "оценка"
	pageTolerance = 0.25
	unfoundRemark = "Страницу с составом не нашёл, калории прикинул сам: %s."
	offPageRemark = "«%s»: на странице продукта %s ккал на 100 г, я взял %s."
)

func (i Item) unfound() bool {
	return i.Appraised() && i.Told.Brand != "" && !i.Told.Label.Known() && i.Told.Appraisal.FoodFrom == FoodGuess
}

func (i Item) pageKcal() (float64, bool) {
	if !i.Appraised() || !i.Told.Label.Known() || i.Told.Per100[Kcal] <= 0 {
		return 0, false
	}
	page := i.Told.Per100[Kcal]
	return page, math.Abs(i.Per100[Kcal]-page) > pageTolerance*page
}

func Remarks(items []Item) []string {
	var guessed, out []string
	for _, it := range items {
		if it.unfound() {
			guessed = append(guessed, it.Name)
			continue
		}
		if page, off := it.pageKcal(); off {
			out = append(out, fmt.Sprintf(offPageRemark, it.Name, number(math.Round(page)), number(math.Round(it.Per100[Kcal]))))
		}
	}
	if len(guessed) > 0 {
		out = append(out, fmt.Sprintf(unfoundRemark, strings.Join(guessed, ", ")))
	}
	return out
}
