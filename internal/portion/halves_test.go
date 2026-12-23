package portion

import (
	"context"
	"math"
	"slices"
	"testing"
)

func TestAHalfIsHeardBeforeAnyWord(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	pack := Label{Pack: 45, Source: "https://example.test", Sized: true}
	weigh := func(line Line) float64 {
		t.Helper()
		return e.Estimate(context.Background(), []Line{line}).Items[0].Grams.Mid
	}
	for _, c := range []struct {
		name, group, part, full string
		label                   Label
		times                   float64
	}{
		{"чокобой", "sweets", "пол маленькой пачки", "маленькая пачка", pack, 0.5},
		{"чокобой", "sweets", "Пол-пачки", "пачка", pack, 0.5},
		{"чокобой", "sweets", "половина маленькой пачки", "маленькая пачка", pack, 0.5},
		{"чокобой", "sweets", "чуть больше половины пачки", "пачка", pack, 0.5},
		{"чокобой", "sweets", "две с половиной пачки", "пачка", pack, 2.5},
		{"чокобой", "sweets", "2 пачки с половиной", "пачка", pack, 2.5},
		{"банан", "fruit", "полбанана", "1 банан", Label{}, 0.5},
		{"яблоко", "fruit", "пол-яблока", "1 яблоко", Label{}, 0.5},
		{"яблоко", "fruit", "пол большого яблока", "1 большое яблоко", Label{}, 0.5},
		{"котлета", "red_meat", "пол домашней котлеты", "котлета", Label{}, 0.5},
		{"грейпфрут", "fruit", "половина грейпфрута", "1 грейпфрут", Label{}, 0.5},
		{"яйцо", "eggs", "пол яйца", "1 яйцо", Label{}, 0.5},
		{"борщ", "ready_dishes", "пол большой тарелки", "большая тарелка", Label{}, 0.5},
		{"плов", "ready_dishes", "пол небольшой порции", "небольшая порция", Label{}, 0.5},
		{"кефир", "dairy", "половина стакана", "1 стакан", Label{}, 0.5},
		{"кефир", "dairy", "четверть стакана", "1 стакан", Label{}, 0.25},
		{"соль", "other", "половина чайной ложки", "1 чайная ложка", Label{}, 0.5},
		{"мёд", "sweets", "полторы ложки", "1 ложка", Label{}, 1.5},
		{"мёд", "sweets", "2 столовые ложки с половиной", "1 ложка", Label{}, 2.5},
	} {
		full := weigh(Line{Name: c.name, Group: c.group, Amount: c.full, Label: c.label})
		got := weigh(Line{Name: c.name, Group: c.group, Amount: c.part, Label: c.label})
		if full <= 0 || math.Abs(got-full*c.times) > full*0.01 {
			t.Errorf("%s, %q: %v g, %q weighs %v g", c.name, c.part, got, c.full, full)
		}
	}
}

func TestAShareOfAWholeUsesTheWeightOfTheWhole(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	line := Line{Name: "пицца", Group: "ready_dishes", Amount: "пол пиццы", PieceGuess: 600}
	if item := e.Estimate(context.Background(), []Line{line}).Items[0]; item.Grams.Mid != 300 {
		t.Errorf("half of a pizza of 600 g: %v g, %s", item.Grams.Mid, item.Basis)
	}
	for _, amount := range []string{"пол порции", "полтарелки", "половина тарелки"} {
		line := Line{Name: "яйцо", Group: "eggs", Amount: amount}
		if item := e.Estimate(context.Background(), []Line{line}).Items[0]; item.Evidence == EvidenceCount {
			t.Errorf("%q is a part of a serving, not of one piece: %s", amount, item.Basis)
		}
	}
}

func TestAHalfOfAWeighedPackIsHalfOfItsWeight(t *testing.T) {
	tables := loaded(t)
	for text, want := range map[string]float64{
		"пол пачки 200 г":              100,
		"пол маленькой пачки 90 г":     45,
		"половина пачки 200 г":         100,
		"пачка 200 г, съел пол пачки":  100,
		"полпачки, 22 г":               22,
		"половина пачки (100 г)":       100,
		"полбатончика 40 г":            20,
		"половина маленькой банки 330": 165,
	} {
		if got := tables.ParseAmount(text); math.Abs(got.Grams-want) > 0.01 {
			t.Errorf("%q: got %+v, want %v g", text, got, want)
		}
	}
}

func TestWordsThatOnlyStartLikeAHalfAreNotHalves(t *testing.T) {
	tables := loaded(t)
	for _, text := range []string{
		"полный стакан", "полезный салат", "полента", "полба", "полдник", "в пол второго", "полвторого", "полчаса", "пол часа", "полдня",
		"помыл пол и съел яблоко", "вытер пол, съел яблоко", "полуфабрикат", "полосатый арбуз", "полярная треска",
	} {
		if changed, found := tables.halved(text); len(found) != 0 || changed != text {
			t.Errorf("%q became %q", text, changed)
		}
	}
	if got := tables.ParseAmount("2 бутерброда с половиной огурца"); got.Count != 2 {
		t.Errorf("half a cucumber changed the number of sandwiches: %+v", got)
	}
}

func TestAHalfInTheMessageReachesTheRow(t *testing.T) {
	tables := loaded(t)
	message := "2 бутерброда с курицей\nПол маленькой пачки чокобой\nполбанана\nкапучино 0.3"
	for name, want := range map[string]func(Amount) bool{
		"чокобой":  func(a Amount) bool { return a.OfPack && a.Count == 0.5 },
		"банан":    func(a Amount) bool { return a.Share == 0.5 },
		"капучино": func(a Amount) bool { return a.inLitres() == 300 },
	} {
		heard := tables.Heard(message, name, "", "", nil)
		if got := tables.ParseAmount(heard.Amount); !want(got) {
			t.Errorf("%s: %q read as %+v", name, heard.Amount, got)
		}
		if name == "капучино" {
			continue
		}
		if kept := tables.Spoken("пол "+name, name, "", nil, message); kept != "пол "+name {
			t.Errorf("%s: his own half became %q", name, kept)
		}
	}
	if kept := tables.Spoken("полпачки", "чокобой", "", nil, "пачка чокобой"); tables.ParseAmount(kept).Count == 0.5 {
		t.Errorf("a half he never said was kept: %q", kept)
	}
	if numbers := tables.Numbers(message); !slices.Contains(numbers, 0.5) {
		t.Errorf("the half is missing among %v", numbers)
	}
}

func TestWhereItLiesIsNotAFood(t *testing.T) {
	tables := loaded(t)
	for _, name := range []string{"шоколадный торт с какао коржом и шоколадом сверху", "курица с овощами внутри", "мороженое с сиропом отдельно", "котлета вместе с пюре", "рис рядом с рыбой", "полбанана"} {
		if unknown := tables.Unknown(name); len(unknown) != 0 {
			t.Errorf("%q: unknown %v", name, unknown)
		}
	}
	if unknown := tables.Unknown("гурмелло сверху"); !slices.Equal(unknown, []string{"гурмелло"}) {
		t.Errorf("a brand is still unknown: %v", unknown)
	}
}
