package portion

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

type englishFoods map[string]Food

func (f englishFoods) Search(_ context.Context, query string, _ int) ([]Food, error) {
	if food, ok := f[query]; ok {
		return []Food{food}, nil
	}
	return nil, nil
}

func stored(t *testing.T, item Item) Item {
	t.Helper()
	est := NewEstimate([]Item{item})
	raw, err := json.Marshal(est)
	if err != nil {
		t.Fatal(err)
	}
	var back Estimate
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	return back.Items[0]
}

func readAgain(reader *Estimator, item Item, r Reading) Item {
	est := NewEstimate([]Item{item})
	est.Reread(0, r, func(line Line) Item { return reader.One(line, nil) }, time.Now())
	return est.Items[0]
}

func TestAMarkFoundLaterWeighsHisWordsAnew(t *testing.T) {
	reader := &Estimator{Tables: loaded(t)}
	label := Reading{Brand: "Choco Boy Чокобой", Label: Label{Pack: 45, Source: "https://choco.example", Sized: true}, Per100: Nutrients{Kcal: 533, Protein: 6, Fat: 27, Carbs: 62}}
	candy := reader.One(Line{Name: "Чокобой", English: "chocolate candy", Amount: "несколько штучек, 1/3 маленькой пачки", Group: "sweets"}, nil)
	if candy.Marked() != "" {
		t.Fatalf("a candy without a brand is marked %q", candy.Marked())
	}
	found := readAgain(reader, stored(t, candy), label)
	if math.Abs(found.Grams.Mid-15) > 0.1 || found.Per100[Kcal] != 533 || found.Marked() != label.Brand {
		t.Errorf("a third of the 45 g pack: %.1f g (%s), %.0f kcal, %q", found.Grams.Mid, found.Basis, found.Per100[Kcal], found.Marked())
	}
	guessed := readAgain(reader, stored(t, candy), Reading{PackGuess: 48})
	if math.Abs(guessed.Grams.Mid-16) > 0.1 || guessed.Evidence != EvidenceUsual || !strings.Contains(guessed.Basis, howPackGuessed) {
		t.Errorf("a third of a pack he did not weigh: %.1f g (%s), %s", guessed.Grams.Mid, guessed.Basis, guessed.Evidence)
	}

	est := NewEstimate([]Item{stored(t, candy)})
	est.EditGrams(0, 20, time.Now())
	est.Reread(0, label, func(line Line) Item { return reader.One(line, nil) }, time.Now())
	if got := est.Items[0]; math.Abs(got.Grams.Mid-20) > 0.1 || got.Per100[Kcal] != 533 {
		t.Errorf("the weight he named is lost: %.1f g (%s), %.0f kcal", got.Grams.Mid, got.Basis, got.Per100[Kcal])
	}
}

func TestANumberBelongsToTheFoodItWasSaidAbout(t *testing.T) {
	const words = "Чокобой несколько штучек 1/3 маленькой пачки\n\n0.3 др пеппер\n\nДоритос 15г\n\nПротеин 45 белка, креатин 5г, клетчатка 10г"
	foods := []string{"Чокобой", "др пеппер", "Доритос", "протеин", "креатин", "клетчатка"}
	tables := loaded(t)
	besides := func(name string) []string {
		return slices.DeleteFunc(slices.Clone(foods), func(food string) bool { return food == name })
	}
	if other, foreign := tables.SaidOfAnother(15, "Чокобой", besides("Чокобой"), words); !foreign || other != "Доритос" {
		t.Errorf("15 g of the chips were given to the candy: %q %v", other, foreign)
	}
	for name, grams := range map[string]float64{"Доритос": 15, "креатин": 5, "клетчатка": 10} {
		if other, foreign := tables.SaidOfAnother(grams, name, besides(name), words); foreign {
			t.Errorf("%s: %.0f g was said about it, not about %q", name, grams, other)
		}
	}
	if other, foreign := tables.SaidOfAnother(200, "Чокобой", besides("Чокобой"), "поставь 200"); foreign {
		t.Errorf("a bare number was given to %q", other)
	}
}

func TestTheSameWordsGiveTheSameRow(t *testing.T) {
	noodles := Food{ID: "n", Name: "Лапша", English: "instant noodles", Per100: Nutrients{Kcal: 250, Protein: 10, Fat: 4.5, Carbs: 41}, Match: 0.97}
	reader := &Estimator{Tables: loaded(t), Foods: englishFoods{"instant noodles": noodles}}
	for _, line := range []Line{
		{Name: "Чокобой", Brand: "ChocoBoy Чокобой", Amount: "несколько штучек 1/3 маленькой пачки", Group: "sweets", Generic: "шоколадное печенье",
			Per100: Nutrients{Kcal: 533, Protein: 6, Fat: 27, Carbs: 62}, Label: Label{Pack: 45, Source: "https://choco.example", Sized: true}},
		{Name: "лапша готовая", English: "instant noodles", Amount: "около 500кк, часть соуса не выпита", Group: "ready_dishes", State: "boiled"},
		{Name: "стрипсы", Amount: "2", Group: "poultry", State: "deep_fried"},
		{Name: "протеин", Amount: "45 белка", Group: "dairy"},
	} {
		first := reader.Estimate(context.Background(), []Line{line}).Items[0]
		again := reader.Estimate(context.Background(), []Line{stored(t, first).Line(Reading{Amount: line.Amount})}).Items[0]
		if math.Abs(again.Grams.Mid-first.Grams.Mid) > 0.1 || again.Origin != first.Origin || again.Basis != first.Basis {
			t.Errorf("%s: %.0f g (%s, %s), read again %.0f g (%s, %s)", line.Name, first.Grams.Mid, first.Basis, first.Origin, again.Grams.Mid, again.Basis, again.Origin)
		}
		for _, k := range []string{Kcal, Protein, Fat, Carbs} {
			if math.Abs(again.Nutrients()[k]-first.Nutrients()[k]) > 0.1 {
				t.Errorf("%s: %s was %.1f, read again %.1f", line.Name, k, first.Nutrients()[k], again.Nutrients()[k])
			}
		}
	}
}

func TestOnlyWhatHeCorrectedChanges(t *testing.T) {
	reader := &Estimator{Tables: loaded(t)}
	choco := reader.One(Line{Name: "Чокобой", Amount: "1/3 маленькой пачки", Group: "sweets", Per100: Nutrients{Kcal: 533, Protein: 6, Fat: 27, Carbs: 62},
		Label: Label{Pack: 45, Source: "https://choco.example", Sized: true}}, nil)
	if math.Abs(choco.Grams.Mid-15) > 0.1 {
		t.Fatalf("a third of a 45 g pack is %.1f g (%s)", choco.Grams.Mid, choco.Basis)
	}
	half := reader.One(stored(t, choco).Line(Reading{Amount: "половина пачки"}), nil)
	if math.Abs(half.Grams.Mid-22.5) > 0.1 || half.Per100[Kcal] != 533 {
		t.Errorf("half of the pack is %.1f g (%s), %.0f kcal per 100 g", half.Grams.Mid, half.Basis, half.Per100[Kcal])
	}

	cake := reader.One(Line{Name: "пп шоколадный торт", English: "chocolate cake", Group: "sweets", Flags: []string{"пп"}}, nil)
	other := readAgain(reader, cake, Reading{Generic: "кекс"})
	if other.Grams != cake.Grams || other.Evidence != cake.Evidence || other.Basis != cake.Basis {
		t.Errorf("another composition turned %.0f g (%s) into %.0f g (%s)", cake.Grams.Mid, cake.Basis, other.Grams.Mid, other.Basis)
	}
	if other.Told == nil || other.Told.English != "" || other.Generic != "кекс" {
		t.Errorf("the wrong composition was kept: %+v", other.Told)
	}
}

func TestHisWordsReplaceTheGuessFromThePhoto(t *testing.T) {
	reader := &Estimator{Tables: loaded(t)}
	rice := reader.One(Line{Name: "рис", Group: "refined_grains", State: "boiled", Guess: 300, GuessLow: 200, GuessHigh: 400}, nil)
	if rice.Evidence != EvidencePhoto {
		t.Fatalf("the photo gave %s", rice.Basis)
	}
	if got := reader.One(rice.Line(Reading{Amount: "маленькая порция"}), nil); got.Evidence == EvidencePhoto || got.Grams.Mid >= rice.Grams.Mid {
		t.Errorf("his small portion is %.0f g (%s)", got.Grams.Mid, got.Basis)
	}
	est := NewEstimate([]Item{rice})
	est.Replace(0, reader.One(rice.Line(Reading{Amount: "120 г"}), nil), time.Now())
	if est.Items[0].Grams.Mid != 120 {
		t.Errorf("120 g is %.0f g", est.Items[0].Grams.Mid)
	}
}

func TestAWeightOfTheNeighbourIsNotTakenForThisFood(t *testing.T) {
	const words = "Вчера я ел\nореховый батончик 40г\nпп кекс с изюмом\nкапучино 0.3\nпротеин 40г + креатин 5г\nкетчуп"
	foods := []string{"ореховый батончик", "пп кекс с изюмом", "капучино", "протеин", "креатин", "кетчуп"}
	tables := loaded(t)
	for _, tc := range []struct {
		name, amount string
		grams        float64
	}{
		{"креатин", "40г", 5}, {"креатин", "протеин 40г + креатин 5г", 5}, {"креатин", "5г", 5},
		{"протеин", "40г", 40}, {"протеин", "протеин 40г + креатин 5г", 40}, {"ореховый батончик", "40г", 40}, {"кетчуп", "40г", 0},
	} {
		others := slices.DeleteFunc(slices.Clone(foods), func(food string) bool { return food == tc.name })
		spoken := tables.Spoken(tc.amount, tc.name, "", others, "", words)
		if got := tables.ParseAmount(spoken).Grams; got != tc.grams {
			t.Errorf("%s «%s»: %q is %.0f g, want %.0f", tc.name, tc.amount, spoken, got, tc.grams)
		}
	}
}
