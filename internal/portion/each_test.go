package portion

import (
	"context"
	"testing"
)

func TestSoMuchForEachIsMultipliedByTheirNumber(t *testing.T) {
	tables := loaded(t)
	for text, want := range map[string]Amount{
		"1 лист на каждый из 2":                            {Count: 2},
		"по 2 ложки на каждый блин из трёх":                {Count: 6},
		"20 г на каждый из 2":                              {Grams: 40},
		"на каждый из двух бутербродов":                    {Count: 2},
		"1 лист на каждый из 2 бутербродов, всего 2 листа": {Count: 2},
		"1 на каждый, итого три":                           {Count: 3},
		"1 на каждый":                                      {Count: 1},
		"2 котлеты, каждая по 100 г":                       {Grams: 200},
		"2 яйца на каждый день":                            {Count: 2},
		"30 ккал на каждый из 3":                           {Count: 3, Kcal: 90},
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
	single := Line{Name: "плавленый сыр", Group: "cheese", Amount: "1 лист"}
	both := Line{Name: "плавленый сыр", Group: "cheese", Amount: "1 лист на каждый из 2"}
	estimator := &Estimator{Tables: tables}
	if one, two := estimator.One(single, nil), estimator.One(both, nil); one.Grams.Mid <= 0 || two.Grams.Mid != 2*one.Grams.Mid {
		t.Errorf("a slice of unknown weight on each of two: %v g against %v g, %s", two.Grams.Mid, one.Grams.Mid, two.Basis)
	}
	cheese := Line{Name: "плавленый сыр", Group: "cheese", Amount: "1 на каждый из 2", PieceGuess: 17, Addition: true}
	if item := (&Estimator{Tables: tables}).Estimate(context.Background(), []Line{cheese}).Items[0]; item.Grams.Mid != 34 {
		t.Errorf("two slices of 17 g weigh %v g: %s", item.Grams.Mid, item.Basis)
	}
}

func TestWhatLiesOnEachPieceIsNotTheAmountOfTheDish(t *testing.T) {
	tables := loaded(t)
	const sandwich = "бутерброд с курицей"
	for _, tc := range []struct{ amount, name, want string }{
		{"2 бутерброда, на каждый 1 плавленый лист сыра, огурец и лист салата", sandwich, "2 бутерброда"},
		{"2 бутерброда, на каждый 1 плавленый лист сыра, огурец и лист салата, 2 шт", sandwich, "2 бутерброда"},
		{"2 бутерброда с курицей 1 плавленным листом сыра на каждый, огурец и лист салата", sandwich, "2 бутерброда с курицей"},
		{"2 шт, на каждый лист салата", sandwich, "2 шт"},
		{"два, на каждом по ломтику сыра", sandwich, "два"},
		{"2 бутерброда, на каждый 1 лист сыра", "плавленый сыр", "2 бутерброда, на каждый 1 лист сыра"},
		{"2 бутерброда, на каждый по 10 г масла", "масло сливочное", "2 бутерброда, на каждый по 10 г масла"},
		{"1 лист на каждый", "сыр", "1 лист на каждый"},
		{"1 лист на каждый из 2", "сыр", "1 лист на каждый из 2"},
		{"по 2 ложки на каждый блин", "сметана", "по 2 ложки на каждый блин"},
		{"3 пачки, в каждой 20 г", "чипсы", "3 пачки, в каждой 20 г"},
		{"2 порции, в каждой 3 котлеты", "котлета", "2 порции, в каждой 3 котлеты"},
		{"2 яйца на каждый день", "яйцо", "2 яйца на каждый день"},
		{"2 бутерброда", sandwich, "2 бутерброда"},
	} {
		if got := tables.OwnAmount(tc.amount, tc.name); got != tc.want {
			t.Errorf("%s, %q: got %q, want %q", tc.name, tc.amount, got, tc.want)
		}
	}
	if hint := tables.EachOf("2 штуки сыра на каждый", 2); func() bool { _, of, _ := tables.PerEach(hint); return of != 2 }() {
		t.Errorf("the hint is refused by the same rule: %q", hint)
	}
}

func TestASauceNamedAfterADishIsASauce(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	for _, name := range []string{"ПП соус бургер", "соус для шаурмы", "соус болоньезе", "чесночный соус", "соус"} {
		item := e.One(Line{Name: name, Group: "ready_dishes"}, nil)
		if item.Group != Sauces || item.Grams.Mid > 70 {
			t.Errorf("%s: %s, %v g, %s", name, item.Group, item.Grams.Mid, item.Basis)
		}
	}
	for name, want := range map[string]Group{"курица под белым соусом": Poultry, "лапша с соусом терияки": RefinedGrains, "бургер": ReadyDishes} {
		if item := e.One(Line{Name: name, Group: string(want)}, nil); item.Group != want {
			t.Errorf("%s became %s", name, item.Group)
		}
	}
}
