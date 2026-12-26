package app

import (
	"context"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestARowRemembersItsWordsAndItsMark(t *testing.T) {
	a, _, _ := formsApp(t)
	ctx := context.Background()
	openLunch(t, a, "mark")
	label := models.ProductLabel{Title: "Pie", Pack: 90, Source: "https://pie.example"}
	revised, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Items: []models.MealReviseItem{{
		Name: "Бабушкин пирог", Brand: "Babushka", Label: label, Per100: map[string]float64{"kcal": 350, "protein": 5, "fat": 15, "carbs": 48},
		Appraisal: &models.Appraisal{Grams: 90, Kcal: 350, Protein: 5, Fat: 15, Carbs: 48},
	}}})
	if err != nil || revised.Answer == "" {
		t.Fatalf("%v %+v", err, revised)
	}
	open, _, err := a.OpenEstimate(ctx, testChatID, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := open.Lines[1]; got.Brand != "Babushka" || got.Said != "кусок" || got.Grams != 90 || got.Kcal != 315 || got.Label != label {
		t.Errorf("the pie: %+v", got)
	}
	if got := open.Lines[0]; got.Brand != "" || got.Said != "порция" {
		t.Errorf("the buckwheat: %+v", got)
	}
	if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Verdict: forms.VerdictRight}); err != nil {
		t.Fatal(err)
	}
}
