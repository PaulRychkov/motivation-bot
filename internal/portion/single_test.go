package portion

import (
	"context"
	"testing"
)

func boxOfBars() Label {
	return Label{Title: "Bar 30 г х 5 шт", Pack: 150, Piece: 30, Pieces: 5, Source: "https://bars.example"}
}

func TestABarFromABoxIsOneBar(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	bar := func(amount string, label Label) float64 {
		line := Line{Name: "7 days батончик", Brand: "7DAYS 7 days", Amount: amount, Group: "sweets", Per100: Nutrients{Kcal: 454, Protein: 5, Fat: 22, Carbs: 57}, Label: label}
		return e.Estimate(context.Background(), []Line{line}).Items[0].Grams.Mid
	}
	for amount, want := range map[string]float64{
		"": 30, "батончик": 30, "1 батончик": 30, "один батончик из упаковки": 30, "1 батончик, то есть 1/5 упаковки": 30, "2 батончика": 60, "упаковка": 150,
	} {
		if got := bar(amount, boxOfBars()); got != want {
			t.Errorf("«%s» from a box of five weighs %v g, want %v", amount, got, want)
		}
	}
	unknown := boxOfBars()
	unknown.Piece, unknown.Pieces = 0, 0
	for _, amount := range []string{"", "1 батончик"} {
		if got := bar(amount, unknown); got < 25 || got > 60 {
			t.Errorf("«%s» with an unknown number of bars weighs %v g", amount, got)
		}
	}
	single := Label{Title: "Bar", Pack: 50, Source: "https://bars.example"}
	if got := bar("1 батончик", single); got != 50 {
		t.Errorf("a bar sold alone weighs %v g", got)
	}
}

func TestAnUnbrandedBarIsNotADessertPortion(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	for _, amount := range []string{"", "1 батончик", "1 шт"} {
		if got := e.Estimate(context.Background(), []Line{{Name: "батончик", Amount: amount, Group: "sweets"}}).Items[0].Grams.Mid; got < 25 || got > 60 {
			t.Errorf("«%s»: %v g", amount, got)
		}
	}
}

func TestTheSizeOfFourBars(t *testing.T) {
	tables := loaded(t)
	e := &Estimator{Tables: tables}
	bar := e.Estimate(context.Background(), []Line{{Name: "7 days батончик", Brand: "7DAYS 7 days", Amount: "батончик", Group: "sweets", Per100: Nutrients{Kcal: 454, Protein: 5, Fat: 22, Carbs: 57}, Label: boxOfBars()}}).Items[0]
	meal := []Position{{Name: "кекс с орехами", Grams: 140}, {Name: bar.Name, Grams: bar.Grams.Mid, Basis: bar.Basis}}
	got, err := tables.Compare(meal, 0, Comparison{Name: "батончик", Pieces: 4, Volume: true})
	if err != nil || got.Grams < 90 || got.Grams > 150 {
		t.Errorf("four bars of 30 g are %v g, %v", got.Grams, err)
	}
	cake := e.Estimate(context.Background(), []Line{{Name: "кекс с орехами", Amount: "объём как 4 батончика", Group: "sweets"}}).Items[0]
	if cake.Grams.Mid < 100 || cake.Grams.Mid > 240 {
		t.Errorf("a cake as big as four bars weighs %v g (%s)", cake.Grams.Mid, cake.Basis)
	}
}

func TestAShareOfAPackOfUnknownWeightIsNotAShareOfAPortion(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	line := Line{Name: "хрустелло", Brand: "Hrustello", Group: "sweets", Per100: Nutrients{Kcal: 430, Protein: 4, Fat: 18, Carbs: 63}, Label: Label{Title: "Hrustello", Source: "https://hrustello.example"}}
	usual := e.Estimate(context.Background(), []Line{line}).Items[0].Grams.Mid
	line.Amount = "несколько штучек, 1/3 пачки"
	if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.Grams.Mid < usual*0.7 {
		t.Errorf("a third of an unknown pack became a third of a portion: %v of %v g (%s)", got.Grams.Mid, usual, got.Basis)
	}
	line.Label.Pack = 180
	if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.Grams.Mid != 60 {
		t.Errorf("a third of 180 g is %v g (%s)", got.Grams.Mid, got.Basis)
	}
}

func TestACompositionTakenByItsOwnNameIsSettled(t *testing.T) {
	for name, tc := range map[string]struct {
		row  Position
		want bool
	}{
		"the same food":       {Position{Name: "капучино", Basis: "300 мл; состав из базы блюд: капучино"}, true},
		"a part of a name":    {Position{Name: "кекс с орехами", Basis: "обычная порция, 140 г; состав из базы блюд: кекс"}, false},
		"a page of the brand": {Position{Name: "Др Пеппер", Basis: "300 мл; состав от производителя: https://pepper.example"}, true},
		"another source":      {Position{Name: "бургер", Basis: "обычная порция, 117 г; состав: таблица USDA, Beef"}, false},
	} {
		if tc.row.Settled() != tc.want {
			t.Errorf("%s: settled %v", name, !tc.want)
		}
	}
}
