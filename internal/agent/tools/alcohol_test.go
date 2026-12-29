package tools

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestALabelOfADrinkCarriesItsSpirit(t *testing.T) {
	with := foodArgs{Name: "сидр", Per100: nutrition{Kcal: 43, Carbs: 3.5, Alcohol: 3.7}}
	got, err := with.composition()
	if err != nil || got.Alcohol != 3.7 {
		t.Fatalf("%+v, %v", got, err)
	}
	without := foodArgs{Name: "сидр", Per100: nutrition{Kcal: 43, Carbs: 3.5}}
	if _, err := without.composition(); err == nil || !strings.Contains(err.Error(), "крепость") {
		t.Errorf("the spirit is not asked for: %v", err)
	}
	rum := foodRow{item: models.MealItem{Name: "ром"}}
	if fact := rum.referenceFact(); !strings.Contains(fact, "спирт 33.4") {
		t.Errorf("reference %q", fact)
	}
	label, per100 := labelOf(models.BrandFood{Title: "Сидр", Kcal: 43, Carbs: 3.5, Alcohol: 3.7, Source: "https://example.com"}, false)
	if fact := labelFact(label, per100); !strings.Contains(fact, "спирт 3.7") {
		t.Errorf("label %q", fact)
	}
}
