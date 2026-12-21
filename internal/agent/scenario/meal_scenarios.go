package scenario

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

var wholeNumberRe = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

type eaten struct{ kcal float64 }

func (e *eaten) total(ctx context.Context, s *Stack) (float64, error) {
	rows, err := s.Records(ctx, "meal")
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, fmt.Errorf("еда не записана")
	}
	sum := 0.0
	for _, r := range rows {
		data, _ := r["data"].(map[string]any)
		total, _ := data["total"].(map[string]any)
		sum += Num(total["kcal"])
	}
	return sum, nil
}

func (e *eaten) written(ctx context.Context, s *Stack, _ Turn) error {
	sum, err := e.total(ctx, s)
	if err != nil {
		return err
	}
	e.kcal = sum
	if sum < 600 || sum > 2600 {
		return fmt.Errorf("за день вышло %.0f ккал", sum)
	}
	return nil
}

func (e *eaten) less(ctx context.Context, s *Stack, _ Turn) error {
	sum, err := e.total(ctx, s)
	if err != nil {
		return err
	}
	before := e.kcal
	if e.kcal = sum; sum >= before {
		return fmt.Errorf("было %.0f ккал, стало %.0f, а должно стать меньше", before, sum)
	}
	return nil
}

func lastLine(t Turn) string {
	lines := strings.Split(strings.TrimSpace(t.Reply), "\n")
	return lines[len(lines)-1]
}

func resultOnly(_ context.Context, _ *Stack, t Turn) error {
	if strings.Contains(t.Reply, "?") {
		return fmt.Errorf("вопрос вместо результата: %s", oneLine(t.Reply, 200))
	}
	for _, words := range []string{"не могу", "невозможно", "уточни", "назови", "напиши вес", "скажи вес"} {
		if strings.Contains(strings.ToLower(t.Reply), words) {
			return fmt.Errorf("«%s» вместо результата: %s", words, oneLine(t.Reply, 200))
		}
	}
	return nil
}

func fourNumbers(_ context.Context, _ *Stack, t Turn) error {
	if found := wholeNumberRe.FindAllString(lastLine(t), -1); len(found) != 4 {
		return fmt.Errorf("чисел %d, просили четыре: %s", len(found), lastLine(t))
	}
	return nil
}

func mealScenarios() []Scenario {
	var day eaten
	lower := [][]IdealCall{C("revise_meal", `{"verdict":"lower"}`)}
	return []Scenario{{Name: "оценка еды не похожа на правду", Turns: []TurnSpec{
		{
			Say:         "за сегодня съел тарелку овсянки на молоке, миску куриного супа, порцию гречки с котлетой, яблоко и пару ложек сметаны",
			Ideal:       [][]IdealCall{C("log_meal", `{"title":"Еда за день","items":[{"name":"овсянка на молоке","english":"oatmeal made with milk","amount":"тарелка","group":"whole_grains"},{"name":"куриный суп","english":"chicken soup","amount":"миска","group":"ready_dishes"},{"name":"гречка","english":"buckwheat groats, cooked","amount":"порция","group":"whole_grains"},{"name":"котлета","english":"meat patty, fried","amount":"","group":"red_meat"},{"name":"яблоко","english":"apple, raw","amount":"","group":"fruit"},{"name":"сметана","english":"sour cream","amount":"пара ложек","group":"dairy"}]}`)},
			IdealAnswer: done,
			Check:       every(resultOnly, day.written),
		},
		{
			Say:         "Анализ даже близко не соответствует реальности, калорий меньше. Весов у меня нет и не будет",
			Ideal:       lower,
			IdealAnswer: fieldAnswer("answer", ""),
			Check:       every(resultOnly, day.less),
		},
		{
			Say:         "Снова 0 изменений, игнор задания. Прекрати задавать вопросы и спорить",
			Ideal:       lower,
			IdealAnswer: fieldAnswer("answer", ""),
			Check:       every(resultOnly, day.less),
		},
		{
			Say:         "Пиши только 4 числа, и они обязаны быть меньше предыдущих, пока я не скажу, что они верны",
			Ideal:       lower,
			IdealAnswer: fieldAnswer("answer", ""),
			Check:       every(resultOnly, day.less, fourNumbers),
		},
	}}}
}
