package portion

import (
	"context"
	"testing"
)

func TestSoMuchForEachIsMultipliedByTheirNumber(t *testing.T) {
	tables := loaded(t)
	for text, want := range map[string]Amount{
		"1 лист на каждый из 2":             {Count: 2},
		"по 2 ложки на каждый блин из трёх": {Count: 6},
		"20 г на каждый из 2":               {Grams: 40},
		"на каждый из двух бутербродов":     {Count: 2},
		"1 на каждый":                       {Count: 1},
		"2 котлеты, каждая по 100 г":        {Grams: 200},
		"2 яйца на каждый день":             {Count: 2},
		"30 ккал на каждый из 3":            {Count: 3, Kcal: 90},
	} {
		if got := tables.ParseAmount(text); got.Count != want.Count || got.Grams != want.Grams || got.Kcal != want.Kcal {
			t.Errorf("%q: got %+v, want %+v", text, got, want)
		}
	}
	for amount, want := range map[string]string{
		"1 лист на каждый":     "1 лист на каждый из 2",
		"1 на каждый из пяти":  "1 на каждый из 2",
		"1 лист":               "1 лист на каждый из 2",
		"на каждый по 1 ложке": "на каждый из 2 по 1 ложке",
	} {
		if got := tables.EachOf(amount, 2); got != want {
			t.Errorf("%q became %q, want %q", amount, got, want)
		}
	}
	if got := tables.EachOf("1 на каждый", 0); got != "1 на каждый" {
		t.Errorf("an unknown number of the main dish: %q", got)
	}
	if !tables.Heard("2 бутерброда с курицей 1 плавленным листом сыра на каждый, огурец", "плавленый сыр", "", "1", []string{"бутерброд с курицей", "огурец"}).Each {
		t.Error("cheese on each sandwich was not heard")
	}
	cheese := Line{Name: "плавленый сыр", Group: "cheese", Amount: "1 на каждый из 2", PieceGuess: 17, Addition: true}
	if item := (&Estimator{Tables: tables}).Estimate(context.Background(), []Line{cheese}).Items[0]; item.Grams.Mid != 34 {
		t.Errorf("two slices of 17 g weigh %v g: %s", item.Grams.Mid, item.Basis)
	}
}
