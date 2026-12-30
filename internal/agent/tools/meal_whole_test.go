package tools

import (
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

func TestHisCaloriesKeepTheWholePieceInMind(t *testing.T) {
	edited := func(before models.Appraisal, grams float64) models.Appraisal {
		rows := []foodRow{{judged: true, before: &before, item: models.MealItem{
			Name: "вафля", Appraisal: &models.Appraisal{Grams: grams, Kcal: 500, Named: []string{portion.Kcal}},
		}}}
		Scope{}.attribute(rows)
		return *rows[0].item.Appraisal
	}
	first := edited(models.Appraisal{Grams: 51, Kcal: 500, WeightFrom: weightPack}, 20)
	if first.WeightFrom != weightByKcal || first.WholeOne != 51 {
		t.Errorf("%+v", first)
	}
	if again := edited(first, 16); again.WholeOne != 51 {
		t.Errorf("the second figure forgets the piece: %+v", again)
	}
	if guessed := edited(models.Appraisal{Grams: 51, Kcal: 500, WeightFrom: weightUsual}, 20); guessed.WholeOne != 0 {
		t.Errorf("no page told the weight: %+v", guessed)
	}
}
