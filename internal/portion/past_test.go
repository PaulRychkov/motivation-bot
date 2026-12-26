package portion

import (
	"strings"
	"testing"
	"time"
)

func TestARowReadAgainIsNotHisUsualPortion(t *testing.T) {
	now := time.Now()
	item := (&Estimator{Tables: loaded(t)}).One(Line{Name: "фрикадельки", Group: "ready_dishes", Per100: Nutrients{Kcal: 180, Protein: 11, Fat: 11, Carbs: 9}}, nil)
	est := NewEstimate([]Item{item})
	est.Replace(0, item, now)
	if _, ok := NewEstimateHistory([]*Estimate{est}).Last(item.Dish, false); ok || est.Judged(item.Name) {
		t.Error("a row the bot read again became his usual portion")
	}
	if _, err := est.Revise(Revision{Items: []ItemRevision{{Name: "фрикадельки", Verdict: VerdictRight}}}, now); err != nil {
		t.Fatal(err)
	}
	if _, ok := NewEstimateHistory([]*Estimate{est}).Last(item.Dish, false); !ok || !est.Judged(item.Name) {
		t.Error("his own word did not make the row his usual portion")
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
	again := e.One(saidAnew(fries, "маленькая"), nil)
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
