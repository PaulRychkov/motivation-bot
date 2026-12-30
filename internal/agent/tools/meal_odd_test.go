package tools

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestARowUnlikeTheOtherRecordsOfTheSameFoodIsDoubted(t *testing.T) {
	meal := func(name string, grams, kcal float64) models.DayMeal {
		return models.DayMeal{Lines: []models.MealLine{{Name: name, Grams: grams, Kcal: kcal, Basis: "с этикетки"}}}
	}
	for name, c := range map[string]struct {
		row    models.DayMeal
		others []models.DayMeal
		odd    bool
	}{
		"eight times below the rest": {meal("протеин", 40, 17), []models.DayMeal{meal("протеин", 60, 211), meal("протеин", 58, 203), meal("протеин", 60, 219)}, true},
		"close to the rest":          {meal("капучино", 300, 120), []models.DayMeal{meal("капучино", 300, 83), meal("капучино", 300, 90), meal("капучино", 250, 100)}, false},
		"the rest disagree":          {meal("пирог", 100, 100), []models.DayMeal{meal("пирог", 100, 250), meal("пирог", 100, 420), meal("пирог", 100, 150)}, false},
		"one other record":           {meal("протеин", 40, 17), []models.DayMeal{meal("протеин", 60, 211)}, false},
		"a pinch":                    {meal("креатин", 5, 0), []models.DayMeal{meal("креатин", 5, 9), meal("креатин", 5, 9)}, false},
	} {
		meals := []models.DayMeal{c.row}
		if err := markOdd(meals, append(c.others, c.row)); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(meals[0].Lines[0].Basis, "ошибку записи"); got != c.odd {
			t.Errorf("%s: %q", name, meals[0].Lines[0].Basis)
		}
	}
}
