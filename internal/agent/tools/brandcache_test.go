package tools

import (
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

func TestServingSizesDoNotMakeAnotherProduct(t *testing.T) {
	tables, err := portion.DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	s := Scope{Said: "наггетсы из зорвекса"}
	key := func(name, amount string) string {
		q, _ := s.brandQuery(tables, name, amount, "зорвекс")
		return q.Key()
	}
	if key("ролл с курицей стандартный", "") != key("курицей ролл", "") {
		t.Errorf("%q and %q", key("ролл с курицей стандартный", ""), key("курицей ролл", ""))
	}
	if key("наггетсы", "маленькие") != key("наггетсы", "большая порция") {
		t.Errorf("%q and %q", key("наггетсы", "маленькие"), key("наггетсы", "большая порция"))
	}
	if key("двойной бургер", "") == key("бургер", "") {
		t.Errorf("a double one is taken for the single one: %q", key("бургер", ""))
	}
	if q, _ := s.brandQuery(tables, "наггетсы стандартные", "", "зорвекс"); len(q.Resizing) != 0 {
		t.Errorf("the usual size changes the weight: %q", q.Resizing)
	}
}

func TestAskingToSearchReopensTheRow(t *testing.T) {
	row := foodRow{settled: true, item: models.MealItem{
		Name: "наггетсы", Brand: "Зорвекс", Label: models.ProductLabel{Source: "https://example.com"},
		Appraisal: &models.Appraisal{Grams: 100, Kcal: 200},
	}}
	if err := row.change(models.MealLine{Name: "наггетсы", Grams: 100, Kcal: 200}, rowChange{foodArgs: foodArgs{Search: true}}); err != nil {
		t.Fatal(err)
	}
	if !row.search || row.settled {
		t.Errorf("search=%v settled=%v", row.search, row.settled)
	}
}
