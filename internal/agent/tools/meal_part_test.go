package tools

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func plate() *kitchen {
	k := &kitchen{}
	k.open = &models.OpenEstimate{Record: keptRecord, Number: keptRecord[:8], Date: "2026-12-14", Title: "Обед", Lines: linesOf([]models.MealItem{
		{Name: "гречка отварная с мясом", Amount: "порция", Appraisal: &models.Appraisal{Grams: 300, Low: 250, High: 380, Kcal: 120, Protein: 11, Fat: 3, Carbs: 14, Why: "порция столовой"}},
	})}
	return k
}

func TestARowIsNotSplitToChangeOneOfItsParts(t *testing.T) {
	k, n := plate(), &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "мяса там было пара кусочков" })
	_, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"name":"гречка отварная"}],"add":[{"name":"мясо отварное","amount":"пара кусочков"}]}`)
	if err == nil || !strings.Contains(err.Error(), "part") || len(k.reports) != 0 || len(n.sheets) != 0 {
		t.Errorf("%v, saved %d", err, len(k.reports))
	}
}

func TestAPartOfARowIsGivenToTheAppraiserWithTheWholeDish(t *testing.T) {
	k, n := plate(), &nutritionist{}
	n.give = func(row appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 240, Kcal: 110, Protein: 7, Fat: 3, Carbs: 17}}
	}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "мяса там было пара кусочков" })
	out, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"part":"мясо","amount":"пара кусочков","direction":"less"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	row := n.sheets[0].Rows[0]
	if row.Part == nil || row.Part.Name != "мясо" || row.Part.Dish.Grams != 300 || row.Part.Dish.Kcal != 120 || row.Want != appraise.Lower || row.Part.Grams != 0 {
		t.Errorf("%+v", row.Part)
	}
	if saved := k.last().Items[0]; saved.Name != "гречка отварная с мясом" || saved.Amount != "порция; мясо: пара кусочков" {
		t.Errorf("%+v", saved)
	}
	contains(t, out, "Было 360 ккал, стало 264 ккал")
}

func TestLessFoodIsNeverWrittenAsMoreCalories(t *testing.T) {
	k, n := plate(), &nutritionist{}
	n.give = func(appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 330, Kcal: 130, Protein: 8, Fat: 4, Carbs: 16}}
	}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "мяса там было пара кусочков" })
	for _, args := range []string{
		`{"changes":[{"row":1,"amount":"пара кусочков","direction":"less"}]}`,
		`{"direction":"less"}`,
	} {
		if _, err := do(t, desk, "edit_meal", args); err == nil || !strings.Contains(err.Error(), "не записано") || len(k.reports) != 0 {
			t.Errorf("%s: %v, saved %d", args, err, len(k.reports))
		}
	}
}

func TestAPackEatenWithoutItsBrothIsLeftToBeWeighedAgain(t *testing.T) {
	for _, c := range []struct {
		amount  string
		partial bool
	}{{"всю пачку, бульон не допил", true}, {"140 г", false}} {
		row, err := Scope{Asked: c.amount}.newRow(foodArgs{Name: "лапша", Amount: c.amount, Grams: 140, From: "этикетка на фото"})
		if err != nil {
			t.Fatal(err)
		}
		if row.told.Partial != c.partial || row.told.Weight() != 140 {
			t.Errorf("%s: partial=%t weight=%.0f", c.amount, row.told.Partial, row.told.Weight())
		}
	}
}
