package tools

import (
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func usualCup(weighed bool) *kitchen {
	k := dinner()
	k.known = map[string]models.KnownDish{"капучино": {Date: "2026-12-12", Grams: 250, Kcal: 100, Weighed: weighed,
		Appraisal: &models.Appraisal{Grams: 250, Kcal: 40, Protein: 2, Fat: 2, Carbs: 3, Weighed: weighed, Why: "стакан кофейни"}}}
	return k
}

func TestAFamiliarDrinkAddedByAnEditCountsTheSameAsBefore(t *testing.T) {
	k, n := usualCup(false), &nutritionist{}
	if _, err := do(t, mealDesk(t, k, n, nil), "edit_meal", `{"add":[{"name":"капучино"}]}`); err != nil {
		t.Fatal(err)
	}
	cup := k.last().Items[2].Appraisal
	if len(n.sheets) != 0 || cup.Grams != 250 || cup.Kcal != 40 || cup.FoodFrom != "прежняя запись 12.12 (сб)" {
		t.Errorf("appraised %d times, %+v", len(n.sheets), cup)
	}
}

func TestALitreFigureWithoutAUnitKeepsTheUsualComposition(t *testing.T) {
	k, n := usualCup(false), &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked, s.Said = "капучино 0.3", "капучино 0.3" })
	if _, err := do(t, desk, "log_meal", `{"items":[{"name":"капучино","amount":"0.3"}]}`); err != nil {
		t.Fatal(err)
	}
	cup := k.last().Items[0].Appraisal
	if cup.Kcal != 40 || cup.Grams < 295 || cup.Grams > 310 {
		t.Errorf("appraised %d times, %+v", len(n.sheets), cup)
	}
}

func TestAWeightHeNamedOnceIsNotTodaysButTheCompositionIs(t *testing.T) {
	k, n := usualCup(true), &nutritionist{}
	if _, err := do(t, mealDesk(t, k, n, nil), "log_meal", `{"items":[{"name":"капучино"}]}`); err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 1 || n.sheets[0].Rows[0].Recipe == nil || n.sheets[0].Rows[0].Recipe.Kcal != 40 || n.sheets[0].Rows[0].Told.Grams != 0 {
		t.Errorf("%+v", n.sheets)
	}
}
