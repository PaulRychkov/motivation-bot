package app

import (
	"context"
	"math"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func openLunch(t *testing.T, a *App, token string) models.FormCard {
	t.Helper()
	card, err := a.OpenForm(context.Background(), testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{
		Token: token,
		Items: []models.MealItem{
			{Name: "Гречка", Amount: "порция"},
			{Name: "Бабушкин пирог", Amount: "кусок", Per100: map[string]float64{"kcal": 300, "protein": 6, "fat": 12, "carbs": 40}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func storedKcal(t *testing.T, tasks *fakeTasks) float64 {
	t.Helper()
	var m tasksclient.Meal
	tasks.only(t, tasksclient.RecordMeal, &m)
	total := 0.0
	for _, it := range m.Items {
		total += it.Nutrients["kcal"]
	}
	return total
}

func factorCount(t *testing.T, a *App) int64 {
	t.Helper()
	var n int64
	if err := a.DB.Model(&models.FoodFactor{}).Where("chat_id = ?", testChatID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMealIsRevisedByWordsAndByButtons(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	card := openLunch(t, a, "first")
	if card.Answer == "" || card.Status != models.FormDone {
		t.Fatalf("the recorded card has no answer or no verdict buttons: %+v", card)
	}
	open, found, err := a.OpenEstimate(ctx, testChatID)
	if err != nil || !found {
		t.Fatalf("the open estimate: %v %v", found, err)
	}
	if open.Kcal <= 0 || open.FirstKcal != open.Kcal || len(open.Verdicts) != 0 || open.Closed || open.Number == "" {
		t.Fatalf("the estimate right after the record: %+v", open)
	}
	if math.Abs(storedKcal(t, tasks)-open.Kcal) > 1 {
		t.Errorf("the saved meal has %.1f kcal, the estimate %.1f", storedKcal(t, tasks), open.Kcal)
	}

	lower, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Verdict: forms.VerdictLower})
	if err != nil {
		t.Fatal(err)
	}
	if lower.Answer == "" || lower.After.Kcal > lower.Before.Kcal*0.92 || lower.Number != open.Number {
		t.Errorf("lower gave %+v", lower)
	}
	if math.Abs(storedKcal(t, tasks)-lower.After.Kcal) > 1 {
		t.Errorf("the revision was not saved: %.1f against %.1f", storedKcal(t, tasks), lower.After.Kcal)
	}

	act(t, a, card.ID, forms.VerdictHigher)
	open, _, err = a.OpenEstimate(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(open.Verdicts) != 2 || open.Verdicts[0].Verdict != forms.VerdictLower || open.Verdicts[1].Verdict != forms.VerdictHigher || open.Kcal <= lower.After.Kcal {
		t.Errorf("after the button the estimate is %+v", open)
	}

	target := math.Round(open.Kcal * 0.9)
	total, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{TotalKcal: target})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(total.After.Kcal-target) > 1 || math.Abs(storedKcal(t, tasks)-target) > 1 {
		t.Errorf("the stated total %.0f gave %.1f and saved %.1f", target, total.After.Kcal, storedKcal(t, tasks))
	}

	if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Verdict: forms.VerdictRight}); err != nil {
		t.Fatal(err)
	}
	open, _, err = a.OpenEstimate(ctx, testChatID)
	if err != nil || !open.Closed || len(open.Verdicts) != 4 {
		t.Errorf("after the right verdict: %+v %v", open, err)
	}
	if factorCount(t, a) == 0 {
		t.Error("a revised meal taught nothing")
	}
	if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Meal: "zzzz"}); err == nil {
		t.Error("a meal that does not exist was revised")
	}
}

func TestSameCallIsRecordedOnce(t *testing.T) {
	a, _, tasks := formsApp(t)
	first := openLunch(t, a, "same-call")
	second := openLunch(t, a, "same-call")
	if first.ID != second.ID || second.Answer != first.Answer {
		t.Errorf("a repeated call made another card: %+v and %+v", first, second)
	}
	tasks.only(t, tasksclient.RecordMeal, &tasksclient.Meal{})
	var rows int64
	if err := a.DB.Model(&models.MealEstimate{}).Where("chat_id = ?", testChatID).Count(&rows).Error; err != nil || rows != 1 {
		t.Errorf("%d estimates after a repeated call: %v", rows, err)
	}
	openLunch(t, a, "another-call")
	if err := a.DB.Model(&models.MealEstimate{}).Where("chat_id = ?", testChatID).Count(&rows).Error; err != nil || rows != 2 {
		t.Errorf("%d estimates after a different call: %v", rows, err)
	}
}

func TestDeletedMealTakesItsEvidenceBack(t *testing.T) {
	a, _, _ := formsApp(t)
	ctx := context.Background()
	card := openLunch(t, a, "to-delete")
	for _, verdict := range []string{forms.VerdictLower, forms.VerdictRight} {
		if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Verdict: verdict}); err != nil {
			t.Fatal(err)
		}
	}
	if factorCount(t, a) == 0 {
		t.Fatal("the revisions taught nothing")
	}
	if gone := act(t, a, card.ID, "edit", "del"); gone.Status != models.FormCancelled {
		t.Fatalf("the meal is still there: %+v", gone)
	}
	if n := factorCount(t, a); n != 0 {
		t.Errorf("%d factors outlived the meal that taught them", n)
	}
	if _, found, err := a.OpenEstimate(ctx, testChatID); err != nil || found {
		t.Errorf("a deleted meal is still open for revision: %v %v", found, err)
	}
}
