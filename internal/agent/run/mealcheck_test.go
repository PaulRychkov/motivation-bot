package run

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var numbered = regexp.MustCompile(`(?m)^(\d+)\. ([^:\n]+):`)

func dayOfFood(n int) []models.MealLine {
	lines := make([]models.MealLine, n)
	for i := range lines {
		lines[i] = models.MealLine{Name: fmt.Sprintf("еда %d", i+1), Grams: 100, Kcal: 200, Basis: "обычная порция, 100 г"}
	}
	return lines
}

func draftOf(lines []models.MealLine) models.MealDraft { return models.MealDraft{Lines: lines} }

func asChecker(svc *Service) *turn {
	return &turn{service: svc, attempt: &attempt{order: models.Order{Said: []string{"съел за день"}}, run: svc.tracer().Start(models.AgentRun{ChatID: testChat})}, said: "съел за день"}
}

func rulings(matter string, wrong map[string]string, skipped ...string) (string, []string) {
	var rows, names []string
	for _, m := range numbered.FindAllStringSubmatch(matter, -1) {
		names = append(names, m[2])
		if !slices.Contains(skipped, m[2]) {
			rows = append(rows, fmt.Sprintf(`{"row":%s,"wrong":%q,"foreign":%v}`, m[1], wrong[m[2]], strings.Contains(wrong[m[2]], "чужой")))
		}
	}
	return `{"rows":[` + strings.Join(rows, ",") + `]}`, names
}

func TestEveryRowGetsItsOwnVerdict(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	wrong := map[string]string{"еда 2": "сказал 300 мл, в таблице 93 г", "еда 15": "чужой состав"}
	var seen []string
	most := 0
	llm.table = func(matter string) string {
		text, names := rulings(matter, wrong)
		seen, most = append(seen, names...), max(most, len(names))
		return text
	}
	check, lines := asChecker(svc), dayOfFood(15)
	got, err := check.checkMeal(context.Background(), draftOf(lines))
	if err != nil || len(seen) != 15 || most > rowsPerCheck {
		t.Fatalf("%v, checked %d rows, %d at once", err, len(seen), most)
	}
	if len(got.Unseen) > 0 || !slices.Equal(got.Foreign, []string{"еда 15"}) || !slices.Equal(got.Wrong, []string{"еда 2: сказал 300 мл, в таблице 93 г", "еда 15: чужой состав"}) {
		t.Errorf("faults %+v", got)
	}

	seen, wrong = nil, nil
	lines[1].Grams, lines[1].Said = 300, "0.3"
	got, err = check.checkMeal(context.Background(), draftOf(lines))
	if err != nil || !slices.Equal(seen, []string{"еда 2 [слова о количестве"}) && !slices.Equal(seen, []string{"еда 2"}) {
		t.Errorf("%v, only the corrected row had to be read again, read %q", err, seen)
	}
	if !slices.Equal(got.Wrong, []string{"еда 15: чужой состав"}) {
		t.Errorf("the row nobody corrected is still wrong: %+v", got)
	}
}

func TestARowWithoutAVerdictIsAskedAgainAndNeverPassesSilently(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	silent := 0
	llm.table = func(matter string) string {
		text, names := rulings(matter, nil, "еда 3", "еда 6")
		if slices.Contains(names, "еда 3") {
			silent++
		}
		if slices.Equal(names, []string{"еда 6"}) {
			text, _ = rulings(matter, nil)
		}
		return text
	}
	got, err := asChecker(svc).checkMeal(context.Background(), draftOf(dayOfFood(7)))
	if err != nil || silent != rowTries || len(got.Wrong) > 0 || !slices.Equal(got.Unseen, []string{"еда 3"}) {
		t.Errorf("%v, asked %d times, %+v", err, silent, got)
	}
}

func TestAMissingFoodIsFoundByTheListCheck(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	llm.foods = `{"wrong":["кетчупа нет в записи"]}`
	marked := dayOfFood(1)
	marked[0].Brand = "Doritos"
	if key := foodsKey(draftOf(marked)); key == foodsKey(draftOf(dayOfFood(1))) || !strings.Contains(key, "марка: Doritos") {
		t.Errorf("the list check does not see the mark: %q", key)
	}
	llm.table = func(matter string) string {
		text, _ := rulings(matter, nil)
		return text
	}
	got, err := asChecker(svc).checkMeal(context.Background(), draftOf(dayOfFood(2)))
	if err != nil || !slices.Equal(got.Wrong, []string{"кетчупа нет в записи"}) {
		t.Errorf("%v, %+v", err, got)
	}
}

func TestARowHeHasJudgedIsNotComparedAndOnlySpokenAmountsAreMisread(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	llm.table = func(matter string) string {
		_, names := rulings(matter, nil)
		wrong := map[string]string{}
		for _, name := range names {
			wrong[name] = "должно быть заметно меньше"
		}
		text, _ := rulings(matter, wrong)
		return text
	}
	lines := dayOfFood(3)
	lines[0].Judged, lines[1].Said = true, "полпорции"
	got, err := asChecker(svc).checkMeal(context.Background(), draftOf(lines))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Wrong) != 2 || strings.Contains(strings.Join(got.Wrong, ";"), lines[0].Name) || len(got.Unseen) != 0 {
		t.Errorf("a judged row was weighed again: %+v", got)
	}
	if !slices.Equal(got.Misread, []string{lines[1].Name}) {
		t.Errorf("misread %v", got.Misread)
	}
}

func TestTheListCheckKnowsTheOtherMealsOfTheDay(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	llm.table = func(matter string) string {
		text, _ := rulings(matter, nil)
		return text
	}
	check, draft := asChecker(svc), draftOf(dayOfFood(1))
	draft.Beside = []models.DayMeal{{Number: "3c51ab20", Lines: []models.MealLine{{Name: "овсянка"}, {Name: "суп"}}}}
	for range 2 {
		if _, err := check.checkMeal(context.Background(), draft); err != nil {
			t.Fatal(err)
		}
	}
	if len(llm.listed) != 1 || !strings.Contains(llm.listed[0], "#3c51ab20: овсянка; суп") {
		t.Errorf("the check read %q", llm.listed)
	}
	draft.Beside = nil
	if _, err := check.checkMeal(context.Background(), draft); err != nil || len(llm.listed) != 2 {
		t.Errorf("%v, a verdict for another day was reused, asked %d times", err, len(llm.listed))
	}
}
