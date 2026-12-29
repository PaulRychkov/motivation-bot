package tools

import (
	"slices"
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
