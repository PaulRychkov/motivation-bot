package portion

import "testing"

func TestOnlyAMeasureWithAUnitIsTakenFromTheWords(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	for amount, want := range map[string]float64{"30 г": 30, "двести грамм": 200, "1/6 от 380 г": 63, "2 по 50 г": 100, "тарелка": 0, "30 г белка": 0, "2 штуки": 0} {
		said, _, found := tables.Measured(Line{Name: "рис", Amount: amount})
		if found != (want > 0) || !near(said.Grams, want, 0.5) {
			t.Errorf("%q: %v %+v", amount, found, said.Grams)
		}
	}
	for amount, want := range map[string]bool{"": true, "150 г": true, "примерно 0,5 л": true, "300 г сырой": false, "вся пачка, 140 г": false, "половина": false} {
		if tables.OnlyMeasure(Line{Name: "рис", Amount: amount}) != want {
			t.Errorf("%q: only a measure %v", amount, !want)
		}
	}
	for name, want := range map[string]bool{"капучино": true, "латте": true, "творог": false} {
		line := Line{Name: name, Amount: "0.3"}
		said, _, found := tables.Measured(line)
		if found != want || want && !near(said.ML, 300, 0.5) {
			t.Errorf("0.3 of %q: %v %+v", name, found, said)
		}
		if tables.OnlyMeasure(line) != want {
			t.Errorf("0.3 of %q is only a measure: %v", name, !want)
		}
	}
	if !tables.Quotes("30 г", "протеин 30г и банан") || tables.Quotes("200 г", "омлет") || tables.Quotes("тарелка", "тарелка супа") {
		t.Error("a measure is his only when the figure is in his words")
	}
}

func TestAnAdditionHeDidNotSayIsDroppedFromTheName(t *testing.T) {
	for _, c := range []struct{ name, said, want string }{
		{"протеин (порошок) с водой", "протеин 30 г", "протеин (порошок)"},
		{"сырники со сметаной", "съел сырников", "сырники"},
		{"каша на молоке", "каша на молоке", "каша на молоке"},
		{"гречка с курицей", "гречку и курицу", "гречка с курицей"},
		{"гречка с курицей", "гречка и куриная грудка", "гречка с курицей"},
		{"кофе с молоком", "выпил латте", "кофе с молоком"},
		{"латте (кофе с молоком)", "латте", "латте (кофе с молоком)"},
		{"с сыром", "бутерброд", "с сыром"},
	} {
		if got := WithoutUnsaid(c.name, c.said); got != c.want {
			t.Errorf("%q told as %q: %q, want %q", c.name, c.said, got, c.want)
		}
	}
}
