package run

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestOpenMatterTellsWhatWasSaidAboutTheMeal(t *testing.T) {
	loc := time.FixedZone("+05", 5*3600)
	at := time.Date(2026, 12, 15, 17, 17, 0, 0, time.UTC)
	e := models.OpenEstimate{
		Number: "7c41aa02", Date: "2026-12-15", Title: "еда за день", RecordedAt: at, RevisedAt: at.Add(4 * time.Minute),
		Kcal: 2210, Protein: 96, Fat: 70, Carbs: 250, FirstKcal: 2640,
		Verdicts: []models.EstimateVerdict{{Verdict: "lower", Before: 2640, After: 2210, At: at.Add(4 * time.Minute)}},
	}
	text := matterText(e, at.Add(10*time.Minute), loc)
	for _, want := range []string{"Еда за день, 15 декабря, запись #7c41aa02: 2210 ккал", "Сначала было 2640", "меньше в 22:21, 2640 → 2210", "revise_meal с meal=7c41aa02"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	e.Closed = true
	if matterText(e, at.Add(30*time.Minute), loc) == "" {
		t.Error("a just confirmed estimate may still be changed")
	}
	if matterText(e, at.Add(3*time.Hour), loc) != "" {
		t.Error("a confirmed estimate must leave the conversation in an hour")
	}
}

func TestOpenMatterTellsTheWholeDay(t *testing.T) {
	at := time.Date(2026, 12, 15, 17, 17, 0, 0, time.UTC)
	e := models.OpenEstimate{
		Number: "7d20e4c1", Date: "2026-12-15", Title: "яблоко", RecordedAt: at, Kcal: 94, Lines: []models.MealLine{{Name: "яблоко", Grams: 180, Kcal: 94}},
		Beside: []models.DayMeal{{Number: "3c51ab20", Title: "Еда за день", Lines: []models.MealLine{{Name: "суп", Grams: 300, Kcal: 150}}}},
	}
	text := matterText(e, at.Add(time.Minute), time.UTC)
	for _, want := range []string{"запись #7d20e4c1: 94 ккал", "Запись #3c51ab20 «Еда за день»", "суп: 300 г, 150 ккал", "Весь день, все записи вместе: 244 ккал", "только новую еду"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	e.Beside = nil
	if strings.Contains(matterText(e, at.Add(time.Minute), time.UTC), "Весь день") {
		t.Error("a day of one meal needs no second total")
	}
}
