package tools

import (
	"fmt"
	"strings"
	"testing"
)

func TestTheOverviewNamesWhatGaveTheMostOverThePeriod(t *testing.T) {
	meal := func(date, item string, kcal, sugar float64) string {
		extra := ""
		if sugar > 0 {
			extra = fmt.Sprintf(`,"added_sugar":%v`, sugar)
		}
		return fmt.Sprintf(`{"id":"9f8e7d6c-0000-4000-8000-000000000000","date":"%s","data":{"title":"Перекус","items":[{"name":"%s","grams":100,"nutrients":{"kcal":%v,"fat":1%s}}],"total":{"kcal":%v}}}`, date, item, kcal, extra, kcal)
	}
	rows := []string{}
	for range historyMeals {
		rows = append(rows, meal("2026-12-14", "Чай", 2, 0))
	}
	rows = append(rows, meal("2026-12-09", "Лимонад", 210, 52.34), meal("2026-12-10", "Пирожное", 480, 21), meal("2026-12-11", "Печенье", 250, 9), meal("2026-12-12", "Суп", 300, 0))
	fake, s := wellnessTools(t, map[string]string{
		"GET /api/v1/nutrition/overview": `{"from":"2026-12-08","to":"2026-12-14","logged_days":2,"targets":{"values":{"kcal":2000}}}`,
		"GET /api/v1/records/meal":       "[" + strings.Join(rows, ",") + "]",
	})
	got := used(t, s, "nutrition_overview", `{}`)
	contains(t, got, "- добавленный сахар: Лимонад, 09.12 (ср) — 52,3 г; Пирожное, 10.12 (чт) — 21 г; Печенье, 11.12 (пт) — 9 г\n",
		"- калории: Пирожное, 10.12 (чт) — 480 ккал; Суп, 12.12 (сб) — 300 ккал; Печенье, 11.12 (пт) — 250 ккал\n")
	if strings.Contains(got, "- соль:") || strings.Contains(got, "- белок:") {
		t.Errorf("a nutrient nothing records got sources: %s", got)
	}
	if listed := strings.Count(got, "Перекус ("); listed != historyMeals {
		t.Errorf("%d meals are listed", listed)
	}
	if q := fake.last("GET").Query; !strings.Contains(q, "limit=5000") {
		t.Errorf("only a part of the period was read: %s", q)
	}
}
