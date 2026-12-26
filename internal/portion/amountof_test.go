package portion

import "testing"

func TestABareFractionOfADrinkIsLitres(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line   Line
		ml     float64
		poured float64
	}{
		{Line{Name: "капучино", Amount: "0.3", Group: "drinks"}, 300, 300},
		{Line{Name: "капучино", Amount: "0.3"}, 300, 300},
		{Line{Name: "капучино", English: "cappuccino 0.3", Amount: "0.3", Group: "dairy"}, 300, 300},
		{Line{Name: "капучино", English: "cappuccino 0.3", Amount: "0.3", Group: "dairy", Brand: "Costa Coffee Коста"}, 300, 300},
		{Line{Name: "латте карамельный", Amount: "0.4", Group: "dairy"}, 400, 400},
		{Line{Name: "творог", Amount: "0.3", Group: "dairy"}, 0, 0},
		{Line{Name: "Dr Pepper", Amount: "0.3", Group: "drinks"}, 300, 300},
		{Line{Name: "сок", Amount: "50мл", Group: "drinks"}, 50, 50},
		{Line{Name: "масло оливковое", Amount: "100мл", Group: "oils"}, 100, 92},
		{Line{Name: "мёд", Amount: "100мл", Group: "sweets"}, 100, 135},
		{Line{Name: "пирог", Amount: "0.5", Group: "sweets"}, 0, 0},
		{Line{Name: "капучино", Group: "drinks"}, 0, 0},
	} {
		if got, poured := tables.AmountOf(tc.line); got.ML != tc.ml || !near(poured, tc.poured, 0.5) {
			t.Errorf("%s %q: %.0f ml, %.0f g, want %.0f ml, %.0f g", tc.line.Name, tc.line.Amount, got.ML, poured, tc.ml, tc.poured)
		}
	}
}
