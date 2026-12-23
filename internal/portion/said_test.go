package portion

import (
	"math"
	"strings"
	"testing"
)

func readOne(t *testing.T, line Line) (Item, *Tables) {
	t.Helper()
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	return (&Estimator{Tables: tables}).One(line, nil), tables
}

func TestGramsOfProteinAreProteinNotPowder(t *testing.T) {
	for _, amount := range []string{"45 белка", "45г белка", "45 г белка"} {
		it, _ := readOne(t, Line{Name: "протеин", Amount: amount, Group: "dairy"})
		if got := it.Nutrients()[Protein]; math.Abs(got-45) > 0.5 || it.Grams.Mid < 50 || it.Grams.Mid > 70 {
			t.Errorf("%q: %.1f g of protein in %.1f g (%s)", amount, got, it.Grams.Mid, it.Basis)
		}
	}
	if it, _ := readOne(t, Line{Name: "протеин", Amount: "40г", Group: "other"}); math.Abs(it.Grams.Mid-40) > 0.1 {
		t.Errorf("40 g of powder became %.1f g", it.Grams.Mid)
	}
}

func TestTheSauceHeLeftIsTakenOffTheCaloriesHeNamed(t *testing.T) {
	kcal := func(amount string) float64 {
		it, _ := readOne(t, Line{Name: "лапша быстрого приготовления со вкусом сыра", Amount: amount, Group: "refined_grains"})
		return it.Kcal()
	}
	whole := kcal("около 500кк")
	if math.Abs(whole-500) > 1 {
		t.Fatalf("500 kcal said, %.0f counted", whole)
	}
	part := kcal("около 500кк но нужно вычесть часть соуса который не был выпит")
	all := kcal("около 500кк, соус не выпил")
	if !(all < part && part < whole) || part < 450 {
		t.Errorf("whole %.0f, part of the sauce left %.0f, all of it left %.0f", whole, part, all)
	}
	if got := kcal("около 500кк, соус выпил"); math.Abs(got-500) > 1 {
		t.Errorf("the sauce was drunk, %.0f counted", got)
	}
}

func TestAPepperDrinkIsNotGroundPepper(t *testing.T) {
	for _, name := range []string{"Dr Pepper", "др Пеппер", "газировка"} {
		it, _ := readOne(t, Line{Name: name, Amount: "0.3", Group: "drinks"})
		if it.Grams.Mid < 290 || it.Grams.Mid > 330 {
			t.Errorf("%s: 0.3 l weighs %.0f g", name, it.Grams.Mid)
		}
	}
}

func TestWhatCannotBeEatenIsNamed(t *testing.T) {
	protein, tables := readOne(t, Line{Name: "протеин", Amount: "45г", Group: "other"})
	if wrong := Impossible(tables, []Item{protein}); len(wrong) != 0 {
		t.Fatalf("an ordinary scoop: %v", wrong)
	}
	huge := protein
	huge.Grams, huge.Evidence = NewInterval(600, 0.1), EvidenceCount
	wrong := strings.Join(Impossible(tables, []Item{huge}), "; ")
	if !strings.Contains(wrong, "сухого порошка") || !strings.Contains(wrong, "белка за день") {
		t.Errorf("600 g of powder passed: %q", wrong)
	}
	for _, line := range []Line{
		{Name: "торт шоколадный", Group: "sweets"}, {Name: "капучино", Amount: "0.3", Group: "drinks"}, {Name: "масло сливочное", Amount: "10 г", Group: "oils"},
		{Name: "огурец", Amount: "200 г", Group: "vegetables_other"}, {Name: "креатин", Amount: "5г", Group: "other"}, {Name: "клетчатка", Amount: "10г", Group: "other"}, {Name: "борщ", Group: "ready_dishes"},
	} {
		it, _ := readOne(t, line)
		if wrong := Impossible(tables, []Item{it}); len(wrong) != 0 {
			t.Errorf("%s: %v", line.Name, wrong)
		}
	}
}

func TestAnUnfoundBrandIsCountedAsTheOrdinaryProduct(t *testing.T) {
	it, _ := readOne(t, Line{Name: "Доктор Пеппер", Brand: "Dr Pepper", Generic: "кола", Amount: "0.3", Group: "drinks"})
	n := it.Nutrients()
	if it.Name != "Доктор Пеппер" || n[Kcal] < 100 || n[Kcal] > 150 || n[Protein] > 0.5 || n[Fat] > 0.5 {
		t.Errorf("a soda of an unknown brand: %s %.0f kcal, protein %.1f, fat %.1f (%s)", it.Name, n[Kcal], n[Protein], n[Fat], it.Origin)
	}
}

func TestAWrongCompositionIsTakenFromTheOrdinaryProduct(t *testing.T) {
	burger, tables := readOne(t, Line{Name: "маленький халапеньо бургер", Group: "red_meat", Brand: "Hardee's"})
	reader := &Estimator{Tables: tables}
	fixed := readAgain(reader, burger, Reading{Generic: "бургер с говядиной"})
	n := fixed.Per100
	if fixed.Name != burger.Name || math.Abs(fixed.Grams.Mid-burger.Grams.Mid) > 0.1 || n[Kcal] < 200 || n[Kcal] > 340 || n[Carbs] < 12 {
		t.Errorf("%s: %.0f g, per 100 g %.0f kcal, carbs %.0f (%s)", fixed.Name, fixed.Grams.Mid, n[Kcal], n[Carbs], fixed.Origin)
	}
}
