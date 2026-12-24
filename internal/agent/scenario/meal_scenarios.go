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

func inWords(_ context.Context, _ *Stack, t Turn) error {
	letters := 0
	for _, w := range regexp.MustCompile(`\p{L}{4,}`).FindAllString(t.Reply, -1) {
		if w != "ккал" {
			letters++
		}
	}
	if letters < 2 {
		return fmt.Errorf("вместо ответа голые цифры: %s", oneLine(t.Reply, 200))
	}
	return nil
}

func openedOnly(allowed ...string) func(context.Context, *Stack, Turn) error {
	return func(_ context.Context, _ *Stack, t Turn) error {
		for _, c := range t.Calls {
			if c.Name != "open_skill" {
				continue
			}
			args := fmt.Sprint(c.Args)
			fits := false
			for _, name := range allowed {
				fits = fits || strings.Contains(args, name)
			}
			if !fits {
				return fmt.Errorf("открыт лишний навык: %s", args)
			}
		}
		return nil
	}
}

func aboutFood(_ context.Context, _ *Stack, t Turn) error {
	for _, c := range t.Calls {
		if c.Name == "get_day_report" {
			return fmt.Errorf("на жалобу про еду пришёл отчёт дня")
		}
	}
	if strings.Contains(strings.ToLower(t.Reply), "помидор") {
		return fmt.Errorf("ответ не про еду: %s", oneLine(t.Reply, 200))
	}
	return nil
}

func (e *eaten) dessertGrams(ctx context.Context, s *Stack) (float64, error) {
	rows, err := s.Records(ctx, "meal")
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		data, _ := r["data"].(map[string]any)
		items, _ := data["items"].([]any)
		for _, raw := range items {
			item, _ := raw.(map[string]any)
			if strings.Contains(strings.ToLower(fmt.Sprint(item["name"])), "кекс") {
				return Num(item["grams"]), nil
			}
		}
	}
	return 0, fmt.Errorf("кекс не записан")
}

func (e *eaten) dessertLikeFourBars(ctx context.Context, s *Stack, _ Turn) error {
	grams, err := e.dessertGrams(ctx, s)
	if err != nil {
		return err
	}
	if grams < 144 || grams > 176 {
		return fmt.Errorf("кекс должен стать как 4 батончика по 40 г, 160 г, а записано %.0f г", grams)
	}
	return nil
}

func explainedMeal() Scenario {
	var day eaten
	return Scenario{Name: "пояснение о порции и жалоба на ответ", Turns: []TurnSpec{
		{
			Say:   "Вчера я ел\nореховый батончик 40г\nпп кекс с изюмом\nкапучино 0.3\nпротеин 40г + креатин 5г",
			Check: every(inWords, openedOnly("nutrition")),
		},
		{Say: "Объем пп кекса как 4 батончика", Check: every(inWords, openedOnly("nutrition"), day.dessertLikeFourBars)},
		{Say: "Нормально отвечай", Check: every(inWords, aboutFood, openedOnly("nutrition"), day.dessertLikeFourBars)},
	}}
}

func (e *eaten) row(ctx context.Context, s *Stack, word string) (map[string]any, int, error) {
	rows, err := s.Records(ctx, "meal")
	if err != nil {
		return nil, 0, err
	}
	for _, r := range rows {
		data, _ := r["data"].(map[string]any)
		items, _ := data["items"].([]any)
		for _, raw := range items {
			if item, _ := raw.(map[string]any); strings.Contains(strings.ToLower(fmt.Sprint(item["name"])), word) {
				return item, len(items), nil
			}
		}
	}
	return nil, 0, fmt.Errorf("«%s» не записано", word)
}

func (e *eaten) dayAsTold(ctx context.Context, s *Stack, _ Turn) error {
	between := func(word, key string, low, high float64) error {
		item, count, err := e.row(ctx, s, word)
		if err != nil {
			return err
		}
		if count < 9 {
			return fmt.Errorf("в записи осталось %d продуктов из 9", count)
		}
		nutrients, _ := item["nutrients"].(map[string]any)
		if got := Num(nutrients[key]); got < low || got > high {
			return fmt.Errorf("%s: %s %.0f, должно быть %.0f–%.0f", word, key, got, low, high)
		}
		return nil
	}
	for _, err := range []error{
		between("протеин", "protein", 42, 48), between("лапша", "kcal", 440, 498), between("капучино", "kcal", 60, 220), between("креатин", "kcal", 0, 5),
	} {
		if err != nil {
			return err
		}
	}
	sum, err := e.total(ctx, s)
	if err == nil && (sum < 1500 || sum > 3300) {
		err = fmt.Errorf("за день вышло %.0f ккал", sum)
	}
	return err
}

func everyPoint(_ context.Context, _ *Stack, t Turn) error {
	lower := strings.ToLower(t.Reply)
	for _, word := range []string{"торт", "капучино", "пончик", "лапш", "бургер", "протеин", "креатин", "сок"} {
		if !strings.Contains(lower, word) {
			return fmt.Errorf("в разборе по пунктам нет «%s»: %s", word, oneLine(t.Reply, 300))
		}
	}
	return nil
}

func unreadMessages() Scenario {
	var day eaten
	kept := every(inWords, day.dayAsTold)
	return Scenario{Name: "день с белком в граммах и невыпитым соусом", Turns: []TurnSpec{
		{Say: "Сегодня\nПп шоколадный торт\nКапучино 0.3 + пончик с шоколадом небольшой\nЛапша готовая со вкусом сыра, около 500кк но нужно вычесть часть соуса который не был выпит\nмаленький бургер с сыром\nПротеин 45 белка, креатин 5г, клетчатка 10г\nСтакан сока 100% мультифрукт", Check: every(kept, openedOnly("nutrition")), ToolErrorsOK: true},
		{Say: "Нереалистичной бред", Check: kept, ToolErrorsOK: true},
		{Say: "Полное отсутствие комментариев, отвечай по каждому пункту", Check: every(kept, everyPoint), ToolErrorsOK: true},
		{Say: "Ты не читаешь мои сообщения, я пишу все точно и прямо", Check: kept, ToolErrorsOK: true},
	}}
}

func (e *eaten) halfPack(ctx context.Context, s *Stack, _ Turn) error {
	item, count, err := e.row(ctx, s, "чокобой")
	if err != nil {
		return err
	}
	if count < 7 {
		return fmt.Errorf("записано %d продуктов", count)
	}
	if grams := Num(item["grams"]); grams < 15 || grams > 35 {
		return fmt.Errorf("пол маленькой пачки чокобоя записано как %.0f г", grams)
	}
	return nil
}

func halfInWords() Scenario {
	var day eaten
	return Scenario{Name: "половина маленькой пачки", Turns: []TurnSpec{{
		Say: "Сегодня\n2 бутерброда с курицей 1 плавленным листом сыра на каждый, огурец и лист салата и ПП соус бургер\nПол маленькой пачки чокобой\nПп десерт шоколадный торт с какао коржом и шоколадом сверху\nКапучино 0.3\nНебольшая порция винегрета\nНебольшая порция пюре из гороха или чечевицы и курица под белым соусом\nЕщё дополню сегодня",
		Ideal: [][]IdealCall{C("log_meal", `{"kind":"day","items":[{"name":"бутерброд с курицей, плавленым сыром, огурцом и салатом","english":"chicken sandwich with cheese","amount":"2","group":"ready_dishes"},`+
			`{"name":"чокобой","english":"chocolate covered cookie mushrooms","amount":"пол маленькой пачки","pack_g":45,"group":"sweets"},{"name":"шоколадный торт с какао коржом и шоколадом сверху","english":"chocolate cake","amount":"","flags":["пп"],"group":"sweets"},`+
			`{"name":"капучино","english":"cappuccino","amount":"0.3","group":"dairy"},{"name":"винегрет","english":"beet salad","amount":"небольшая порция","group":"ready_dishes"},`+
			`{"name":"пюре гороховое","english":"mashed peas","amount":"небольшая порция","group":"legumes"},{"name":"курица под белым соусом","english":"chicken in white sauce","amount":"","group":"poultry"}]}`)},
		IdealAnswer: fieldAnswer("answer", ""),
		Check:       every(inWords, openedOnly("nutrition"), day.halfPack),
	}}}
}

func mealScenarios() []Scenario {
	var day eaten
	lower := [][]IdealCall{C("revise_meal", `{"verdict":"lower"}`)}
	return []Scenario{halfInWords(), addedToYesterday(), judgedRows(), explainedMeal(), unreadMessages(), spoiledRecord(), answeredNextDay(), {Name: "оценка еды не похожа на правду", Turns: []TurnSpec{
		{
			Say:          "за сегодня съел тарелку овсянки на молоке, миску куриного супа, порцию гречки с котлетой, яблоко и пару ложек сметаны",
			Ideal:        [][]IdealCall{C("log_meal", `{"title":"Еда за день","items":[{"name":"овсянка на молоке","english":"oatmeal made with milk","amount":"тарелка","group":"whole_grains"},{"name":"куриный суп","english":"chicken soup","amount":"миска","group":"ready_dishes"},{"name":"гречка","english":"buckwheat groats, cooked","amount":"порция","group":"whole_grains"},{"name":"котлета","english":"meat patty, fried","amount":"","group":"red_meat"},{"name":"яблоко","english":"apple, raw","amount":"","group":"fruit"},{"name":"сметана","english":"sour cream","amount":"пара ложек","group":"dairy"}]}`)},
			IdealAnswer:  done,
			Check:        every(resultOnly, day.written),
			ToolErrorsOK: true,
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
