package forms

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func press(t *testing.T, f Form, acts ...string) Event {
	t.Helper()
	var last Event
	for _, act := range acts {
		offered := false
		for _, row := range f.View().Rows {
			for _, b := range row {
				offered = offered || b.Act == act
			}
		}
		if !offered {
			t.Fatalf("no button %q in %+v", act, f.View())
		}
		ev, err := f.Press(act)
		if err != nil {
			t.Fatalf("%q: %v", act, err)
		}
		last = ev
	}
	return last
}

func actOf(t *testing.T, f Form, text string) string {
	t.Helper()
	for _, row := range f.View().Rows {
		for _, b := range row {
			if strings.Contains(b.Text, text) {
				return b.Act
			}
		}
	}
	t.Fatalf("no button %q in %+v", text, f.View().Rows)
	return ""
}

func bicepsDay() *Workout {
	return &Workout{Date: "2026-12-14", When: "14.12, 09:45–10:21", Title: "Бицепс", Screen: screenGroups,
		Others: []string{"Грудь"}, Catalog: map[string][]Exercise{"Грудь": {{Name: "Жим лёжа", Weight: 60, Reps: 8}}},
		Groups: []Group{
			{Name: "Бицепс", Planned: 6, Exercises: []Exercise{{Name: "Подъём штанги", Weight: 30, Reps: 10, Last: "10.12: 30 кг × 10"}, {Name: "Молотки"}}},
			{Name: "Квадрицепс", Planned: 6, Exercises: []Exercise{{Name: "Приседания"}}},
			{Name: "Задняя дельта", Planned: 3, Exercises: []Exercise{{Name: "Разведения"}}},
		}}
}

func TestWorkoutKeepsTheOrderOfGroupsAndSpreadsSets(t *testing.T) {
	w := bicepsDay()
	press(t, w, "g1", "g0", "next")
	if got := w.current().Name; got != "Квадрицепс" {
		t.Fatalf("first group %s", got)
	}
	press(t, w, "next", "e0", "e1")
	biceps := w.group("Бицепс")
	if biceps.Exercises[0].Sets != 3 || biceps.Exercises[1].Sets != 3 {
		t.Errorf("six planned sets spread as %d and %d", biceps.Exercises[0].Sets, biceps.Exercises[1].Sets)
	}
	press(t, w, "p0")
	if biceps.Exercises[0].Sets != 4 || biceps.Exercises[1].Sets != 3 {
		t.Errorf("plus on one exercise gave %d and %d", biceps.Exercises[0].Sets, biceps.Exercises[1].Sets)
	}
	press(t, w, "e0", "w2.5", "by", "n2", "w2.5", "w2.5", "r-1", "ok")
	e := biceps.Exercises[0]
	if e.BySet[0].Weight != 32.5 || e.BySet[2].Weight != 37.5 || e.BySet[3].Weight != 37.5 || e.BySet[2].Reps != 9 || e.BySet[3].Reps != 10 {
		t.Errorf("sets one by one: %+v", e.BySet)
	}
	if ev := press(t, w, "next"); ev != EventSave || !w.Saved() {
		t.Fatalf("event %d, screen %s", ev, w.Screen)
	}
	text := w.View().Plain()
	for _, want := range []string{"1. Квадрицепс — 6 подходов", "2. Бицепс — 7 подходов", "Не делал: Задняя дельта", "Записано в историю, всего 13 подходов"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestWorkoutTakesAnotherGroupAndAWholePlan(t *testing.T) {
	w := bicepsDay()
	press(t, w, "all", "more", "a0")
	if strings.Join(w.Picked, ",") != "Бицепс,Квадрицепс,Задняя дельта,Грудь" || len(w.Others) != 0 {
		t.Fatalf("picked %v, others %v", w.Picked, w.Others)
	}
	if g := w.group("Грудь"); g.Sets != defaultSets || len(g.Exercises) != 1 {
		t.Errorf("added group %+v", g)
	}
	if ev := press(t, w, "skip"); ev != EventSave || !w.Skipped() {
		t.Errorf("event %d, screen %s", ev, w.Screen)
	}
}

func TestASkippedGroupLeavesTheWholePlan(t *testing.T) {
	w := bicepsDay()
	w.AllPlanned()
	w.Omit("задняя дельта")
	w.Omit("Икры")
	if strings.Join(w.Picked, ",") != "Бицепс,Квадрицепс" {
		t.Errorf("picked %v", w.Picked)
	}
}

func TestWorkoutIsFilledFromWords(t *testing.T) {
	w := bicepsDay()
	w.Fill(Group{Name: "бицепс", Sets: 6, Exercises: []Exercise{{Name: "молотки", Weight: 14}, {Name: "Паук", Sets: 2, Weight: 25, Reps: 12, Partial: true}}})
	w.Fill(Group{Name: "Шея", Sets: 2})
	w.Fill(Group{Name: "Грудь", Partial: true, Exercises: []Exercise{{Name: "Жим лёжа", BySet: []Set{{Weight: 60, Reps: 12, Kind: "warmup"}, {Weight: 105, Reps: 2, Kind: "max"}}}}})
	w.Show()
	b := w.group("Бицепс")
	if len(b.Exercises) != 3 || b.Total() != 6 || b.Planned != 6 || b.Exercises[0].Name != "Паук" || !b.Exercises[0].Partial {
		t.Errorf("biceps %+v", b)
	}
	if done := b.DoneExercises(); len(done) != 2 || done[1].Sets != 0 || done[1].Reps != 0 {
		t.Errorf("sets nobody told: %+v", done)
	}
	if text := w.View().Text; !strings.Contains(text, "60×12 разм., 105×2 макс.") || !strings.Contains(text, "Молотки: 14 кг") && !strings.Contains(text, "молотки: 14 кг") {
		t.Errorf("the card\n%s", text)
	}
	if strings.Join(w.Picked, ",") != "Бицепс,Шея,Грудь" || w.group("Шея").Total() != 2 {
		t.Errorf("picked %v", w.Picked)
	}
}

func TestStatedSetsStayWhenOnlyOneExerciseIsNamed(t *testing.T) {
	w := bicepsDay()
	w.Fill(Group{Name: "Бицепс", Sets: 6, Exercises: []Exercise{{Name: "Паук", Sets: 3, Weight: 14, Reps: 12}}})
	w.Show()
	b := w.group("Бицепс")
	if b.Total() != 6 || len(b.DoneExercises()) != 1 || b.DoneExercises()[0].Sets != 3 {
		t.Fatalf("biceps %+v", b)
	}
	paw := slices.IndexFunc(b.Exercises, func(e Exercise) bool { return e.Name == "Паук" })
	press(t, w, "edit", "next", fmt.Sprintf("p%d", paw))
	if b.Total() != 6 {
		t.Errorf("one more set of the named exercise gives %d", b.Total())
	}
	press(t, w, fmt.Sprintf("m%d", paw))
	if b.Total() != 5 {
		t.Errorf("one set less gives %d", b.Total())
	}
}

func TestButtonsFitTelegram(t *testing.T) {
	w := bicepsDay()
	press(t, w, "g0", "next", "e0", "e0", "by")
	meal := lunch()
	for _, f := range []Form{bicepsDay(), w, meal} {
		for _, row := range f.View().Keyboard("7274b5ab-0000-4000-8000-000000000000") {
			if len(row) == 0 || len(row) > 8 {
				t.Errorf("a row of %d buttons", len(row))
			}
			for _, b := range row {
				if len(b.Data) > 64 || b.Text == "" {
					t.Errorf("button %+v", b)
				}
			}
		}
	}
}

func lunch() *Meal {
	m := &Meal{Date: "2026-12-14", Clock: "13:05", Kind: "lunch", Title: "Гречка с курицей", Items: []Item{
		{Name: "Гречка варёная", Grams: 200, Nutrients: map[string]float64{"kcal": 184, "protein": 6.8, "fat": 1.2, "carbs": 39.8, "fiber": 5.4}},
		{Name: "Куриная грудка запечённая без кожи", Grams: 150, Nutrients: map[string]float64{"kcal": 248, "protein": 46.5, "fat": 5.4, "carbs": 0}},
	}}
	m.Open()
	return m
}

func TestMealTableAndWeights(t *testing.T) {
	m := lunch()
	html := m.View().HTML()
	for _, want := range []string{"<b>13:05 Обед: Гречка с курицей</b>", "Куриная груд…", "Итого", "432", "?"} {
		if !strings.Contains(html, want) {
			t.Errorf("no %q in\n%s", want, html)
		}
	}
	if ev := press(t, m, "x0.5"); ev != EventSave || m.Items[0].Grams != 100 || m.Items[0].Nutrients["kcal"] != 92 {
		t.Fatalf("half: %+v", m.Items[0])
	}
	press(t, m, "x1")
	if m.Items[1].Grams != 150 || m.Items[1].Nutrients["protein"] != 46.5 {
		t.Errorf("back to the whole: %+v", m.Items[1])
	}
	press(t, m, actOf(t, m, "Куриная"), "w100", "ok")
	if m.Items[1].Grams != 250 || m.Items[1].Nutrients["protein"] != 77.5 {
		t.Errorf("heavier: %+v", m.Items[1])
	}
	press(t, m, "i0", "del", "i0")
	if ev := press(t, m, "del"); ev != EventSave || !m.Gone() || len(m.Items) != 1 {
		t.Errorf("the last product removes the record: %v %s %d", ev, m.Screen, len(m.Items))
	}
	if ev := press(t, m, "back"); ev != EventSave || m.Gone() {
		t.Error("the record did not come back")
	}
}

func TestRecordedMealOffersVerdictsAndOneLineAnswer(t *testing.T) {
	m := lunch()
	m.Show()
	rows := m.View().Rows
	if len(rows) != 2 || len(rows[0]) != 3 || rows[0][0].Text != "Меньше" || rows[0][1].Text != "Больше" || rows[0][2].Text != "Верно" || rows[1][0].Text != "Исправить" {
		t.Fatalf("buttons %+v", rows)
	}
	if got := m.Answer(); got != "432 ккал · Б 54 · Ж 6 · У 40" {
		t.Errorf("the one-line answer is %q", got)
	}
	m.Items[0].Estimated = true
	if got := m.Items[0].cells("Гречка")[1]; got != "≈200" {
		t.Errorf("an estimated weight is shown as %q", got)
	}
	if ev := press(t, m, VerdictLower); ev != EventRevise || m.Verdict != VerdictLower {
		t.Errorf("a verdict button gave event %v and verdict %q", ev, m.Verdict)
	}
	if ev := press(t, m, "edit"); ev != EventNone || m.Shown() {
		t.Errorf("the edit button did not open the editor: %v %s", ev, m.Screen)
	}
}

func TestDishIsTakenFromTheCards(t *testing.T) {
	m := &Meal{Date: "2026-12-14", Kind: "breakfast"}
	m.Offer([]Dish{{Title: "Овсянка", Kcal: 350, Items: lunch().Items}})
	if ev := press(t, m, "d0"); ev != EventSave || m.Title != "Овсянка" || len(m.Dishes) != 0 {
		t.Errorf("%d %+v", ev, m)
	}
}

func TestChoiceWithCheckboxes(t *testing.T) {
	c, err := NewChoice("Что болит?", []string{"Плечо", "Колено", "Ничего"}, true)
	if err != nil {
		t.Fatal(err)
	}
	press(t, c, "o0", "o1", "o0")
	raw, _ := json.Marshal(c)
	again, err := Load(KindChoice, raw)
	if err != nil {
		t.Fatal(err)
	}
	if ev := press(t, again, "ok"); ev != EventDone || again.(*Choice).Answer() != "Колено" {
		t.Errorf("%d %q", ev, again.(*Choice).Answer())
	}
	if _, err := again.Press("o1"); err == nil || len(again.View().Rows) != 0 {
		t.Error("a closed question still takes presses")
	}
	if _, err := NewChoice("Один?", []string{"да"}, false); err == nil {
		t.Error("a question with one option")
	}
}

func TestRowsOnTheCardAddUpToItsTotal(t *testing.T) {
	meal := &Meal{Screen: screenDone}
	for range 3 {
		meal.Items = append(meal.Items, Item{Name: "еда", Grams: 100, Nutrients: map[string]float64{"kcal": 100.4, "protein": 1.4}})
	}
	if total := meal.table().Total; total[2] != "300" || total[3] != "3" || meal.Answer() != "300 ккал · Б 3 · Ж 0 · У 0" {
		t.Errorf("total %v, answer %q", total, meal.Answer())
	}
	if whole := WholeNutrients(map[string]float64{"kcal": 100.4, "vitamin_c": 0.4}); whole["kcal"] != 100 || whole["vitamin_c"] != 0.4 {
		t.Errorf("whole %v", whole)
	}
}

func TestTheDayIsNamedOnceInTheHeading(t *testing.T) {
	for want, meal := range map[string]Meal{
		"Еда за 14.12":        {Clock: "14.12", Title: "Еда за 14.12"},
		"14.12 13:05 Борщ":    {Clock: "14.12 13:05", Title: "Борщ"},
		"13:05 Обед за 14.12": {Clock: "14.12 13:05", Title: "Обед за 14.12"},
		"Обед: борщ":          {Kind: "lunch", Title: "Обед: борщ"},
		"Обед: Борщ":          {Kind: "lunch", Title: "Борщ"},
	} {
		if got := meal.heading(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
