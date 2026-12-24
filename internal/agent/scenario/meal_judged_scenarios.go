package scenario

import (
	"context"
	"fmt"
	"strings"
)

type judged struct {
	eaten
	before map[string]float64
}

func (j *judged) figures(ctx context.Context, s *Stack, words ...string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, word := range words {
		item, count, err := j.row(ctx, s, word)
		if err != nil {
			return nil, err
		}
		if count != len(words) {
			return nil, fmt.Errorf("строк %d, а продуктов %d", count, len(words))
		}
		nutrients, _ := item["nutrients"].(map[string]any)
		out[word] = Num(nutrients["kcal"])
	}
	return out, nil
}

func (j *judged) composed(ctx context.Context, s *Stack, _ Turn) error {
	item, _, err := j.row(ctx, s, "салат")
	if err != nil {
		return err
	}
	basis := fmt.Sprint(item["basis"])
	for _, part := range []string{"состав по названным продуктам", "свёкла", "фасоль", "кур", "соус"} {
		if !strings.Contains(strings.ToLower(basis), part) {
			return fmt.Errorf("в составе салата нет «%s»: %s", part, basis)
		}
	}
	if !strings.Contains(basis, "со словами «небольшая") {
		return fmt.Errorf("не видно, от чего убавлена порция: %s", basis)
	}
	if j.before, err = j.figures(ctx, s, "салат", "пирог", "сырник"); err != nil {
		return err
	}
	grams := Num(item["grams"])
	if kcal := j.before["салат"]; grams < 60 || grams > 220 || kcal < 0.8*grams || kcal > 2*grams {
		return fmt.Errorf("салат: %.0f г, %.0f ккал: %s", grams, kcal, basis)
	}
	return nil
}

func (j *judged) moved(ctx context.Context, s *Stack, _ Turn) error {
	now, err := j.figures(ctx, s, "салат", "пирог", "сырник")
	if err != nil {
		return err
	}
	switch {
	case now["пирог"] <= j.before["пирог"]:
		return fmt.Errorf("пирог занижен, а было %.0f, стало %.0f ккал", j.before["пирог"], now["пирог"])
	case now["сырник"] >= j.before["сырник"]:
		return fmt.Errorf("сырники завышены, а было %.0f, стало %.0f ккал", j.before["сырник"], now["сырник"])
	case now["салат"] != j.before["салат"]:
		return fmt.Errorf("о салате он не говорил, а было %.0f, стало %.0f ккал", j.before["салат"], now["салат"])
	}
	return nil
}

func judgedRows() Scenario {
	var day judged
	return Scenario{Name: "салат из названных продуктов и жалоба на две строки", Turns: []TurnSpec{
		{
			Say: "Сегодня\nНебольшая порция салата свекла фасоль курица с йогуртовым соусом\nКусок вишнёвого пирога\nСырники порция",
			Ideal: [][]IdealCall{C("log_meal", `{"kind":"day","date":"сегодня","title":"Еда за сегодня","items":[{"name":"салат свекла фасоль курица с йогуртовым соусом","english":"beet, bean and chicken salad with yogurt dressing","amount":"небольшая порция","group":"vegetables_other"},`+
				`{"name":"вишнёвый пирог","english":"cherry pie","amount":"кусок","group":"sweets"},{"name":"сырники","english":"cottage cheese pancakes","amount":"порция","group":"dairy"}]}`)},
			IdealAnswer: fieldAnswer("answer", "Записал еду за сегодня:"),
			Check:       every(inWords, day.composed),
		},
		{
			Say:         "Пирог явно занижен, а сырники сильно завышены",
			Ideal:       [][]IdealCall{C("revise_meal", `{"items":[{"name":"вишнёвый пирог","verdict":"higher"},{"name":"сырники","verdict":"lower"}]}`)},
			IdealAnswer: fieldAnswer("answer", "Пересчитал пирог и сырники:"),
			Check:       every(inWords, day.moved),
		},
	}}
}
