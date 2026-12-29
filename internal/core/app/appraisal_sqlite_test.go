package app

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func appraisedItem(name, amount string, grams float64) models.MealItem {
	return models.MealItem{Name: name, Amount: amount, Appraisal: &models.Appraisal{
		Grams: grams, Low: grams - 30, High: grams + 40, Kcal: 100, Protein: 5, Fat: 4, Carbs: 11, Fiber: 2, Why: "тарелка",
	}}
}

func openedEstimate(t *testing.T, a *App, record string) models.OpenEstimate {
	t.Helper()
	open, found, err := a.OpenEstimate(context.Background(), testChatID, record)
	if err != nil || !found {
		t.Fatalf("the estimate %q: %v %v", record, found, err)
	}
	return open
}

func TestAnAppraisedMealIsRecordedAsAppraised(t *testing.T) {
	a, _, tasks := formsApp(t)
	drink := appraisedItem("Компот", "кружка", 300)
	drink.Cafe, drink.Appraisal.Weighed, drink.Appraisal.Source = true, true, "https://drink.example"
	toldMeal(t, a, models.MealReport{Token: "1", Items: []models.MealItem{appraisedItem("Гречка", "тарелка", 230), drink}})

	var kept tasksclient.Meal
	tasks.only(t, tasksclient.RecordMeal, &kept)
	porridge := kept.Items[0]
	if porridge.Grams != 230 || porridge.Nutrients["kcal"] != 230 || porridge.Nutrients["protein"] != 12 || porridge.Nutrients["iron"] <= 0 || !porridge.Estimated || porridge.Basis != "тарелка" {
		t.Errorf("the porridge: %+v", porridge)
	}
	if got := kept.Items[1]; got.Estimated || got.Basis != "300 г, вес из твоих слов; тарелка; источник: https://drink.example" {
		t.Errorf("the drink: %+v", got)
	}

	open := openedEstimate(t, a, "")
	line := open.Lines[0]
	if line.Grams != 230 || line.Low != 200 || line.High != 270 || line.Weighed || !line.Appraised || line.Kcal != 230 || line.Said != "тарелка" || line.Cafe || line.Known != nil {
		t.Errorf("the line of the porridge: %+v", line)
	}
	for key, want := range map[string]float64{"kcal": 100, "protein": 5, "fat": 4, "carbs": 11, "fiber": 2} {
		if line.Per100[key] != want {
			t.Errorf("%s per 100 g is %v, want %v", key, line.Per100[key], want)
		}
	}
	if len(line.Per100) != 5 || !open.Lines[1].Weighed || !open.Lines[1].Cafe {
		t.Errorf("the lines: %+v", open.Lines)
	}
}

func TestADraftKnowsHowADishWasMeasuredBefore(t *testing.T) {
	a, _, _ := formsApp(t)
	ctx := context.Background()
	noon := yesterdayNoon(t, a)
	toldMeal(t, a, models.MealReport{Token: "1", At: &noon, Items: []models.MealItem{appraisedItem("Гречка", "тарелка", 230), {Name: "борщ", Amount: "порция"}}})
	lunch := openedEstimate(t, a, "")
	later := noon.Add(time.Hour)
	toldMeal(t, a, models.MealReport{Token: "2", At: &later, Items: []models.MealItem{{Name: "компот", Amount: "300 мл"}}})

	report := models.MealReport{Token: "3", Items: []models.MealItem{
		{Name: " гречка ", Amount: "немного", Brand: "Uvelka", Flags: []string{"пп"}, Cafe: true, Label: models.ProductLabel{Pack: 400, Source: "https://uvelka.example"}},
		{Name: "борщ"}, {Name: "компот"}, {Name: "гречка с котлетой"},
	}}
	draft, err := a.DraftMeal(ctx, testChatID, models.FormOpening{Meal: &report})
	if err != nil || len(draft.Lines) != 4 {
		t.Fatalf("%+v %v", draft, err)
	}
	porridge := draft.Lines[0]
	if porridge.Name != "гречка" || porridge.Said != "немного" || porridge.Brand != "Uvelka" || !porridge.Cafe || porridge.Label.Pack != 400 || len(porridge.Flags) != 1 || porridge.Grams != 0 || porridge.Kcal != 0 {
		t.Errorf("the line only repeats what was told: %+v", porridge)
	}
	recorded := *appraisedItem("Гречка", "тарелка", 230).Appraisal
	if got := porridge.Known; got == nil || got.Date != lunch.Date || got.Said != "тарелка" || got.Grams != 230 || got.Kcal != 230 || got.Weighed || got.Judged || got.Appraisal == nil || !reflect.DeepEqual(*got.Appraisal, recorded) {
		t.Errorf("the appraised porridge is known as %+v", got)
	}
	if got := draft.Lines[1].Known; got != nil {
		t.Errorf("a guess from the tables became knowledge: %+v", got)
	}
	if got := draft.Lines[2].Known; got != nil {
		t.Errorf("a composition from the tables became knowledge: %+v", got)
	}

	if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Meal: lunch.Number, Verdict: forms.VerdictRight}); err != nil {
		t.Fatal(err)
	}
	draft, err = a.DraftMeal(ctx, testChatID, models.FormOpening{Meal: &report})
	if err != nil || draft.Lines[0].Known == nil || !draft.Lines[0].Known.Judged {
		t.Errorf("a confirmed row: %+v %v", draft.Lines[0].Known, err)
	}
	rewriting := models.MealReport{Token: "4", Record: lunch.Record, Items: []models.MealItem{{Name: "гречка"}}}
	draft, err = a.DraftMeal(ctx, testChatID, models.FormOpening{Meal: &rewriting})
	if err != nil || draft.Lines[0].Known != nil {
		t.Errorf("the record that is rewritten tells about itself: %+v %v", draft.Lines[0].Known, err)
	}
}

func TestAnEstimateIsOpenedByItsRecordHoweverOld(t *testing.T) {
	a, _, _ := formsApp(t)
	ctx := context.Background()
	noon := yesterdayNoon(t, a)
	toldMeal(t, a, models.MealReport{Token: "1", At: &noon, Items: []models.MealItem{appraisedItem("Гречка", "тарелка", 230)}})
	older := openedEstimate(t, a, "")
	toldMeal(t, a, models.MealReport{Token: "2", Items: []models.MealItem{appraisedItem("Гречка", "миска", 260), {Name: "борщ"}}})
	if err := a.DB.Model(&models.MealEstimate{}).Where("record = ?", older.Record).Update("updated_at", time.Now().UTC().AddDate(0, 0, -9)).Error; err != nil {
		t.Fatal(err)
	}

	newer := openedEstimate(t, a, "")
	if newer.Record == older.Record {
		t.Fatal("the last touched estimate is the old one")
	}
	if got := newer.Lines[0].Known; got == nil || got.Grams != 230 || got.Date != older.Date || got.Said != "тарелка" {
		t.Errorf("the porridge of the newer record is known as %+v", got)
	}
	if newer.Lines[1].Known != nil {
		t.Errorf("a record knows its own dish: %+v", newer.Lines[1].Known)
	}
	if again := openedEstimate(t, a, older.Record); again.Record != older.Record || len(again.Lines) != 1 || again.Lines[0].Grams != 230 || again.Lines[0].Known != nil {
		t.Errorf("the old record by its id: %+v", again)
	}
	if _, found, err := a.OpenEstimate(ctx, testChatID, "00000000-0000-4000-8000-000000000000"); err != nil || found {
		t.Errorf("an estimate nobody made: %v %v", found, err)
	}
}

func TestARevisionReplacesRowsRemovesThemAndTakesAVerdict(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	toldMeal(t, a, models.MealReport{Token: "1", Items: []models.MealItem{
		appraisedItem("Гречка", "тарелка", 230), {Name: "борщ", Amount: "порция"}, {Name: "компот", Amount: "стакан"},
	}})
	before := openedEstimate(t, a, "")

	half := appraisedItem("Гречка", "", 115).Appraisal
	revised, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Verdict: forms.VerdictRight, Items: []models.MealReviseItem{
		{Name: "компот", Remove: true}, {Name: "гречка", Amount: "половина", Appraisal: half}, {Name: "борщ", Grams: 200},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(revised.Rows) != 2 || revised.Before.Kcal != before.Kcal || revised.After.Kcal >= revised.Before.Kcal {
		t.Errorf("the revision: %+v", revised)
	}
	open := openedEstimate(t, a, "")
	if got := open.Lines[0]; got.Name != "Гречка" || got.Grams != 115 || got.Kcal != 115 || got.Said != "половина" || got.Weighed {
		t.Errorf("the new appraisal of the porridge: %+v", got)
	}
	if got := open.Lines[1]; got.Grams != 200 || !got.Weighed {
		t.Errorf("the soup with named grams: %+v", got)
	}
	if len(open.Verdicts) != 3 {
		t.Fatalf("the history: %+v", open.Verdicts)
	}
	if got := open.Verdicts[0]; got.Verdict != "reread" || got.Item != "Гречка" || math.Abs(got.Before-got.After-115) > 0.5 {
		t.Errorf("the step of the new appraisal: %+v", got)
	}
	if open.Verdicts[1].Verdict != "item" || open.Verdicts[2].Verdict != forms.VerdictRight || !open.Closed || math.Abs(storedKcal(t, tasks)-open.Kcal) > 1 {
		t.Errorf("after the verdict: %+v", open)
	}

	if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Items: []models.MealReviseItem{{Name: "гречка", Amount: "порция"}}}); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("words without an appraisal were accepted: %v", err)
	}
	weighed := appraisedItem("Гречка", "", 140).Appraisal
	weighed.Weighed = true
	if _, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Items: []models.MealReviseItem{{Name: "гречка", Appraisal: weighed}}}); err != nil {
		t.Fatal(err)
	}
	if got := openedEstimate(t, a, "").Lines[0]; got.Grams != 140 || !got.Weighed || got.Said != "половина" {
		t.Errorf("an appraised row alone: %+v", got)
	}
}
