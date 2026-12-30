package tools

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestARepeatedEstimateThatAgreesLeavesTheNumberAlone(t *testing.T) {
	for name, c := range map[string]struct {
		grams, kcal, want float64
		note              bool
	}{
		"close":        {170, 260, 150, true},
		"far":          {260, 250, 260, false},
		"another food": {150, 400, 150, false},
	} {
		t.Run(name, func(t *testing.T) {
			k := dinner()
			desk := mealDesk(t, k, &nutritionist{give: func(appraise.Row) appraise.Portion {
				return appraise.Portion{Appraisal: models.Appraisal{Grams: c.grams, Kcal: c.kcal, Protein: 4, Fat: 12, Carbs: 32, Why: "кусок кофейни"}}
			}}, func(s *Scope) { s.Asked = "проверь штрудель" })
			out, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"of":"штрудель","recheck":true}]}`)
			if err != nil {
				t.Fatal(err)
			}
			got := k.last().Items[0].Appraisal
			if got.Grams != c.want || strings.Contains(out, "число оставлено: штрудель") != c.note || c.note && got.Kcal != 250 {
				t.Errorf("%+v\n%s", got, out)
			}
		})
	}
}

func TestADirectionMovesTheNumberEvenWhenItIsClose(t *testing.T) {
	k := dinner()
	desk := mealDesk(t, k, &nutritionist{give: func(appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 130, Kcal: 250, Protein: 4, Fat: 12, Carbs: 32, Why: "кусок кофейни"}}
	}}, func(s *Scope) { s.Asked = "должно быть меньше" })
	if _, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"of":"штрудель","direction":"less"}]}`); err != nil {
		t.Fatal(err)
	}
	if got := k.last().Items[0].Appraisal.Grams; got != 130 {
		t.Errorf("%.0f г", got)
	}
}

func TestABrandWordInTheNameIsSpelledTheWayHeWroteIt(t *testing.T) {
	for _, c := range []struct{ name, brand, said, want string }{
		{"крембон", "Crembo", "Омлет\nКремобон\nКапучино", "кремобон"},
		{"кекс шоколадный", "7 Days", "кекс севендейс шоколадный", "кекс шоколадный"},
		{"бургер с халапеньо", "Hardee's", "Хардис бургер залапенио", "бургер с халапеньо"},
		{"крембон", "", "Кремобон", "крембон"},
	} {
		if got := (Scope{Asked: c.said}).asHeCalls(c.name, c.brand); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAWordThatIsNoKnownFoodIsLookedUpAsABrand(t *testing.T) {
	for _, c := range []struct{ name, given, said, mark, called string }{
		{"крембон", "", "Омлет с цветной капустой\nКремобон\nКапучино 0.3 без сахара", "кремобон", "кремобон"},
		{"чипсы доритос", "", "чипсы доритос", "", "чипсы доритос"},
		{"омлет с цветной капустой", "", "Омлет с цветной капустой", "", "омлет с цветной капустой"},
		{"гурмелло", "", "что-то сладкое", "", "гурмелло"},
		{"гурмелло", "Зорвекс", "гурмелло маленькая упаковка", "гурмелло", "гурмелло"},
		{"гурмелло", "Zorvex", "гурмелло от зорвекс", "Zorvex", "гурмелло"},
		{"кола", "Coca-Cola", "стакан колы", "Coca-Cola", "кола"},
		{"капучино", "Пармалат", "Капучино 0.3", "", "капучино"},
		{"стрипсы", "KFC", "стрипсы кфс", "KFC", "стрипсы"},
	} {
		s := Scope{Asked: c.said}
		row, err := s.newRow(foodArgs{Name: c.name, Brand: c.given})
		if err != nil || row.item.Brand != c.mark || row.item.Name != c.called {
			t.Errorf("%s: %q %q %v", c.name, row.item.Brand, row.item.Name, err)
		}
	}
}

func TestTheAppraiserIsToldWhatOnePieceAndTheUsualDishAre(t *testing.T) {
	n := &nutritionist{}
	desk := mealDesk(t, &kitchen{}, n, func(s *Scope) { s.Asked = "3 чипсины начос, капучино без сахара" })
	if _, err := do(t, desk, "log_meal", `{"items":[{"name":"начос чипсы","amount":"3 чипсины"},{"name":"капучино без сахара"}]}`); err != nil {
		t.Fatal(err)
	}
	rows := n.sheets[0].Rows
	contains(t, strings.Join(rows[0].Facts, "\n"), "одна штука, «начос чипс», весит 2–4 г")
	contains(t, strings.Join(rows[1].Facts, "\n"), "справочник, «капучино»", "про «без сахара» в нём не сказано")
}

func TestTheCardIsNotRetoldAsARuleToTheJudge(t *testing.T) {
	desk := mealDesk(t, &kitchen{}, &nutritionist{}, func(s *Scope) { s.Asked = "борщ" })
	out, err := do(t, desk, "log_meal", `{"items":[{"name":"борщ"}]}`)
	if err != nil || !ShowsCard(out) || strings.Contains(CardSeen(out), "готово") || !strings.HasSuffix(CardSeen(out), cardSeen) {
		t.Fatalf("%v\n%s", err, CardSeen(out))
	}
	if CardSeen("Удалена целиком") != "Удалена целиком" || ShowsCard("Удалена целиком") {
		t.Error("a result without a card stays as it is")
	}
}
