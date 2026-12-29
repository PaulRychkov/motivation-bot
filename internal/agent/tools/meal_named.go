package tools

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	clashNote    = "Не сходится в строке «%s»: он назвал %s, но %s. Записано так, как он назвал: скажи ему об этом, чисел не меняй."
	moreThanFood = "белков, жиров и углеводов выходит %.0f г, а вся порция %.0f г"
	moreThanKcal = "белки, жиры и углеводы дают уже %.0f ккал, а в порции %.0f"
	moreThanFat  = "в порции %.0f г не бывает %.0f ккал"
	massSlack    = 1.02
	energySlack  = 1.15
	energyGap    = 10.0
	fatKcal      = 9.02
)

var namedNutrients = []portion.StatedNutrient{
	{Key: portion.Protein, Word: "белка"},
	{Key: portion.Fat, Word: "жиров"},
	{Key: portion.Carbs, Word: "углеводов"},
}

func (s Scope) named(a foodArgs) map[string]float64 {
	out := map[string]float64{}
	for key, figure := range map[string]float64{portion.Kcal: a.Kcal, portion.Protein: a.Protein, portion.Fat: a.Fat, portion.Carbs: a.Carbs} {
		if figure > 0 && s.heard(figure) {
			out[key] = figure
		}
	}
	return out
}

func nutrientsOf(exact map[string]float64) []portion.StatedNutrient {
	var out []portion.StatedNutrient
	for _, n := range namedNutrients {
		if n.Grams = exact[n.Key]; n.Grams > 0 {
			out = append(out, n)
		}
	}
	return out
}

func figureOf(a *models.Appraisal, key string) *float64 {
	switch key {
	case portion.Protein:
		return &a.Protein
	case portion.Fat:
		return &a.Fat
	case portion.Carbs:
		return &a.Carbs
	}
	return &a.Kcal
}

func (r *foodRow) carry(l models.MealLine) {
	if l.Item == nil || l.Item.Appraisal == nil {
		return
	}
	before := *l.Item.Appraisal
	for _, key := range before.Named {
		if _, again := r.exact[key]; again {
			continue
		}
		if r.exact == nil {
			r.exact = map[string]float64{}
		}
		r.exact[key] = *figureOf(&before, key) * before.Grams / 100
	}
}

func (r *foodRow) fixedKcal() bool {
	return r.item.Appraisal.Weighed || slices.Contains(r.item.Appraisal.Named, portion.Kcal)
}

func keepNamed(rows []foodRow) []string {
	var notes []string
	for i := range rows {
		r := &rows[i]
		if len(r.exact) == 0 || r.item.Appraisal == nil || r.item.Appraisal.Grams <= 0 {
			continue
		}
		a := *r.item.Appraisal
		per100 := 100 / a.Grams
		if kcal, named := r.exact[portion.Kcal]; named && len(r.exact) == 1 && a.Kcal > 0 {
			a = energised(a, kcal*per100)
		}
		for key, figure := range r.exact {
			*figureOf(&a, key) = figure * per100
		}
		a.Named = slices.Sorted(maps.Keys(r.exact))
		r.item.Appraisal = &a
		if wrong := clashes(a); len(wrong) > 0 {
			notes = append(notes, fmt.Sprintf(clashNote, r.item.Name, toldFigures(r.exact), strings.Join(wrong, "; ")))
		}
	}
	return notes
}

func clashes(a models.Appraisal) []string {
	var out []string
	grams, total := (a.Protein+a.Fat+a.Carbs+a.Alcohol)*a.Grams/100, a.Kcal*a.Grams/100
	if grams > a.Grams*massSlack {
		out = append(out, fmt.Sprintf(moreThanFood, grams, a.Grams))
	}
	if macros := (4*a.Protein + 9*a.Fat + 4*a.Carbs + 7*a.Alcohol) * a.Grams / 100; macros > total*energySlack+energyGap {
		out = append(out, fmt.Sprintf(moreThanKcal, macros, total))
	}
	if total > a.Grams*fatKcal {
		out = append(out, fmt.Sprintf(moreThanFat, a.Grams, total))
	}
	return out
}

func toldFigures(exact map[string]float64) string {
	var out []string
	for _, n := range nutrientsOf(exact) {
		out = append(out, fmt.Sprintf("%.0f г %s", n.Grams, n.Word))
	}
	if kcal, named := exact[portion.Kcal]; named {
		out = append(out, fmt.Sprintf("%.0f ккал", kcal))
	}
	return strings.Join(out, " и ")
}

func outsidePhysics(a models.Appraisal) bool {
	return len(a.Named) > 0 && len(appraise.Impossible(a)) > 0
}
