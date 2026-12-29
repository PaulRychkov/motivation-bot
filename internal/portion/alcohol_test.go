package portion

import (
	"math"
	"testing"
)

func TestBorrowedSpiritIsCappedByTheCaloriesGiven(t *testing.T) {
	table := Nutrients{Kcal: 43, Carbs: 3.5, Alcohol: 3.9}
	for name, c := range map[string]struct {
		macros Nutrients
		spirit float64
	}{
		"without alcohol":         {Nutrients{Kcal: 18, Carbs: 4.5}, 0},
		"recorded without spirit": {Nutrients{Kcal: 43, Carbs: 3.5}, 3.9},
		"spirit stated":           {Nutrients{Kcal: 60, Carbs: 3.5, Alcohol: 6.5}, 6.5},
	} {
		if got := borrowedMicros(table, c.macros)[Alcohol]; math.Abs(got-c.spirit) > 0.3 {
			t.Errorf("%s: %v g of spirit, want %v", name, got, c.spirit)
		}
	}
}

func TestTheReferenceCountsSpiritInDrinks(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	for name, spirit := range map[string]float64{"ром": 33.4, "водка": 33.4, "красное вино": 10.6, "пиво": 3.9, "ликёр": 29.8, "алкогольный коктейль": 8.3} {
		dish, found := tables.Reference(name)
		if !found || dish.Per100[Alcohol] != spirit {
			t.Errorf("%s: %q with %v g of spirit, want %v", name, dish.NameRU, dish.Per100[Alcohol], spirit)
		}
	}
	for _, name := range []string{"безалкогольное пиво", "безалкогольное вино", "молочный коктейль", "коктейль"} {
		if dish, found := tables.Reference(name); found && dish.Per100[Alcohol] > 0 {
			t.Errorf("%s is taken for %q with spirit", name, dish.NameRU)
		}
	}
	for _, dish := range tables.Dishes {
		if dish.Per100[Alcohol] > 0 && !dish.Per100.EnergyConsistent() {
			t.Errorf("%s: %v kcal do not come from its macros and spirit", dish.NameRU, dish.Per100[Kcal])
		}
	}
}
