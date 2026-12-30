package tools

import (
	"slices"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestACountedPieceWithoutAPrintedWeightIsAskedForAsOnePiece(t *testing.T) {
	boxed := models.ProductLabel{Title: "Зорвекс 300 г", Pack: 300, Source: "https://shop.example/zorvex"}
	printed := boxed
	printed.Piece = 12
	for name, c := range map[string]struct {
		item models.MealItem
		most float64
	}{
		"a kind with a known piece": {item: models.MealItem{Name: "конфета", Brand: "Зорвекс", Amount: "2 штуки", Label: boxed}, most: 60},
		"an unknown kind":           {item: models.MealItem{Name: "зорвекс", Brand: "Зорвекс", Amount: "1 штука", Label: boxed}, most: 300},
		"a printed piece":           {item: models.MealItem{Name: "конфета", Brand: "Зорвекс", Amount: "1 штука", Label: printed}},
		"a pack":                    {item: models.MealItem{Name: "конфета", Brand: "Зорвекс", Amount: "1 пачка", Label: boxed}},
		"ordinary food":             {item: models.MealItem{Name: "конфета", Amount: "1 штука"}},
	} {
		row := (&foodRow{item: c.item}).sheetRow()
		if row.Most != c.most || slices.Contains(row.Facts, noPieceWeight) != (c.most > 0) {
			t.Errorf("%s: at most %v g, facts %v", name, row.Most, row.Facts)
		}
	}
}

func TestAProductKeepsThePageItWasRecordedFrom(t *testing.T) {
	const earlier, found = "https://shop.example/zorvex-32", "https://abroad.example/zorvex-25"
	log := func(known *models.KnownDish) (*nutritionist, models.MealItem) {
		k, n := &kitchen{known: map[string]models.KnownDish{}}, &nutritionist{}
		if known != nil {
			k.known["батончик"] = *known
		}
		desk := mealDesk(t, k, n, func(s *Scope) {
			s.Asked, s.Said = "два батончика зорвекс", "два батончика зорвекс"
			s.Brands = shelf{"Зорвекс": {Title: "Zorvex", Kcal: 404, PieceGrams: 25, Source: found}}
		})
		if _, err := do(t, desk, "log_meal", `{"items":[{"name":"батончик","brand":"Зорвекс","amount":"2 штуки"}]}`); err != nil {
			t.Fatal(err)
		}
		return n, k.last().Items[0]
	}
	before := models.KnownDish{Date: "2026-12-12", Said: "1 штука", Brand: "зорвекс", Grams: 32, Kcal: 130,
		Label:     models.ProductLabel{Title: "Зорвекс 32 г", Piece: 32, Source: earlier},
		Appraisal: &models.Appraisal{Grams: 32, Kcal: 406, Protein: 6, Fat: 22, Carbs: 46, FoodFrom: "страница " + earlier, Source: earlier}}
	n, item := log(&before)
	if item.Label.Source != earlier || len(n.sheets) != 1 || !slices.ContainsFunc(n.sheets[0].Rows[0].Facts, func(fact string) bool { return strings.Contains(fact, "штука 32 г") }) {
		t.Errorf("the page of the earlier record is lost: %+v %+v", item.Label, n.sheets)
	}
	if _, item = log(nil); item.Label.Source != found {
		t.Errorf("a new product is not looked up: %+v", item.Label)
	}
	other := before
	other.Brand = "Другая"
	if _, item = log(&other); item.Label.Source != found {
		t.Errorf("a page of another brand is taken: %+v", item.Label)
	}
	shifted := *before.Appraisal
	shifted.FoodFrom = foodShifted
	changed := before
	changed.Appraisal = &shifted
	if _, item = log(&changed); item.Label.Source != found {
		t.Errorf("a composition he changed is called the page: %+v", item.Label)
	}
}
