package run

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func dayOfFood(n int) models.MealDraft {
	lines := make([]models.MealLine, n)
	for i := range lines {
		lines[i] = models.MealLine{Name: fmt.Sprintf("еда %d", i+1)}
	}
	return models.MealDraft{Lines: lines}
}

func asChecker(svc *Service) *turn {
	return &turn{
		service: svc, model: "main", said: "съел за день",
		attempt: &attempt{order: models.Order{Said: []string{"съел за день"}}, run: svc.tracer().Start(models.AgentRun{ChatID: testChat})},
	}
}

func TestAMissingFoodIsFoundByTheListCheck(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	llm.foods = `{"wrong":[{"row":2,"fault":"раздели на суп; хлеб"},{"row":0,"fault":"кетчупа нет"}]}`
	marked := dayOfFood(1)
	marked.Lines[0].Brand = "Doritos"
	if key := foodsKey(marked); key == foodsKey(dayOfFood(1)) || !strings.Contains(key, "марка: Doritos") {
		t.Errorf("the list check does not see the mark: %q", key)
	}
	got, err := asChecker(svc).checkList(context.Background(), dayOfFood(2))
	if err != nil || !slices.Equal(got.Wrong, []string{"строка «еда 2»: раздели на суп; хлеб"}) || len(got.Missed) != 0 {
		t.Errorf("%v, %+v", err, got)
	}
}

func TestEveryFoodHeNamedHasItsOwnRow(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	draft := models.MealDraft{Lines: []models.MealLine{{Name: "капучино", Said: "0.3"}, {Name: "капучино", Said: "стакан"}}}
	for answer, want := range map[string][]string{
		`{"foods":[{"words":"капучино 0.3","means":"капучино","row":1},{"words":"0.3 др пеппер","means":"Dr Pepper","row":0}],"wrong":[]}`: {
			"строка «капучино»: такой еды он не называл", "он написал «0.3 др пеппер», это Dr Pepper: такой строки нет"},
		`{"foods":[{"words":"капучино 0.3","means":"капучино","row":1},{"words":"ещё один","means":"капучино","row":2}],"wrong":[]}`: nil,
	} {
		llm.foods = answer
		llm.read = `{"foods":[{"words":"0.3 др пеппер","odd":"др: сокращение","food":"Dr Pepper 0,3 л","brand":"Dr Pepper"}]}`
		got, err := asChecker(svc).checkList(context.Background(), draft)
		if err != nil || !slices.Equal(got.Wrong, want) || len(got.Missed) != 0 {
			t.Errorf("%v, %+v", err, got)
		}
	}
	if last := llm.listed[len(llm.listed)-1]; !strings.Contains(last, "2. капучино [без марки] [его слова о количестве: стакан]") {
		t.Errorf("the check does not see the words of the row: %q", last)
	} else if !strings.Contains(last, "## Прочитано без списка\n- «0.3 др пеппер» — Dr Pepper 0,3 л [марка: Dr Pepper]; др: сокращение") {
		t.Errorf("the check does not see how his words were read: %q", last)
	}
}

func TestARowUnderAnotherNameIsReplaced(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	llm.read = `{"foods":[{"words":"чай 0.3","food":"чай","amount":"0.3"},{"words":"0.5 бар жоми","food":"вода Боржоми","amount":"0.5","brand":"Боржоми"}]}`
	llm.foods = `{"foods":[{"words":"чай 0.3","means":"чай","row":1},{"words":"0.5 бар жоми","means":"вода Боржоми","row":0}],"wrong":[{"row":2,"fault":"это Боржоми, а не чай"}]}`
	got, err := asChecker(svc).checkList(context.Background(), models.MealDraft{Lines: []models.MealLine{{Name: "чай", Said: "0.3"}, {Name: "чай", Said: "0.5 бар жоми"}}})
	if err != nil || len(got.Wrong) != 0 || len(got.Missed) != 1 || got.Missed[0].Instead != 2 || got.Missed[0].Brand != "Боржоми" {
		t.Errorf("%v, %+v", err, got)
	}
}

func TestAFoodLeftOutOfTheListIsNamedWithItsAmount(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	llm.read = `{"foods":[{"words":"мёд 10г","food":"мёд","amount":"10г"},{"words":"Орехи 20г","food":"орехи","amount":"20г","brand":""}]}`
	llm.foods = `{"foods":[{"words":"мёд 10г","means":"мёд","row":1},{"words":"орехи 20г","means":"орехи","row":0},{"words":"чай","means":"чай","row":2},{"words":"сушка","means":"сушка","row":0}],"wrong":[]}`
	got, err := asChecker(svc).checkList(context.Background(), models.MealDraft{Lines: []models.MealLine{{Name: "мёд"}, {Name: "чай"}}})
	want := []models.MissedFood{
		{FoodWords: models.FoodWords{Words: "Орехи 20г", Food: "орехи", Amount: "20г"}, After: 1},
		{FoodWords: models.FoodWords{Words: "сушка", Food: "сушка", Amount: "сушка"}, After: 2},
	}
	if err != nil || len(got.Wrong) != 0 || !slices.Equal(got.Missed, want) {
		t.Errorf("%v, %+v", err, got)
	}
}

func TestHisWordsAreReadOnceAndBeforeTheListIsReady(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	llm.read, llm.ways = `{"foods":[{"words":"суп","food":"суп"}]}`, `{"all":"less","foods":[{"food":"суп","way":"more"}]}`
	check := asChecker(svc)
	check.box = svc.Skills.Box(tools.NewStatic())
	open := react.Step{Kind: react.StepTool, Name: skills.OpenTool}
	check.readAhead(context.Background(), open)
	check.words.ahead.Wait()
	if check.words.foods != nil {
		t.Fatal("his words were read before a food skill was opened")
	}
	for _, s := range []string{"nutrition", "nutrition"} {
		if _, _, err := check.box.Execute(context.Background(), skills.OpenTool, json.RawMessage(`{"name":"`+s+`"}`)); err != nil {
			t.Fatal(err)
		}
		check.readAhead(context.Background(), open)
	}
	check.words.ahead.Wait()
	llm.read, llm.ways = `{"foods":[]}`, `{"all":""}`
	if got := check.readWords(context.Background()); len(got) != 1 || got[0].Food != "суп" {
		t.Errorf("read %+v", got)
	}
	if got := check.readWays(context.Background()); got.All != models.WayLess || len(got.Foods) != 1 || got.Foods[0].Way != models.WayMore {
		t.Errorf("ways %+v", got)
	}
}

func TestADisputedCallPassesOnlyAfterHisWordsAreReread(t *testing.T) {
	var words reading
	if words.reread("кекс higher") || !words.reread("кекс higher") || words.reread("кекс lower") {
		t.Error("the first disputed call must be returned, the same one after that must pass")
	}
}

func TestTheListCheckKnowsTheOtherMealsOfTheDay(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	check, draft := asChecker(svc), dayOfFood(1)
	draft.Beside = []models.DayMeal{{Number: "3c51ab20", Lines: []models.MealLine{{Name: "овсянка"}, {Name: "суп"}}}}
	for range 2 {
		if _, err := check.checkList(context.Background(), draft); err != nil {
			t.Fatal(err)
		}
	}
	if len(llm.listed) != 1 || !strings.Contains(llm.listed[0], "#3c51ab20: овсянка; суп") {
		t.Errorf("the check read %q", llm.listed)
	}
	draft.Beside = nil
	if _, err := check.checkList(context.Background(), draft); err != nil || len(llm.listed) != 2 {
		t.Errorf("%v, a verdict for another day was reused, asked %d times", err, len(llm.listed))
	}
}

func TestPortionsAreAppraisedByTheMainModelWithItsOwnPrompt(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{})
	got, err := asChecker(svc).appraise(context.Background(), appraise.Sheet{Said: "суп", Rows: []appraise.Row{{Name: "суп"}}})
	if err != nil || len(got) != 1 || got[0].Grams != 150 || len(llm.weighed) != appraise.Opinions {
		t.Fatalf("%v, %+v, asked %d times", err, got, len(llm.weighed))
	}
	if first := llm.weighed[0]; first.Model != "main" {
		t.Errorf("asked %q", first.Model)
	}
}
