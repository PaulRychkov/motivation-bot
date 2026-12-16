package portion

import (
	"slices"
	"testing"
)

func TestQuantitiesTheModelLostAreReadFromTheMessage(t *testing.T) {
	tables := loaded(t)
	message := "Какао 0.4 без сахара\n2 вафли гурмелло 25г\nнемного тушёной капусты + 1 котлета паровая\n1 пирожок как вчера\nплов с бараниной пп"
	for _, c := range []struct {
		name, brand, amount string
		check               func(Amount) bool
		flags               []string
	}{
		{"какао", "", "", func(a Amount) bool { return a.inLitres() == 400 }, []string{"без сахара"}},
		{"тушёная капуста", "", "", func(a Amount) bool { return a.Sizing.Scale == 0.5 }, nil},
		{"пирожок", "", "1", func(a Amount) bool { return a.Count == 1 && a.Sizing.Same }, nil},
		{"вафли", "Gurmello гурмелло", "2", func(a Amount) bool { return a.Count == 2 && !a.Sizing.Same }, nil},
		{"плов с бараниной", "", "", func(a Amount) bool { return !a.told() }, []string{"пп"}},
		{"борщ", "", "", func(a Amount) bool { return !a.told() }, nil},
	} {
		heard := tables.Heard(message, c.name, c.brand, c.amount, nil)
		if got := tables.ParseAmount(heard.Amount); !c.check(got) {
			t.Errorf("%s: %q read as %+v", c.name, heard.Amount, got)
		}
		if !slices.Equal(heard.Flags, c.flags) {
			t.Errorf("%s: flags %q, want %q", c.name, heard.Flags, c.flags)
		}
	}
}

func TestClockTimesAndDatesAreNeverQuantities(t *testing.T) {
	tables := loaded(t)
	for message, name := range map[string]string{
		"в 13:00 пообедал супом":             "суп",
		"в 9:05 съел кашу":                   "каша",
		"в 19.30 ужин: плов":                 "плов",
		"в 8 утра выпил чай":                 "чай",
		"в 13 пообедал супом":                "суп",
		"после 20 съел творог":               "творог",
		"около 14 часов обед, борщ":          "борщ",
		"16.12 съел кашу":                    "каша",
		"съел кашу 16.12.2026":               "каша",
		"12 декабря ужинал пловом":           "плов",
		"15 числа ел борщ":                   "борщ",
		"в 2026 году на ужин был плов":       "плов",
		"в 23:40 выпил кефир":                "кефир",
		"вчера в 7 вечера съел гречку":       "гречка",
		"в 22:15 съел творог с ягодами":      "творог",
		"съел яичницу в 08:30, потом кашу":   "яичница",
		"завтрак 05.12 в 09:00: овсянка":     "овсянка",
		"в понедельник в 12:30 пообедал рис": "рис",
	} {
		heard := tables.Heard(message, name, "", "", nil)
		if got := tables.ParseAmount(heard.Amount); got.told() {
			t.Errorf("%q: %q became the amount %+v", message, heard.Amount, got)
		}
	}
	heard := tables.Heard("в 13:00 выпил кефир 0,5", "кефир", "", "", nil)
	if got := tables.ParseAmount(heard.Amount); got.Count != 0.5 {
		t.Errorf("a decimal next to a time was lost: %q read as %+v", heard.Amount, got)
	}
	heard = tables.Heard("с 12.12 по 14.12 ел гречку 150 г", "гречка", "", "", nil)
	if got := tables.ParseAmount(heard.Amount); got.Grams != 150 {
		t.Errorf("grams next to dates were lost: %q read as %+v", heard.Amount, got)
	}
}

func TestWhatBelongsToTheNeighbourStaysWithIt(t *testing.T) {
	tables := loaded(t)
	grams := func(message, name string, others ...string) float64 {
		heard := tables.Heard(message, name, "", "", others)
		return tables.ParseAmount(heard.Amount).Grams
	}
	if got := grams("курицу 150 г с гречкой", "курица", "гречка"); got != 150 {
		t.Errorf("the chicken got %v g", got)
	}
	if got := grams("курицу 150 г с гречкой", "гречка", "курица"); got != 0 {
		t.Errorf("the buckwheat took %v g from the chicken", got)
	}
	if got := grams("гречка 100 г, курица 150 г", "гречка", "курица"); got != 100 {
		t.Errorf("the buckwheat got %v g", got)
	}
	if got := grams("гречка 100 г курица 150 г", "курица", "гречка"); got != 150 {
		t.Errorf("without a separator the chicken got %v g", got)
	}
	if got := grams("гречка 100 г курица 150 г", "гречка", "курица"); got != 0 {
		t.Errorf("without a separator the amount between two names is nobody's: %v g", got)
	}
	tea := tables.Heard("чай без сахара с печеньем", "чай", "", "", []string{"печенье"})
	if !slices.Equal(tea.Flags, []string{"без сахара"}) {
		t.Errorf("tea flags %q", tea.Flags)
	}
	cookie := tables.Heard("чай без сахара с печеньем", "печенье", "", "", []string{"чай"})
	if len(cookie.Flags) != 0 {
		t.Errorf("the cookie took the flags of the tea: %q", cookie.Flags)
	}
	sugar := tables.Heard("кофе с 2 ложками сахара", "сахар", "", "", []string{"кофе"})
	if got := tables.ParseAmount(sugar.Amount); got.Count != 2 {
		t.Errorf("the spoons of sugar: %q read as %+v", sugar.Amount, got)
	}
	if got := grams("плов 200 г и чай", "плов", "чай"); got != 200 {
		t.Errorf("an amount before the conjunction: %v g", got)
	}
}
