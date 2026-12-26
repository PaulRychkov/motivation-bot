package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func recordedBefore() []models.DayMeal {
	return []models.DayMeal{{Record: "3c51ab20-0000-4000-8000-000000000000", Number: "3c51ab20", Title: "Еда за день", Lines: []models.MealLine{
		{Name: "овсянка", Grams: 250, Kcal: 230, Protein: 8, Fat: 5, Carbs: 38}, {Name: "куриный суп", Grams: 300, Kcal: 150, Protein: 12, Fat: 6, Carbs: 11},
	}}}
}

func TestTheRestOfTheDayIsCheckedAndTold(t *testing.T) {
	core := &draftCore{beside: recordedBefore()}
	var saw models.MealDraft
	tool := checkedTool(t, core, func(_ context.Context, draft models.MealDraft) (models.FoodCheck, error) {
		saw = draft
		return models.FoodCheck{}, nil
	})
	out, err := logMeal(t, tool, proteinMeal)
	if err != nil || core.opened != 1 {
		t.Fatalf("%v, opened %d", err, core.opened)
	}
	if len(saw.Beside) != 1 || len(saw.Beside[0].Lines) != 2 || saw.Date != "2026-12-14" {
		t.Errorf("the check does not see the day: %+v", saw)
	}
	contains(t, out, "Запись #3c51ab20", "куриный суп", "Весь день, все записи вместе: 550 ккал")
}

func TestAMealWithEveryRowRemovedIsReportedAsDeleted(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/open") {
			_ = json.NewEncoder(w).Encode(map[string]any{"found": false})
			return
		}
		_ = json.NewEncoder(w).Encode(models.MealRevision{Record: recordedID, Number: recordedID[:8], Deleted: true, Answer: "0 ккал", Card: "Запись удалена.", Beside: recordedBefore()})
	}))
	t.Cleanup(core.Close)
	tasks := httptest.NewServer(&recordedDay{items: []map[string]any{recordedItem("овсянка", 250, 230, ""), recordedItem("куриный суп", 300, 150, "")}})
	t.Cleanup(tasks.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(core.URL), Tasks: tasks.URL, ChatID: 7, Desk: &Desk{}, Now: time.Now}.addMeal(tool)
	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"meal":"`+recordedID[:8]+`","items":[{"name":"овсянка","remove":true},{"name":"куриный суп","remove":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "удалена целиком", "овсянка; куриный суп", "Весь день, все записи вместе: 380 ккал")
}

func TestMealsOfOneDay(t *testing.T) {
	_, s := wellnessTools(t, map[string]string{"GET /api/v1/records/meal": `[
		{"id":"3c51ab20-0000-4000-8000-000000000000","date":"2026-12-13","at":"2026-12-13T07:00:00Z","data":{"title":"Еда за день","items":[{"name":"овсянка","grams":250,"basis":"обычная порция","nutrients":{"kcal":230,"protein":8}},{"name":"суп","grams":300,"nutrients":{"kcal":150}}]}},
		{"id":"7d20e4c1-0000-4000-8000-000000000000","date":"2026-12-13","data":{"items":[{"name":"яблоко","grams":180,"nutrients":{"kcal":94}}]}},
		{"id":"11112222-0000-4000-8000-000000000000","date":"2026-12-12","data":{"title":"Плов","items":[{"name":"плов","grams":300,"nutrients":{"kcal":600}}]}}]`})
	out := used(t, s, "meals_of_day", `{"date":"вчера"}`)
	contains(t, out, "Еда за 2026-12-13, записей: 2.", "12:00 Запись #3c51ab20 «Еда за день»", "овсянка: 250 г, 230 ккал", "Запись #7d20e4c1 «яблоко»", "Весь день: 474 ккал")
	if strings.Contains(out, "плов") {
		t.Errorf("another day got in:\n%s", out)
	}
	contains(t, used(t, s, "meals_of_day", `{}`), "За 2026-12-14 еда не записана. Рядом еда есть за: 2026-12-12, 2026-12-13.")
}

func TestTheRestOfTheDayIsCounted(t *testing.T) {
	if got := leftText(2770, 2701); !strings.Contains(got, "уже набраны") {
		t.Errorf("при остатке 69 ккал: %s", got)
	}
	if got := leftText(2770, 1970); !strings.Contains(got, "осталось 800 ккал") || !strings.Contains(got, "200 г углеводов") || !strings.Contains(got, "89 г жира") {
		t.Errorf("при остатке 800 ккал: %s", got)
	}
	if got := goalText(2000, 960, true); !strings.Contains(got, "48 % цели") || strings.Contains(got, "осталось") {
		t.Errorf("за прошедший день: %s", got)
	}
}
