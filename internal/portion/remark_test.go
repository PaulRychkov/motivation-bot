package portion

import (
	"slices"
	"testing"
)

func TestTheCardSaysWhatWasNotFoundAndWhatDiffersFromThePage(t *testing.T) {
	page := Label{Title: "Зорвекс 50 г", Piece: 50, Source: "https://shop.example/zorvex"}
	row := func(name, brand string, label Label, per100, kcal float64, from string) Item {
		line := Line{Name: name, Brand: brand, Label: label, Appraisal: &Appraisal{Grams: 50, Kcal: kcal, Weighed: true, FoodFrom: from}}
		if per100 > 0 {
			line.Per100 = Nutrients{Kcal: per100}
		}
		return Item{Name: name, Grams: NewInterval(50, sigmaStated), Per100: Nutrients{Kcal: kcal}, Told: &line}
	}
	bar := row("батончик", "Зорвекс", page, 500, 500, "страница https://shop.example/zorvex, названные им числа — с его слов")
	bar.Grams, bar.Told.Appraisal.Named = NewInterval(20, sigmaStated), []string{Kcal}
	pack := row("вафля", "Зорвекс", Label{Pack: 50, Source: "https://shop.example/wafer"}, 500, 500, "страница https://shop.example/wafer")
	pack.Grams, pack.Told.Appraisal.Named, pack.Told.Appraisal.WholeOne = NewInterval(20, sigmaStated), []string{Kcal}, 50
	flakes := row("хлопья", "Зорвекс", Label{Pack: 500, Source: "https://shop.example/flakes"}, 500, 500, "страница https://shop.example/flakes")
	flakes.Told.Appraisal.Named = []string{Kcal}
	coffee := row("капучино", "", Label{}, 0, 40, FoodGuess)
	coffee.Told.Cafe = true
	got := Remarks([]Item{
		row("зорвекс", "Зорвекс", page, 500, 200, "страница https://shop.example/zorvex"),
		row("зорвекс мини", "Зорвекс", page, 500, 480, "страница https://shop.example/zorvex"),
		row("бургер", "Бургерная", Label{}, 0, 240, FoodGuess),
		row("соус", "Бургерная", Label{}, 0, 320, FoodGuess),
		row("бургер из записи", "Бургерная", Label{}, 0, 240, "прежняя запись 12.12 (сб)"),
		row("гречка", "", Label{}, 0, 110, FoodGuess),
		coffee,
		bar,
		pack,
		flakes,
	})
	want := []string{
		"«зорвекс»: на странице продукта 500 ккал на 100 г, я взял 200.",
		"«батончик»: записал 100 ккал, как ты сказал; по странице продукта одна штука — 50 г и 250 ккал.",
		"«вафля»: записал 100 ккал, как ты сказал; по странице продукта одна штука — 50 г и 250 ккал.",
		"Страницу с составом не нашёл, калории прикинул сам: бургер, соус.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
