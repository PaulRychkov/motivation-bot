package app

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestADraftSeesTheOtherMealsOfItsDay(t *testing.T) {
	a, _, _ := formsApp(t)
	ctx, run := context.Background(), uuid.New()
	first := models.MealReport{Token: "1", WholeDay: true, Items: portionsOf("плов", "чай чёрный")}
	if _, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, RunID: &run, Meal: &first}); err != nil {
		t.Fatal(err)
	}
	noon := yesterdayNoon(t, a)
	toldMeal(t, a, models.MealReport{Token: "2", At: &noon, Items: portionsOf("борщ")})

	added := models.MealReport{Token: "3", WholeDay: true, Items: portionsOf("яблоко")}
	draft, err := a.DraftMeal(ctx, testChatID, models.FormOpening{Meal: &added})
	if err != nil {
		t.Fatal(err)
	}
	if len(draft.Lines) != 1 || len(draft.Beside) != 1 || len(draft.Beside[0].Lines) != 2 || draft.Beside[0].Lines[0].Name != "плов" || draft.Beside[0].Number == "" {
		t.Errorf("the draft: %+v", draft)
	}

	again := models.MealReport{Token: "4", Record: draft.Beside[0].Record, WholeDay: true, Items: portionsOf("плов узбекский", "чай чёрный")}
	draft, err = a.DraftMeal(ctx, testChatID, models.FormOpening{RunID: &run, Meal: &again})
	if err != nil || len(draft.Beside) != 0 {
		t.Errorf("the meal that will be rewritten lies beside itself: %+v %v", draft, err)
	}

	toldMeal(t, a, added)
	open, found, err := a.OpenEstimate(ctx, testChatID, "")
	if err != nil || !found || len(open.Beside) != 1 || len(open.Beside[0].Lines) != 2 {
		t.Errorf("the open estimate: %+v %v %v", open, found, err)
	}
}

func TestAMealWithoutRowsIsDeletedAndCanBeReturned(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	kept := toldMeal(t, a, models.MealReport{Token: "1", WholeDay: true, Items: portionsOf("борщ")})
	card := openLunch(t, a, "twice")
	if kept.ID == card.ID || recordCount(tasks) != 2 {
		t.Fatalf("%d records", recordCount(tasks))
	}
	gone, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Items: []models.MealReviseItem{{Name: "Гречка", Remove: true}, {Name: "Бабушкин пирог", Remove: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if !gone.Deleted || gone.After.Kcal != 0 || gone.Before.Kcal <= 0 || len(gone.Beside) != 1 || recordCount(tasks) != 1 {
		t.Errorf("%d records left, %+v", recordCount(tasks), gone)
	}
	if open, found, err := a.OpenEstimate(ctx, testChatID, ""); err != nil || !found || open.Record == gone.Record {
		t.Errorf("the deleted meal is still open: %+v %v %v", open, found, err)
	}
	act(t, a, card.ID, "back")
	if recordCount(tasks) != 2 {
		t.Errorf("the meal did not come back, %d records", recordCount(tasks))
	}
}
