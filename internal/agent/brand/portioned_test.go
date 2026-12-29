package brand

import "testing"

func TestHundredColumn(t *testing.T) {
	portion := printedFigures{Kcal: 71, Protein: 0.4, Fat: 2.2, Carbs: 12.3, Base: 100}
	text := "Nährwerte pro 100 g pro Portion (16,7 g) Energie 1795 kJ / 427 kcal 300 kJ / 71 kcal Fett 12,9 g 2,2 g Kohlenhydrate 73,6 g 12,3 g Eiweiß 2,5 g 0,4 g Salz 0,02 g"
	whole, ok := hundredColumn(numbersIn(text), portion)
	if !ok || whole.Kcal != 427 || whole.Fat != 12.9 || whole.Carbs != 73.6 || whole.Protein != 2.5 {
		t.Fatalf("столбец на 100 г не найден: %v %+v", ok, whole)
	}
	if _, ok := hundredColumn(numbersIn(text), whole); ok {
		t.Fatal("столбец на 100 г принят за порцию")
	}
	menu := "Бургер 250 г. На 100 г: 240 ккал, белки 12, жиры 11, углеводы 22. На порцию: 600 ккал, белки 30, жиры 27,5, углеводы 55"
	if _, ok := hundredColumn(numbersIn(menu), printedFigures{Kcal: 240, Protein: 12, Fat: 11, Carbs: 22, Base: 100}); ok {
		t.Fatal("большая порция принята за 100 г")
	}
}

func TestClaimWithoutBase(t *testing.T) {
	set := func(v float64) number { return number{Value: v, Set: true} }
	c := claim{URL: "https://shop.example/a", SameProduct: true, Kcal: set(71), Protein: set(0.4), Fat: set(2.2), Carbs: set(12.3), Quote: "71 kcal, fat 2.2, carbs 12.3, protein 0.4 per serving"}
	if _, ok := screen(c); ok {
		t.Fatal("числа без основания приняты за 100 г")
	}
	c.Quote += " (100 g)"
	if _, ok := screen(c); !ok {
		t.Fatal("числа на 100 г отброшены")
	}
}

func TestCountsPieces(t *testing.T) {
	for text, want := range map[string]bool{
		"Стрипсы (16)":                  true,
		"30 г х 16":                     true,
		"16 шт в коробке":               true,
		"Белки 8,2 г, жиры 16 г, 125 г": false,
		"Артикул 16, цена 1 116 руб.":   false,
	} {
		if got := countsPieces(text, 16); got != want {
			t.Errorf("%q: %v, нужно %v", text, got, want)
		}
	}
}
