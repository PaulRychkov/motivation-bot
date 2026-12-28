package portion

import "testing"

func TestAMarkIsRecognisedInTheName(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, said string
		want       bool
	}{
		{"фанты", "фанта", true},
		{"сухарики Бомбар", "ПП бомбар", true},
		{"Севендейс батончик", "Севендейс", true},
		{"бургер с говядиной", "мистер бургер", false},
		{"стрипсы", "Хардис", false},
		{"др Пеппер", "доктор пеппер", true},
		{"сухарики", "ПП бомбар", false},
	} {
		if got := tables.MarkedIn(tc.name, tc.said); got != tc.want {
			t.Errorf("%q in %q: %v", tc.said, tc.name, got)
		}
	}
}

func TestAnAmountThatOnlyRepeatsTheNameSaysNothing(t *testing.T) {
	for _, tc := range []struct {
		amount, name, brand string
		want                bool
	}{
		{"7 days батончик", "батончик 7 Days", "7 Days", true},
		{"Севендейс батончик", "Севендейс батончик", "7 Days Севендейс", true},
		{"2 батончика", "Севендейс батончик", "7 Days Севендейс", false},
		{"пачка доритос", "чипсы", "Doritos доритос", false},
		{"стакан", "стакан фанты", "Fanta фанта", false},
		{"", "фанта", "Fanta", false},
	} {
		if got := OnlyNamed(tc.amount, tc.name, tc.brand); got != tc.want {
			t.Errorf("%q of %q: %v", tc.amount, tc.name, got)
		}
	}
}

func TestTheWordsOfAMarkAreTakenAsHeWroteThem(t *testing.T) {
	for _, tc := range []struct{ text, brand, want string }{
		{"Стакан фанты", "Фанта", "фанты"},
		{"40г доритос", "Доритос", "доритос"},
		{"Капучино 0.3", "Nescafe", ""},
		{"суп", "", ""},
	} {
		if got := WordsOfMark(tc.text, tc.brand); got != tc.want {
			t.Errorf("%q in %q: %q", tc.brand, tc.text, got)
		}
	}
}

func TestAWordThatIsNotAFoodIsAMark(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"кремобон": "кремобон", "батончик сникерс": "сникерс", "йогурт актимель клубничный": "актимель", "чипсы доритос сырные": "доритос", "растишка": "растишка",
		"бешбармак": "", "баурсаки": "", "вартушка с творогом": "", "киш с лососем": "", "боул с тунцом": "", "пахлава": "", "том ям с креветками": "", "сырники со сметаной": "",
		"куриная ножка запечённая": "", "салат греческий": "", "омлет с сыром": "", "тварожок с малиной": "", "батончик протеиновый": "", "картофельное пюре": "", "плов с говядиной": "",
	} {
		if got := tables.MarkByName(name, "съел "+name+" и чай"); got != want {
			t.Errorf("%q: the mark is %q, want %q", name, got, want)
		}
	}
	if got := tables.MarkByName("кремобон", "съел пирожное"); got != "" {
		t.Errorf("a mark he did not write: %q", got)
	}
}

func TestANameWithMoreWordsRefinesTheSameFood(t *testing.T) {
	for _, c := range []struct {
		name, known string
		want        bool
	}{
		{"капучино без сахара", "капучино", true},
		{"котлета куриная с яйцом", "куриная котлета", true},
		{"чай с лимоном", "капучино", false},
		{"котлета", "котлета с макаронами", false},
	} {
		if got := Refines(c.name, c.known); got != c.want {
			t.Errorf("Refines(%q, %q) = %v", c.name, c.known, got)
		}
	}
}
