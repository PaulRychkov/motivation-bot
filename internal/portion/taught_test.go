package portion

import (
	"math"
	"strings"
	"testing"
	"time"
)

func meatballs(t *testing.T, factors FactorSet, history History) Item {
	t.Helper()
	e := &Estimator{Tables: loaded(t), Factors: factors, History: history}
	return e.One(Line{Name: "фрикадельки", Group: "ready_dishes", Per100: Nutrients{Kcal: 180, Protein: 11, Fat: 11, Carbs: 9}}, nil)
}

func TestARowReadAgainTeachesNothing(t *testing.T) {
	now := time.Now()
	learned := FactorSet{Groups: map[Group]Factor{ReadyDishes: {Log: math.Log(1.25)}}}
	item := meatballs(t, learned, nil)
	est := NewEstimate([]Item{item})
	est.Replace(0, item, now)
	if got := est.Contributions(now); len(got) != 0 {
		t.Errorf("a row the bot read again confirmed its own factor: %+v", got)
	}
	if _, ok := NewEstimateHistory([]*Estimate{est}).Last(item.Dish, false); ok {
		t.Error("a row the bot read again became his usual portion")
	}
	if _, err := est.Revise(Revision{Verdict: VerdictHigher}, now); err != nil {
		t.Fatal(err)
	}
	if got := est.Contributions(now); len(got) != 1 {
		t.Errorf("his own word taught %d dishes", len(got))
	}
	est.Replace(0, item, now)
	if got := est.Contributions(now); len(got) != 0 {
		t.Errorf("the row was read again after his word and still teaches: %+v", got)
	}
}

func TestAWordAboutOneFoodTeachesOnlyIt(t *testing.T) {
	e, now := &Estimator{Tables: loaded(t)}, time.Now()
	est := NewEstimate([]Item{e.One(Line{Name: "гречка", Group: "whole_grains"}, nil), e.One(Line{Name: "омлет", Group: "eggs"}, nil)})
	if _, err := est.Revise(Revision{Items: []ItemRevision{{Name: "гречка", Verdict: VerdictLower}}}, now); err != nil {
		t.Fatal(err)
	}
	if got := est.Contributions(now); len(got) != 1 || got[0].Group != WholeGrains {
		t.Errorf("a word about buckwheat taught %+v", got)
	}
}

func TestOneDishDoesNotSpeakForItsWholeGroup(t *testing.T) {
	now := time.Now()
	one := []Contribution{{Dish: "фрикадельки", Group: ReadyDishes, R: 0.54, W: 1, At: now}}
	for i, dish := range []string{"омлет", "рис", "курица", "салат"} {
		one = append(one, Contribution{Dish: dish, Group: []Group{Eggs, WholeGrains, Poultry, VegetablesOther}[i], R: 0.02, W: 1, At: now})
	}
	set := FitFactors(one, now)
	if burger := set.For("бургер", ReadyDishes); burger > 1.15 {
		t.Errorf("meatballs made a burger %.2f times bigger", burger)
	}
	if again := set.For("фрикадельки", ReadyDishes); again < 1.25 {
		t.Errorf("the dish he corrected got only %.2f", again)
	}
	two := append(one, Contribution{Dish: "плов", Group: ReadyDishes, R: 0.5, W: 1, At: now})
	if burger := FitFactors(two, now).For("бургер", ReadyDishes); burger < 1.15 {
		t.Errorf("two dishes of the group taught it only %.2f", burger)
	}
}

func TestAGlassIsAGlassWhateverWasMeasuredBefore(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	juice := func(amount string, history History) Item {
		e.History = history
		return e.One(Line{Name: "сок", Amount: amount, Group: "drinks"}, nil)
	}
	usual := juice("стакан", nil).Grams.Mid
	before := NewEstimateHistory([]*Estimate{NewEstimate([]Item{juice("300 мл", nil)})})
	if got := juice("стакан", before); got.Grams.Mid != usual {
		t.Errorf("a glass is %.0f g (%s), a glass without the past %.0f g", got.Grams.Mid, got.Basis, usual)
	}
	if got := juice("", before); got.Evidence != EvidenceLast {
		t.Errorf("without a word about the amount: %s", got.Basis)
	}
	if got := juice("как вчера", before); got.Evidence != EvidenceLast {
		t.Errorf("the same as yesterday: %s", got.Basis)
	}
}

func TestALabelledFoodIsWeighedAsItsOrdinaryKind(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	line := Line{
		Name: "Хардис маленькая картошка", Brand: "Hardee's Хардис", Amount: "маленькая", Group: "ready_dishes", Generic: "картофель фри",
		Per100: Nutrients{Kcal: 288.7, Protein: 3.1, Fat: 14.4, Carbs: 37.1}, Label: Label{Title: "Fries - Small", Source: "https://fries.example", Sized: true},
	}
	fries := e.One(line, nil)
	if fries.Grams.Mid < 70 || fries.Grams.Mid > 125 {
		t.Errorf("small fries weigh %.0f g (%s)", fries.Grams.Mid, fries.Basis)
	}
	if !strings.Contains(fries.Origin, "fries.example") || fries.Per100[Kcal] != 288.7 {
		t.Errorf("the page lost to the ordinary food: %s, %v kcal", fries.Origin, fries.Per100[Kcal])
	}
	again := e.One(fries.Line(Reading{Amount: "маленькая"}), nil)
	if again.Grams.Mid != fries.Grams.Mid || again.Per100[Kcal] != 288.7 {
		t.Errorf("read again: %.0f g, %v kcal instead of %.0f g", again.Grams.Mid, again.Per100[Kcal], fries.Grams.Mid)
	}
}

func TestTheSizeIsNotTheFood(t *testing.T) {
	for _, tc := range []struct {
		was, now string
		same     bool
	}{
		{"Хардис маленькая картошка маленькая", "Хардис маленький залапенио бургер маленький", false},
		{"Хардис маленткач картошка маленькая", "Хардис маленькая картошка маленькая", true},
		{"бургер с халапеньо маленький", "Хардис маленький бургер халапеньо", true},
		{"Хардис стрипсы", "Хардис", false},
		{"Хардис", "Хардис", true},
	} {
		if got := SameProduct(tc.was, tc.now, "Hardee's Хардис"); got != tc.same {
			t.Errorf("%q and %q: same %v", tc.was, tc.now, got)
		}
	}
	names := []string{"Хардис маленькая картошка", "большой чай", "маленький чай"}
	if i, ok := Named(names, "Хардис маленький бургер"); ok {
		t.Errorf("a burger was taken for %q", names[i])
	}
	if i, ok := Named(names, "маленький чай"); !ok || i != 2 {
		t.Errorf("a small tea was taken for %d, %v", i, ok)
	}
}
