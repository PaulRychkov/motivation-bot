package tools

import (
	"math"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAnImpossibleNamedFigureIsKeptAndSaidSo(t *testing.T) {
	k, n := &kitchen{}, &nutritionist{}
	k.open = &models.OpenEstimate{Record: keptRecord, Number: keptRecord[:8], Date: "2026-12-14", Title: "Перекус", Lines: linesOf([]models.MealItem{
		{Name: "вафля", Appraisal: &models.Appraisal{Grams: 30, Low: 25, High: 35, Kcal: 400, Protein: 20, Fat: 10, Carbs: 40, Why: "обычная штука"}},
	})}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "в вафле 40 белка и 150 калорий" })
	out, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"protein":40,"kcal":150}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 0 {
		t.Errorf("numbers he named need no appraiser: %+v", n.sheets)
	}
	got := k.last().Items[0].Appraisal
	if got.Grams != 30 || differs(got.Protein*got.Grams/100, 40) || differs(got.Kcal*got.Grams/100, 150) || got.Fat != 10 || got.Carbs != 40 {
		t.Errorf("not as he named it: %+v", got)
	}
	contains(t, out, "Не сходится в строке «вафля»", "40 г белка и 150 ккал", "а вся порция 30 г", "чисел не меняй")
}

func TestNamedFiguresWinOverTheAppraisalOfANewRow(t *testing.T) {
	k, n := &kitchen{}, &nutritionist{}
	n.give = func(row appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 250, Kcal: 100, Protein: 8, Fat: 4, Carbs: 8, Why: "обычная порция"}}
	}
	desk := mealDesk(t, k, n, func(s *Scope) {
		s.Asked = "омлет, в нём двадцать пять белка и 12 жиров"
	})
	out, err := do(t, desk, "log_meal", `{"items":[{"name":"омлет","protein":25,"fat":12,"carbs":30}]}`)
	if err != nil {
		t.Fatal(err)
	}
	row := n.sheets[0].Rows[0]
	if len(row.Told.Named) != 2 || row.Told.Named[0].Grams != 25 {
		t.Errorf("the appraiser is told only what he named: %+v", row.Told)
	}
	got := k.last().Items[0].Appraisal
	if differs(got.Protein*got.Grams/100, 25) || differs(got.Fat*got.Grams/100, 12) || got.Carbs != 8 || got.Kcal != 100 {
		t.Errorf("%+v", got)
	}
	if strings.Contains(out, "Не сходится") {
		t.Errorf("possible figures are not questioned:\n%s", out)
	}
}

func differs(got, want float64) bool { return math.Abs(got-want) > 0.5 }
