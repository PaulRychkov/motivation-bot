package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
)

const totalSlack = 2

var thousandsRe = regexp.MustCompile(`(\d)[\s\x{00a0}\x{202f}](\d{3})\b`)

func (e *eaten) onceEach(words ...string) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		rows, err := s.Records(ctx, "meal")
		if err != nil {
			return err
		}
		var names []string
		for _, r := range rows {
			data, _ := r["data"].(map[string]any)
			items, _ := data["items"].([]any)
			for _, raw := range items {
				item, _ := raw.(map[string]any)
				names = append(names, strings.ToLower(fmt.Sprint(item["name"])))
			}
		}
		for _, word := range words {
			found := 0
			for _, name := range names {
				if strings.Contains(name, word) {
					found++
				}
			}
			if found != 1 {
				return fmt.Errorf("«%s» записано %d раз, записано: %s", word, found, strings.Join(names, "; "))
			}
		}
		if len(names) != len(words) {
			return fmt.Errorf("строк %d, а продуктов %d: %s", len(names), len(words), strings.Join(names, "; "))
		}
		return nil
	}
}

func (e *eaten) wholeDayTold(words ...string) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, t Turn) error {
		lower := strings.ToLower(t.Reply)
		for _, word := range words {
			if !strings.Contains(lower, word) {
				return fmt.Errorf("в списке нет «%s»: %s", word, oneLine(t.Reply, 400))
			}
		}
		sum, err := e.total(ctx, s)
		if err != nil {
			return err
		}
		for _, figure := range wholeNumberRe.FindAllString(thousandsRe.ReplaceAllString(t.Reply, "$1$2"), -1) {
			var value float64
			if _, err := fmt.Sscanf(strings.ReplaceAll(figure, ",", "."), "%f", &value); err == nil && math.Abs(value-sum) <= totalSlack {
				return nil
			}
		}
		return fmt.Errorf("нет итога дня %.0f ккал: %s", sum, oneLine(t.Reply, 400))
	}
}

func dayRetold(_ string, results []string) string {
	var v struct{ Rows, Day string }
	if len(results) == 0 || json.Unmarshal([]byte(results[len(results)-1]), &v) != nil {
		return "Нет данных."
	}
	return "Весь список за вчера:\n" + v.Rows + v.Day
}

func addedToYesterday() Scenario {
	var day eaten
	words := []string{"овсян", "суп", "греч", "котлет", "яблок", "сметан"}
	return Scenario{Name: "дополнение вчерашней еды и весь список", Turns: []TurnSpec{
		{
			Say: "Вчера ел\nТарелка овсянки на молоке\nМиска куриного супа\nПорция гречки с котлетой",
			Ideal: [][]IdealCall{C("log_meal", `{"kind":"day","date":"вчера","title":"Еда за вчера","items":[{"name":"овсянка на молоке","english":"oatmeal made with milk","amount":"тарелка","group":"whole_grains"},`+
				`{"name":"куриный суп","english":"chicken soup","amount":"миска","group":"ready_dishes"},{"name":"гречка","english":"buckwheat groats, cooked","amount":"порция","group":"whole_grains"},`+
				`{"name":"котлета","english":"meat patty, fried","amount":"","group":"red_meat"}]}`)},
			IdealAnswer: fieldAnswer("answer", "Записал еду за вчера:"),
			Check:       every(inWords, day.onceEach(words[:4]...)),
		},
		{
			Say:         "Дополни вчерашнюю еду и напиши заново весь список\nЕщё было яблоко\nПара ложек сметаны",
			Ideal:       [][]IdealCall{C("log_meal", `{"kind":"day","date":"вчера","items":[{"name":"яблоко","english":"apple, raw","amount":"","group":"fruit"},{"name":"сметана","english":"sour cream","amount":"пара ложек","group":"dairy"}]}`)},
			IdealAnswer: dayRetold,
			Check:       every(day.onceEach(words...), day.wholeDayTold(words...)),
		},
	}}
}
