package portion

import (
	"context"
	"math"
	"strings"
	"testing"
)

type pantry map[string]Food

func (p pantry) Search(_ context.Context, query string, _ int) ([]Food, error) {
	if food, ok := p[query]; ok {
		return []Food{food}, nil
	}
	return nil, nil
}

var shelves = pantry{
	"кукуруза":  {ID: "75216111", Name: "Кукуруза варёная", Per100: Nutrients{Kcal: 86, Protein: 3.3, Fat: 1.4, Carbs: 18.6}, Match: 1},
	"фасоль":    {ID: "41101000", Name: "Фасоль варёная", Per100: Nutrients{Kcal: 130, Protein: 8.7, Fat: 0.5, Carbs: 23.7}, Match: 1},
	"тунец":     {ID: "26155110", Name: "Тунец консервированный", Per100: Nutrients{Kcal: 116, Protein: 25.5, Fat: 0.8, Carbs: 0}, Match: 1},
	"орехи":     {ID: "42100100", Name: "Орехи", Per100: Nutrients{Kcal: 600, Protein: 17, Fat: 52, Carbs: 21}, Match: 1},
	"майонезом": {ID: "83107000", Name: "Майонез", Per100: Nutrients{Kcal: 680, Protein: 1, Fat: 75, Carbs: 0.6}, Match: 0.88},
}

func TestASaladIsMadeOfWhatHeNamed(t *testing.T) {
	e := &Estimator{Tables: loaded(t), Foods: shelves}
	item := e.Estimate(context.Background(), []Line{{Name: "салат кукуруза фасоль тунец с майонезом", Group: "vegetables_other"}}).Items[0]
	if !strings.HasPrefix(item.Origin, originByContents) {
		t.Fatalf("composition %q", item.Origin)
	}
	for _, part := range []string{"кукуруза", "фасоль", "тунец", "майонез"} {
		if !strings.Contains(strings.ToLower(item.Origin), part) {
			t.Errorf("no %s in %q", part, item.Origin)
		}
	}
	if kcal := item.Per100[Kcal]; kcal < 120 || kcal > 180 {
		t.Errorf("%.0f kcal per 100 g", kcal)
	}
	if item.Grams.Mid < 100 || item.Grams.Mid > 250 {
		t.Errorf("a serving weighs %.0f", item.Grams.Mid)
	}
	if !(Position{Name: item.Name, Basis: item.Basis + "; " + item.Origin}).Settled() {
		t.Error("a composition of named foods may be thrown away for a guess")
	}
}

func TestAnUnknownSauceIsNotLost(t *testing.T) {
	e := &Estimator{Tables: loaded(t), Foods: shelves}
	for name, sauced := range map[string]bool{
		"салат кукуруза фасоль тунец с йогуртовым соусом": true,
		"салат кукуруза фасоль тунец с соусом":            true,
		"салат кукуруза фасоль тунец":                     false,
	} {
		item := e.Estimate(context.Background(), []Line{{Name: name}}).Items[0]
		if !strings.HasPrefix(item.Origin, originByContents) || strings.Contains(item.Origin, averageSauceName) != sauced {
			t.Errorf("%s: %q", name, item.Origin)
		}
	}
}

func TestADenseFoodGoesInASmallerShare(t *testing.T) {
	parts := []ingredient{{per100: Nutrients{Kcal: 50, Fat: 0}}, {per100: Nutrients{Kcal: 600, Fat: 50}}}
	if got := mixed(parts)[Kcal]; math.Abs(got-160) > 1 {
		t.Errorf("%.0f kcal per 100 g, a half of nuts would be 325", got)
	}
}

func TestADishWithItsOwnRowIsNotTakenApart(t *testing.T) {
	e := &Estimator{Tables: loaded(t), Foods: shelves}
	for name, want := range map[string]string{
		"салат из моркови с яблоками": originBase,
		"суп кукуруза фасоль тунец":   "",
		"салат с тунцом":              "",
	} {
		item := e.Estimate(context.Background(), []Line{{Name: name}}).Items[0]
		if strings.HasPrefix(item.Origin, originByContents) || !strings.HasPrefix(item.Origin, want) {
			t.Errorf("%s: %q", name, item.Origin)
		}
	}
}

func TestANamedFoodIsFoundInAnyCase(t *testing.T) {
	e := &Estimator{Tables: loaded(t), Foods: pantry{"грибы": {ID: "75219011", Name: "Грибы варёные", Per100: Nutrients{Kcal: 27, Protein: 3.9, Fat: 0.4, Carbs: 4.1}, Match: 1}}}
	if got, ok := e.ingredient(context.Background(), []string{"грибами"}); !ok || got.name != "Грибы варёные" {
		t.Errorf("%+v, %v", got, ok)
	}
}

func TestASmallServingShowsWhatItIsSmallerThan(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	items := e.Estimate(context.Background(), []Line{{Name: "фрикадельки", Amount: "небольшая порция"}, {Name: "фрикадельки"}}).Items
	usual := number(items[1].Grams.Mid) + " г"
	if small := items[0]; small.Grams.Mid >= items[1].Grams.Mid || !strings.Contains(small.Basis, usual+", со словами «") || !strings.HasSuffix(small.Basis, "— "+number(small.Grams.Mid)+" г") {
		t.Errorf("a small serving says %q, the usual one %q", small.Basis, items[1].Basis)
	}
}
