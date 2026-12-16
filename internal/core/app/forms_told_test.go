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

var longMealList = []string{"борщ", "гуляш", "рис", "компот", "хлеб"}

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

func TestAListToldAgainOnlyCorrectsTheMealItBelongsTo(t *testing.T) {
	probe, _, _ := formsApp(t)
	noon := yesterdayNoon(t, probe)
	later, evening := noon.Add(90*time.Minute), noon.Add(5*time.Hour)
	for name, c := range map[string]struct {
		first, second models.MealReport
		records       int
	}{
		"the same lunch told again": {
			models.MealReport{Token: "1", Kind: "lunch", At: &noon, Items: portionsOf(longMealList...)},
			models.MealReport{Token: "2", Kind: "lunch", At: &later, Items: portionsOf(longMealList...)}, 1},
		"the kind is not told the second time": {
			models.MealReport{Token: "1", Kind: "lunch", At: &noon, Items: portionsOf(longMealList...)},
			models.MealReport{Token: "2", At: &later, Items: portionsOf(longMealList...)}, 1},
		"another kind of meal": {
			models.MealReport{Token: "1", Kind: "lunch", At: &noon, Items: portionsOf(longMealList...)},
			models.MealReport{Token: "2", Kind: "dinner", At: &later, Items: portionsOf(longMealList...)}, 2},
		"hours apart": {
			models.MealReport{Token: "1", At: &noon, Items: portionsOf(longMealList...)},
			models.MealReport{Token: "2", At: &evening, Items: portionsOf(longMealList...)}, 2},
		"the whole day and a single meal": {
			models.MealReport{Token: "1", WholeDay: true, Items: portionsOf(longMealList...)},
			models.MealReport{Token: "2", Items: portionsOf(longMealList...)}, 2},
		"the whole day told twice": {
			models.MealReport{Token: "1", WholeDay: true, Items: portionsOf(longMealList...)},
			models.MealReport{Token: "2", WholeDay: true, Items: portionsOf(longMealList...)}, 1},
	} {
		a, _, tasks := formsApp(t)
		toldMeal(t, a, c.first)
		toldMeal(t, a, c.second)
		if got := recordCount(tasks); got != c.records {
			t.Errorf("%s: %d records, want %d", name, got, c.records)
		}
	}
}

func TestTheTitleOfACorrectedMealFollowsItsItems(t *testing.T) {
	tell := func(a *App, tasks *fakeTasks, run uuid.UUID, in models.MealReport) tasksclient.Meal {
		t.Helper()
		if _, err := a.OpenForm(context.Background(), testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, RunID: &run, Meal: &in}); err != nil {
			t.Fatal(err)
		}
		var m tasksclient.Meal
		tasks.only(t, tasksclient.RecordMeal, &m)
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
