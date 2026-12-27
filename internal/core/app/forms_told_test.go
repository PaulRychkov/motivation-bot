package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func portionsOf(names ...string) []models.MealItem {
	out := make([]models.MealItem, 0, len(names))
	for _, name := range names {
		out = append(out, models.MealItem{Name: name, Amount: "порция"})
	}
	return out
}

func toldMeal(t *testing.T, a *App, in models.MealReport) models.FormCard {
	t.Helper()
	card, err := a.OpenForm(context.Background(), testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, Meal: &in})
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func yesterdayNoon(t *testing.T, a *App) time.Time {
	t.Helper()
	p, err := a.ProfileByChatID(context.Background(), testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc := a.location(p)
	day := time.Now().In(loc).AddDate(0, 0, -1)
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, loc)
}

func recordCount(tasks *fakeTasks) int {
	tasks.mu.Lock()
	defer tasks.mu.Unlock()
	return len(tasks.records)
}

func TestTheTitleOfACorrectedMealFollowsItsItems(t *testing.T) {
	records := map[uuid.UUID]string{}
	tell := func(a *App, tasks *fakeTasks, run uuid.UUID, in models.MealReport) tasksclient.Meal {
		t.Helper()
		in.Record = records[run]
		if _, err := a.OpenForm(context.Background(), testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, RunID: &run, Meal: &in}); err != nil {
			t.Fatal(err)
		}
		var m tasksclient.Meal
		records[run] = tasks.only(t, tasksclient.RecordMeal, &m).ID
		return m
	}
	generated, _, generatedTasks := formsApp(t)
	run := uuid.New()
	if m := tell(generated, generatedTasks, run, models.MealReport{Token: "a", Items: portionsOf("плов", "чай чёрный")}); m.Title != "плов, чай чёрный" {
		t.Fatalf("the first title %q", m.Title)
	}
	if m := tell(generated, generatedTasks, run, models.MealReport{Token: "b", Items: portionsOf("плов узбекский", "чай чёрный", "салат овощной")}); m.Title != "плов узбекский, чай чёрный, салат овощной" {
		t.Errorf("the generated title stayed stale: %q", m.Title)
	}

	typed, _, typedTasks := formsApp(t)
	again := uuid.New()
	tell(typed, typedTasks, again, models.MealReport{Token: "a", Title: "Обед у друзей", Items: portionsOf("плов", "чай чёрный")})
	if m := tell(typed, typedTasks, again, models.MealReport{Token: "b", Items: portionsOf("плов узбекский", "чай чёрный")}); m.Title != "Обед у друзей" {
		t.Errorf("a title that was typed changed to %q", m.Title)
	}
	if m := tell(typed, typedTasks, again, models.MealReport{Token: "c", Title: "Ужин", Items: portionsOf("плов", "чай чёрный")}); m.Title != "Ужин" {
		t.Errorf("a new typed title was not taken: %q", m.Title)
	}
}

func TestAReviseThatTheCallerAbandonedStillFinishes(t *testing.T) {
	a, _, tasks := formsApp(t)
	openLunch(t, a, "abandoned")
	before := storedKcal(t, tasks)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	revision, err := a.ReviseMeal(ctx, testChatID, models.MealRevise{Verdict: forms.VerdictLower})
	if err != nil {
		t.Fatalf("a revision of a caller that gave up: %v", err)
	}
	if after := storedKcal(t, tasks); after >= before || revision.After.Kcal >= revision.Before.Kcal {
		t.Errorf("the revision was not applied: %.1f kcal before, %.1f after, card %+v", before, after, revision)
	}
}

func TestAFormRowIsLockedWhileItIsRead(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=localhost user=nobody dbname=nothing sslmode=disable"}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	var rows []models.Form
	locked := formQuery(lockingRows(db), testChatID, forms.KindMeal, "meal:x").Find(&rows).Statement.SQL.String()
	if !strings.Contains(locked, "FOR UPDATE") || !strings.Contains(locked, "subject") {
		t.Errorf("the row is read without a lock: %s", locked)
	}
	if plain := formQuery(db, testChatID, forms.KindMeal, "meal:x").Find(&rows).Statement.SQL.String(); strings.Contains(plain, "FOR UPDATE") {
		t.Errorf("a plain read locks: %s", plain)
	}
}
