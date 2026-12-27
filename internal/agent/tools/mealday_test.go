package tools

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func recordedBefore() []models.DayMeal {
	return []models.DayMeal{{Record: "3c51ab20-0000-4000-8000-000000000000", Number: "3c51ab20", Title: "Еда за день", Lines: []models.MealLine{
		{Name: "овсянка", Grams: 250, Kcal: 230, Protein: 8, Fat: 5, Carbs: 38}, {Name: "куриный суп", Grams: 300, Kcal: 150, Protein: 12, Fat: 6, Carbs: 11},
	}}}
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
