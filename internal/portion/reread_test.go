package portion

import (
	"context"
	"encoding/json"
	"math"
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
		again := reader.Estimate(context.Background(), []Line{stored(t, first).Line(line.Amount, "")}).Items[0]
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
	half := reader.One(stored(t, choco).Line("половина пачки", ""), nil)
	if math.Abs(half.Grams.Mid-22.5) > 0.1 || half.Per100[Kcal] != 533 {
		t.Errorf("half of the pack is %.1f g (%s), %.0f kcal per 100 g", half.Grams.Mid, half.Basis, half.Per100[Kcal])
	}

	cake := reader.One(Line{Name: "пп шоколадный торт", English: "chocolate cake", Group: "sweets", Flags: []string{"пп"}}, nil)
	other := reader.One(cake.Line("", "кекс"), nil).WeighedAs(cake)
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
	if got := reader.One(rice.Line("маленькая порция", ""), nil); got.Evidence == EvidencePhoto || got.Grams.Mid >= rice.Grams.Mid {
		t.Errorf("his small portion is %.0f g (%s)", got.Grams.Mid, got.Basis)
	}
	est := NewEstimate([]Item{rice})
	est.Replace(0, reader.One(rice.Line("120 г", ""), nil), time.Now())
	if est.Items[0].Grams.Mid != 120 {
		t.Errorf("120 g is %.0f g", est.Items[0].Grams.Mid)
	}
}
