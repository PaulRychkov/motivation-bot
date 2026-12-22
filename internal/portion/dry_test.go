package portion

import (
	"context"
	"math"
	"testing"
)

type shelfCatalogue map[string][]Food

func (s shelfCatalogue) Search(_ context.Context, query string, _ int) ([]Food, error) {
	return s[query], nil
}

func food(id, name, english string, match, kcal, protein, fat, carbs, water float64) Food {
	return Food{ID: id, Name: name, English: english, Match: match, Per100: Nutrients{Kcal: kcal, Protein: protein, Fat: fat, Carbs: carbs, "water": water}}
}

var concentratesAndDrinks = shelfCatalogue{
	"nut loaf": {{ID: "loaf", Name: "Nut loaf", English: "Nut loaf", Match: 0.7, Per100: Nutrients{Kcal: 390, Protein: 6, Fat: 18, Carbs: 52, AddedSugar: 40}}},
	"протеин": {
		food("95201200", "Сывороточный протеин", "Nutritional powder mix (EAS Whey Protein Powder)", 1, 385, 66.7, 5.1, 17.9, 6.6),
		food("protein-water", "Протеин на воде", "", 0.99, 42, 7.3, 0.6, 2, 89.7),
		food("protein-milk", "Протеин на молоке", "", 0.99, 87, 10.3, 2.3, 6.3, 80),
	},
	"какао": {
		food("11514110", "Какао на молоке", "Hot chocolate / Cocoa, made with dry mix and whole milk", 1, 105, 3.7, 3.3, 15.2, 76.6),
		food("11830150", "Какао-порошок", "Cocoa powder, not reconstituted", 0.99, 228, 19.6, 13.7, 57.9, 3),
	},
	"протеин воде":         {food("protein-water", "Протеин на воде", "", 0.99, 42, 7.3, 0.6, 2, 89.7)},
	"протеиновый коктейль": {food("protein-milk", "Протеин на молоке", "", 1, 87, 10.3, 2.3, 6.3, 80)},
	"какао молоке":         {food("11514110", "Какао на молоке", "Hot chocolate / Cocoa, made with dry mix and whole milk", 1, 105, 3.7, 3.3, 15.2, 76.6)},
	"кофе растворимый":     {food("92103000", "Кофе растворимый", "Coffee, instant, reconstituted", 1, 3, 0.1, 0, 0.6, 99.1)},
	"кофе":                 {food("92101000", "Кофе чёрный", "Coffee, brewed", 1, 1, 0.1, 0, 0, 99.4)},
	"сухое молоко":         {food("11111000", "Молоко 3,2%", "Milk, whole", 0.8, 60, 3.3, 3.2, 4.7, 88.1)},
	"молоко":               {food("11111000", "Молоко 3,2%", "Milk, whole", 1, 60, 3.3, 3.2, 4.7, 88.1)},
}

func weighedOne(t *testing.T, line Line) Item {
	t.Helper()
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	estimator := &Estimator{Tables: tables, Foods: concentratesAndDrinks}
	return estimator.Estimate(context.Background(), []Line{line}).Items[0]
}

func TestADryConcentrateMeasuredDryIsNotTheReadyDrink(t *testing.T) {
	for name, tc := range map[string]struct {
		line                        Line
		grams, per100Least, protein float64
	}{
		"протеин в граммах":          {Line{Name: "протеин", English: "protein powder shake", Amount: "40г", Group: "other"}, 40, 340, 25},
		"протеин в коктейле":         {Line{Name: "протеин", English: "protein shake", Amount: "40 г", Group: "drinks"}, 40, 340, 25},
		"протеин без меры":           {Line{Name: "протеин", English: "protein shake", Group: "drinks"}, 31, 340, 20},
		"сывороточный протеин":       {Line{Name: "сывороточный протеин", English: "whey protein shake", Amount: "40г"}, 40, 340, 25},
		"скуп протеина":              {Line{Name: "протеин", Amount: "1 скуп"}, 31, 340, 20},
		"какао ложкой":               {Line{Name: "какао", English: "cocoa drink", Amount: "1 столовая ложка", Group: "drinks"}, 5, 220, 0.9},
		"какао в граммах":            {Line{Name: "какао", English: "cocoa", Amount: "20г", Group: "drinks"}, 20, 220, 3.5},
		"кофе растворимый в граммах": {Line{Name: "кофе растворимый", English: "instant coffee", Amount: "2 г", Group: "drinks"}, 2, 340, 0},
		"сухое молоко":               {Line{Name: "сухое молоко", English: "dry milk", Amount: "30г", Group: "dairy"}, 30, 480, 7},
		"гейнер":                     {Line{Name: "гейнер", English: "mass gainer shake", Amount: "100г", Group: "drinks"}, 100, 340, 15},
		"клетчатка ложкой":           {Line{Name: "клетчатка", English: "fiber", Amount: "столовая ложка", Addition: true}, 5, 190, 0},
		"псиллиум":                   {Line{Name: "псиллиум", English: "psyllium husk", Amount: "1 столовая ложка", Addition: true}, 5, 190, 0},
	} {
		it := weighedOne(t, tc.line)
		if math.Abs(it.Grams.Mid-tc.grams) > 0.6 || it.Per100[Kcal] < tc.per100Least || it.Nutrients()[Protein] < tc.protein-0.05 {
			t.Errorf("%s: %.1f g, %.0f kcal per 100 g, %.1f g of protein (%s; %s)", name, it.Grams.Mid, it.Per100[Kcal], it.Nutrients()[Protein], it.Basis, it.Origin)
		}
		if water, known := it.Per100["water"]; known && water > 15 {
			t.Errorf("%s: a dry powder is %.0f%% water", name, water)
		}
	}
}

func TestTheSameProductPouredInMillilitresIsTheDrink(t *testing.T) {
	for name, line := range map[string]Line{
		"протеин миллилитрами": {Name: "протеин", English: "protein shake", Amount: "300 мл", Group: "drinks"},
		"протеин на воде":      {Name: "протеин на воде", Amount: "300г"},
		"протеиновый коктейль": {Name: "протеиновый коктейль", Amount: "300 мл"},
		"какао миллилитрами":   {Name: "какао", Amount: "200мл", Group: "drinks"},
		"какао без меры":       {Name: "какао", Group: "drinks"},
		"какао на молоке":      {Name: "какао на молоке", Amount: "20г", Group: "drinks"},
		"кофе миллилитрами":    {Name: "кофе", Amount: "200 мл", Group: "drinks"},
		"кофе стакан":          {Name: "кофе растворимый", Amount: "1 стакан", Group: "drinks"},
		"молоко":               {Name: "молоко", Amount: "200 мл", Group: "dairy"},
		"молоко ложками":       {Name: "молоко", Amount: "2 столовые ложки", Group: "dairy"},
	} {
		if it := weighedOne(t, line); it.Per100[Kcal] > 110 {
			t.Errorf("%s: %.0f kcal per 100 g, a drink was expected (%s; %s)", name, it.Per100[Kcal], it.Basis, it.Origin)
		}
	}
}

func TestSupplementsAreKnownFoodsWithoutInventedCarbs(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"клетчатка", "креатин", "креатин моногидрат", "псиллиум", "гейнер"} {
		if unknown := tables.Unknown(name); len(unknown) != 0 {
			t.Errorf("%q is not in the vocabulary: %v", name, unknown)
		}
	}
	creatine := weighedOne(t, Line{Name: "креатин", Amount: "5г", Group: "other"})
	if creatine.Grams.Mid != 5 || creatine.Kcal() != 0 || creatine.Nutrients()[Carbs] != 0 || creatine.Nutrients()[Protein] != 0 {
		t.Errorf("creatine %.0f g %.1f kcal carbs %.1f protein %.1f", creatine.Grams.Mid, creatine.Kcal(), creatine.Nutrients()[Carbs], creatine.Nutrients()[Protein])
	}
	fibre := weighedOne(t, Line{Name: "клетчатка", Amount: "10г"})
	if fibre.Nutrients()[Fiber] < 7 {
		t.Errorf("10 g of psyllium hold %.1f g of fibre", fibre.Nutrients()[Fiber])
	}
}

func TestOneUnweighedPieceOfPastryIsNeverLessThanThePortion(t *testing.T) {
	for name, tc := range map[string]struct {
		line  Line
		grams float64
	}{
		"пп пирог-кекс, штука":       {Line{Name: "пп пирог-кекс с орехами", Amount: "1", Group: "sweets", Flags: []string{"пп"}}, 140},
		"пп пирог-кекс, без меры":    {Line{Name: "пп пирог-кекс с орехами", Group: "sweets", Flags: []string{"пп"}}, 140},
		"пирог-кекс как выпечка":     {Line{Name: "пирог-кекс с орехами", Amount: "1 шт", Group: "refined_grains"}, 140},
		"пирог-кекс как блюдо":       {Line{Name: "пирог-кекс с орехами", Amount: "1 шт", Group: "ready_dishes"}, 140},
		"пирог-кекс без группы":      {Line{Name: "пирог-кекс с орехами", Amount: "1"}, 140},
		"два кекса":                  {Line{Name: "кекс", Amount: "2", Group: "sweets"}, 280},
		"маленький кекс":             {Line{Name: "маленький кекс", Amount: "1", Group: "sweets"}, 99},
		"кусочек шоколада":           {Line{Name: "кусочек шоколада", Amount: "2", Group: "sweets"}, 15},
		"кусочек торта":              {Line{Name: "кусочек торта", Amount: "1", Group: "sweets"}, 92},
		"конфеты поштучно":           {Line{Name: "конфета", Amount: "2", Group: "sweets"}, 20},
		"эклер крупнее порции":       {Line{Name: "эклер", Amount: "1", Group: "sweets"}, 102},
		"печенье не меньше порции":   {Line{Name: "печенье овсяное", Amount: "2", Group: "sweets"}, 60},
		"штука по весу из сообщения": {Line{Name: "кекс", Amount: "1 шт 40 г", Group: "sweets"}, 40},
	} {
		if it := weighedOne(t, tc.line); math.Abs(it.Grams.Mid-tc.grams) > 1 {
			t.Errorf("%s: %.0f g, want %.0f (%s)", name, it.Grams.Mid, tc.grams, it.Basis)
		}
	}
}

func TestAGroupGuessDoesNotChangeTheCompositionOfAKnownDish(t *testing.T) {
	base := weighedOne(t, Line{Name: "пирог-кекс с орехами", Group: "sweets"})
	for _, group := range []string{"refined_grains", "ready_dishes", "other", ""} {
		it := weighedOne(t, Line{Name: "пирог-кекс с орехами", Group: group})
		if math.Abs(it.Kcal()-base.Kcal()) > base.Kcal()*0.02 {
			t.Errorf("group %q: %.0f kcal against %.0f (%s)", group, it.Kcal(), base.Kcal(), it.Origin)
		}
	}
}

func TestTheWordsOfTheModelDoNotChangeAKnownDish(t *testing.T) {
	for name, group := range map[string]string{"капучино": "dairy", "кофе с молоком": "other"} {
		base := weighedOne(t, Line{Name: name, Amount: "0.3", Group: "drinks"})
		other := weighedOne(t, Line{Name: name, Amount: "0.3", Group: group})
		if math.Abs(other.Kcal()-base.Kcal()) > base.Kcal()*0.05 || base.Grams.Mid < 250 {
			t.Errorf("%s as %s: %.0f g %.0f kcal against %.0f g %.0f kcal", name, group, other.Grams.Mid, other.Kcal(), base.Grams.Mid, base.Kcal())
		}
	}
	base := weighedOne(t, Line{Name: "пп пирог-кекс с орехами", Group: "sweets", Flags: []string{"пп"}})
	for _, english := range []string{"diet pie", "nut loaf", "protein cake with nuts", "cake with raisins and nuts"} {
		it := weighedOne(t, Line{Name: "пп пирог-кекс с орехами", English: english, Group: "sweets", Flags: []string{"пп"}})
		if math.Abs(it.Kcal()-base.Kcal()) > base.Kcal()*0.02 {
			t.Errorf("%q: %.0f kcal against %.0f (%s)", english, it.Kcal(), base.Kcal(), it.Origin)
		}
	}
}

func TestThePPWordChangesTheCompositionNotThePortion(t *testing.T) {
	for _, amount := range []string{"", "1"} {
		plain := weighedOne(t, Line{Name: "пирог-кекс с орехами", Amount: amount, Group: "sweets"})
		light := weighedOne(t, Line{Name: "пп пирог-кекс с орехами", Amount: amount, Group: "sweets", Flags: []string{"пп"}})
		if math.Abs(plain.Grams.Mid-light.Grams.Mid) > 0.01 || light.Nutrients()[Fat] >= plain.Nutrients()[Fat] || light.Kcal() >= plain.Kcal() {
			t.Errorf("%q: plain %.0f g %.0f kcal, пп %.0f g %.0f kcal", amount, plain.Grams.Mid, plain.Kcal(), light.Grams.Mid, light.Kcal())
		}
	}
}
