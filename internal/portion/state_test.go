package portion

import (
	"context"
	"testing"
)

func TestTheNameSaysHowItWasCooked(t *testing.T) {
	for name, want := range map[string]State{
		"картофель фри": StateDeepFried, "картофель жареный во фритюре": StateFried, "яйцо варёное": StateBoiled, "отварная курица": StateBoiled,
		"вареники с картошкой": StateUnknown, "вишнёвое варенье": StateUnknown, "печенье": StateUnknown, "печень тушёная": StateStewed,
		"запечённый лосось": StateBaked, "сырники": StateUnknown, "сырая морковь": StateRaw, "капучино": StateUnknown,
	} {
		if got := StateNamed(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

type fixedCatalogue map[string][]Food

func (c fixedCatalogue) Search(_ context.Context, query string, _ int) ([]Food, error) {
	return c[query], nil
}

func TestAFullNameBeatsAGuessedGroup(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	raw := Food{ID: "sr170026", Name: "Картофель сырой", English: "Potatoes, flesh and skin, raw", Match: 1, Per100: Nutrients{Kcal: 77, Protein: 2, Fat: 0.1, Carbs: 17}}
	e := &Estimator{Tables: tables, Foods: fixedCatalogue{"картофель": {raw}, "картофель фри": {raw}}}
	for _, group := range []string{"refined_grains", "vegetables_other", "ready_dishes", "sweets"} {
		it := e.Estimate(context.Background(), []Line{{Name: "картофель фри", Amount: "маленькая", Group: group}}).Items[0]
		if it.Per100[Kcal] < 220 || it.Per100[Kcal] > 340 || it.Grams.Mid < 80 || it.Grams.Mid > 130 {
			t.Errorf("%s: %.0f г, %.0f ккал/100 г, %s", group, it.Grams.Mid, it.Per100[Kcal], it.Origin)
		}
	}
}
