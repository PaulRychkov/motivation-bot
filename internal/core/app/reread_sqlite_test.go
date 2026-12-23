package app

import (
	"context"
	"math"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestTheSameWordsReadAgainGiveTheSameWeight(t *testing.T) {
	a, _, _ := formsApp(t)
	ctx := context.Background()
	openLunch(t, a, "reread")
	grams := func() float64 {
		t.Helper()
		open, found, err := a.OpenEstimate(ctx, testChatID)
		if err != nil || !found {
			t.Fatalf("%v %v", found, err)
		}
		return open.Lines[0].Grams
	}
	first := grams()
	for range 3 {
		for _, item := range []models.MealReviseItem{{Name: "Гречка", Grams: 40}, {Name: "Гречка", Amount: "порция"}} {
			if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Items: []models.MealReviseItem{item}}); err != nil {
				t.Fatal(err)
			}
		}
		if got := grams(); math.Abs(got-first) > 0.5 {
			t.Fatalf("a portion was %.0f g and became %.0f g: the record taught itself", first, got)
		}
	}
}

func TestARowRemembersItsWordsAndItsMark(t *testing.T) {
	a, _, _ := formsApp(t)
	ctx := context.Background()
	openLunch(t, a, "mark")
	label := models.ProductLabel{Title: "Pie", Pack: 90, Source: "https://pie.example"}
	revised, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Items: []models.MealReviseItem{{
		Name: "Бабушкин пирог", Brand: "Babushka", Label: label, Per100: map[string]float64{"kcal": 350, "protein": 5, "fat": 15, "carbs": 48},
	}}})
	if err != nil || revised.Answer == "" {
		t.Fatalf("%v %+v", err, revised)
	}
	open, _, err := a.OpenEstimate(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	if got := open.Lines[1]; got.Brand != "Babushka" || got.Said != "кусок" || got.Kcal < got.Grams*3.4 {
		t.Errorf("the pie: %+v", got)
	}
	if got := open.Lines[0]; got.Brand != "" || got.Said != "порция" {
		t.Errorf("the buckwheat: %+v", got)
	}
	if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Verdict: forms.VerdictRight}); err != nil {
		t.Fatal(err)
	}
}
