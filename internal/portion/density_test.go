package portion

import "testing"

func defaultTables(t *testing.T) *Tables {
	t.Helper()
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	return tables
}

func TestDensityComesFromTheTableByName(t *testing.T) {
	tables := defaultTables(t)
	d := tables.Density([]string{"Гречка варёная"}, WholeGrains, StateBoiled, KindBulk)
	if d.Origin != originTable || d.GramsPerML != 0.72 || d.Row == nil || d.LogSigma != tableDensitySigma {
		t.Errorf("buckwheat: %+v", d)
	}
	milk := tables.Density([]string{"Молоко"}, Dairy, StateUnknown, KindLiquid)
	if milk.Origin != originTable || milk.GramsPerML != 1.03 {
		t.Errorf("milk: %+v", milk)
	}
}

func TestDensityOfAnotherKindIsLessSure(t *testing.T) {
	tables := defaultTables(t)
	same := tables.Density([]string{"Молоко"}, Dairy, StateUnknown, KindLiquid)
	other := tables.Density([]string{"Молоко"}, Dairy, StateUnknown, KindBulk)
	if other.Origin != originTable || other.LogSigma <= same.LogSigma {
		t.Errorf("same kind %+v, other kind %+v", same, other)
	}
}

func TestAnUnknownFoodGetsAGroupOrKindDensity(t *testing.T) {
	tables := defaultTables(t)
	d := tables.Density([]string{"неведомая штука"}, Fruit, StateUnknown, KindSolid)
	if d.Origin == originTable || d.GramsPerML <= 0 || d.LogSigma < groupDensitySigma {
		t.Errorf("unknown food: %+v", d)
	}
}

func TestUnitsAndMeasures(t *testing.T) {
	tables := defaultTables(t)
	cases := map[Unit]float64{UnitTeaspoon: 5, UnitDessertSpoon: 10, UnitTablespoon: 15}
	for unit, want := range cases {
		if got, ok := tables.MeasureML(unit); !ok || got != want {
			t.Errorf("%s: %v %v", unit, got, ok)
		}
	}
	if grams, ok := tables.UnitGrams([]string{"яйцо с2"}, UnitPiece); !ok || grams != 50 {
		t.Errorf("egg C2: %v %v", grams, ok)
	}
	if _, ok := tables.UnitGrams([]string{"неведомая штука"}, UnitPiece); ok {
		t.Error("an unknown food has a piece weight")
	}
}

func TestReferenceObjectsHaveRealSizes(t *testing.T) {
	tables := defaultTables(t)
	card, ok := tables.ReferenceBounds("card", "банковская карта", "length")
	if !ok || !card.Fixed() || card.TypicalMM != 85.6 {
		t.Errorf("card: %+v %v", card, ok)
	}
	plate, ok := tables.ReferenceBounds("plate", "обеденная тарелка", "diameter")
	if !ok || plate.Fixed() || plate.TypicalMM != 260 || plate.MinMM >= plate.TypicalMM || plate.MaxMM <= plate.TypicalMM {
		t.Errorf("plate: %+v %v", plate, ok)
	}
	if _, ok := tables.ReferenceBounds("spaceship", "корабль", ""); ok {
		t.Error("an unknown kind has bounds")
	}
}
