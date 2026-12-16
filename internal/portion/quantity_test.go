package portion

import (
	"context"
	"math"
	"slices"
	"testing"
)

func TestHalfWordsAreAHalfOfTheNamedThing(t *testing.T) {
	tables := loaded(t)
	for _, c := range []struct {
		text      string
		count, ml float64
		grams     float64
		unit      Unit
		ofPack    bool
	}{
		{"полбанки", 0.5, 0, 0, UnitPack, true},
		{"пол банки", 0.5, 0, 0, UnitPack, true},
		{"полпачки", 0.5, 0, 0, UnitPack, true},
		{"пол-литра", 0, 500, 0, "", false},
		{"поллитра", 0, 500, 0, "", false},
		{"полкило", 0, 0, 500, "", false},
		{"полстакана", 0.5, 0, 0, UnitGlass, false},
		{"полчашки", 0.5, 0, 0, UnitCup, false},
		{"пол чайной ложки", 0.5, 0, 0, UnitTeaspoon, false},
		{"полложки", 0.5, 0, 0, UnitTablespoon, false},
		{"полкуска", 0.5, 0, 0, UnitPiece, false},
	} {
		got := tables.ParseAmount(c.text)
		unitOK := c.unit == "" || got.Unit == c.unit
		if got.Count != c.count || got.ML != c.ml || got.Grams != c.grams || !unitOK || got.OfPack != c.ofPack {
			t.Errorf("%q: got %+v", c.text, got)
		}
	}
	for _, text := range []string{"полный стакан", "полезный салат", "полтора часа"} {
		if got := tables.ParseAmount(text); got.Count == 0.5 || got.ML == 500 {
			t.Errorf("%q was taken for a half: %+v", text, got)
		}
	}
	if got := tables.ParseAmount("полтарелки"); got.Share != 0.5 {
		t.Errorf("half a plate: %+v", got)
	}
}

func TestAShareOfAStatedWeightIsThatShare(t *testing.T) {
	tables := loaded(t)
	for text, want := range map[string]float64{
		"половина от 300 г": 150,
		"1/2 от 300 г":      150,
		"четверть от 200 г": 50,
		"3/4 из 400 г":      300,
		"треть от 300 г":    99.99,
	} {
		if got := tables.ParseAmount(text); math.Abs(got.Grams-want) > 0.01 || got.Share != 1 {
			t.Errorf("%q: got %+v, want %v g", text, got, want)
		}
	}
	if got := tables.ParseAmount("половина от 250 мл"); got.ML != 125 {
		t.Errorf("half of a measure of liquid: %+v", got)
	}
	if got := tables.ParseAmount("четверть пиццы 200 г"); got.Grams != 200 {
		t.Errorf("a weight told next to a share is the weight eaten: %+v", got)
	}
}

func TestNumberWordsAboveTenAreNumbers(t *testing.T) {
	tables := loaded(t)
	for text, want := range map[string]float64{
		"двенадцать":           12,
		"двенадцать яиц":       12,
		"двадцать":             20,
		"двадцать пять":        25,
		"тридцать два":         32,
		"двадцати пяти штук":   25,
		"сто двадцать пять":    125,
		"пятнадцать штук":      15,
		"двенадцать печений":   12,
		"двадцать пять конфет": 25,
	} {
		got := tables.ParseAmount(text)
		if math.Abs(got.Count-want) > 0 && math.Abs(got.Grams-want) > 0 {
			t.Errorf("%q: got %+v, want %v", text, got, want)
		}
	}
	if got := tables.ParseAmount("сто двадцать грамм"); got.Grams != 120 {
		t.Errorf("grams in words: %+v", got)
	}
	if got := tables.ParseAmount("два яйца"); got.Count != 2 {
		t.Errorf("small number words are read as before: %+v", got)
	}
	if got := tables.ParseAmount("пять"); got.Count != 5 {
		t.Errorf("five: %+v", got)
	}
	numbers := tables.Numbers("съел двадцать пять конфет, пол-литра кефира и 1 1/2 булки")
	for _, want := range []float64{25, 0.5, 1.5} {
		if !slices.Contains(numbers, want) {
			t.Errorf("%v is missing among the said numbers %v", want, numbers)
		}
	}
}

func TestAMixedFractionIsOneNumber(t *testing.T) {
	tables := loaded(t)
	for _, c := range []struct {
		text  string
		count float64
		unit  Unit
	}{
		{"1 1/2 стакана", 1.5, UnitGlass},
		{"2 1/2 ч.л.", 2.5, UnitTeaspoon},
		{"1 1/2", 1.5, UnitPiece},
		{"3 3/4 стакана", 3.75, UnitGlass},
	} {
		got := tables.ParseAmount(c.text)
		if got.Count != c.count || got.Unit != c.unit || got.Bare {
			t.Errorf("%q: got %+v", c.text, got)
		}
	}
	if got := tables.ParseAmount("1/2 стакана"); got.Count != 0.5 || got.Unit != UnitGlass {
		t.Errorf("a plain fraction: %+v", got)
	}
}

func TestATeaspoonIsNotATablespoon(t *testing.T) {
	tables := loaded(t)
	for text, want := range map[string]Unit{
		"1 чайная ложка":    UnitTeaspoon,
		"2 чайные ложки":    UnitTeaspoon,
		"3 чайных ложки":    UnitTeaspoon,
		"2 ложки чайные":    UnitTeaspoon,
		"1 ч. л.":           UnitTeaspoon,
		"2 ч.л. сахара":     UnitTeaspoon,
		"1 десертная ложка": UnitDessertSpoon,
		"2 дес. л.":         UnitDessertSpoon,
		"1 столовая ложка":  UnitTablespoon,
		"2 ст. л.":          UnitTablespoon,
		"2 ложки":           UnitTablespoon,
		"пол чайной ложки":  UnitTeaspoon,
	} {
		got := tables.ParseAmount(text)
		if got.Unit != want {
			t.Errorf("%q: unit %q, want %q", text, got.Unit, want)
		}
	}
	for text, want := range map[string]Unit{
		"чайная ложка": UnitTeaspoon, "ч. л.": UnitTeaspoon, "ст. л.": UnitTablespoon, "столовая ложка": UnitTablespoon,
		"десертная ложка": UnitDessertSpoon, "dessert_spoon": UnitDessertSpoon, "": UnitPiece, "штуки": UnitPiece, "упаковка": UnitPack,
	} {
		if got := ParseUnit(text); got != want {
			t.Errorf("ParseUnit(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestShortWordsNeedAnExactOrACaseMatch(t *testing.T) {
	for _, c := range []struct{ a, b string }{
		{"сыр", "сыра"}, {"сыр", "сыром"}, {"сок", "соком"}, {"чай", "чая"}, {"чай", "чаем"}, {"суп", "супа"},
		{"каша", "кашу"}, {"рис", "риса"}, {"яйцо", "яйца"}, {"борщ", "борща"}, {"рыба", "рыбу"}, {"лук", "луком"},
	} {
		if closeness(c.a, c.b) == 0 || closeness(c.b, c.a) == 0 {
			t.Errorf("%s and %s are one word", c.a, c.b)
		}
	}
	for _, c := range []struct{ a, b string }{
		{"сыр", "сырник"}, {"кофе", "кофта"}, {"чай", "чайка"}, {"банк", "банан"}, {"хлеб", "хлебец"},
		{"суп", "супчик"}, {"сок", "сорок"}, {"торт", "тортик"}, {"рис", "рисовый"}, {"мак", "макароны"},
	} {
		if closeness(c.a, c.b) != 0 || closeness(c.b, c.a) != 0 {
			t.Errorf("%s and %s are not one word", c.a, c.b)
		}
	}
	if score := nameScore([]string{"сыр"}, [][]string{{"сырник"}, {"сырники", "творожные"}}); score != 0 {
		t.Errorf("cheese found a curd pancake: %v", score)
	}
	if score := nameScore([]string{"сыром"}, [][]string{{"сыр"}}); score < exactLeast-rounding {
		t.Errorf("cheese in the instrumental case: %v", score)
	}
}

func TestACountBelowOneIsNotRaisedToOne(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	grams := func(line Line) float64 {
		t.Helper()
		item := e.Estimate(context.Background(), []Line{line}).Items[0]
		return item.Grams.Mid
	}
	whole, half := grams(Line{Name: "яйцо куриное", Amount: "1 штука"}), grams(Line{Name: "яйцо куриное", Amount: "0,5 штуки"})
	if whole == 0 || math.Abs(half-whole/2) > 1e-9 {
		t.Errorf("a whole egg %v g, half an egg %v g", whole, half)
	}
	whole, half = grams(Line{Name: "молоко", Group: "dairy", Amount: "1 стакан"}), grams(Line{Name: "молоко", Group: "dairy", Amount: "полстакана"})
	if whole == 0 || math.Abs(half-whole/2) > 1e-9 {
		t.Errorf("a glass %v g, half a glass %v g", whole, half)
	}
	label := Label{Pack: 100, Source: "https://example.test"}
	for amount, want := range map[string]float64{"1 упаковка": 100, "полпачки": 50, "полбанки": 50, "2 пачки": 200} {
		if got := grams(Line{Name: "печенье", Group: "sweets", Amount: amount, Label: label}); got != want {
			t.Errorf("%s of a pack of 100 g weighs %v g, want %v g", amount, got, want)
		}
	}
}

func TestSoupsAndKefirAreToldInLitresToo(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	item := func(name, group, amount string) Item {
		return e.Estimate(context.Background(), []Line{{Name: name, Group: group, Amount: amount}}).Items[0]
	}
	for _, c := range []struct{ name, group string }{{"борщ", "ready_dishes"}, {"кефир", "dairy"}, {"молоко", "dairy"}, {"компот", "drinks"}} {
		got := item(c.name, c.group, "0,5")
		if got.Evidence != EvidenceStated || got.Grams.Mid < 450 || got.Grams.Mid > 600 {
			t.Errorf("%s 0,5 became %v g with evidence %s", c.name, got.Grams.Mid, got.Evidence)
		}
		if got := item(c.name, c.group, "0,5 л"); got.Evidence != EvidenceStated || got.Grams.Mid < 450 || got.Grams.Mid > 600 {
			t.Errorf("%s 0,5 л became %v g", c.name, got.Grams.Mid)
		}
	}
	for _, c := range []struct{ name, group string }{{"гречка отварная", "whole_grains"}, {"мёд", "sweets"}, {"масло оливковое", "oils"}} {
		if got := item(c.name, c.group, "0,5"); got.Evidence == EvidenceStated {
			t.Errorf("%s 0,5 was taken for half a litre: %v g", c.name, got.Grams.Mid)
		}
	}
}

func TestAsYesterdayWithACountCarriesTheFactorOnce(t *testing.T) {
	tables := loaded(t)
	name := "хрустяшки"
	history := lastPortions{DishKey(tables, name): {Grams: 240, Piece: 80}}
	plain := &Estimator{Tables: tables, History: history}
	learned := &Estimator{Tables: tables, History: history, Factors: FactorSet{All: Factor{Log: math.Log(1.5), Weight: 3}}}
	line := Line{Name: name, Amount: "2, как вчера"}
	first, second := plain.One(line, nil), learned.One(line, nil)
	if first.Grams.Mid != 160 || first.Evidence != EvidenceLast {
		t.Fatalf("two pieces of 80 g: %+v %s", first.Grams, first.Evidence)
	}
	if second.Grams.Mid != first.Grams.Mid || second.Factor != 1 {
		t.Errorf("the factor was applied to a portion that already has it: %v g against %v g, factor %v", second.Grams.Mid, first.Grams.Mid, second.Factor)
	}
}
