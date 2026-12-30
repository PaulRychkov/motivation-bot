package portion

import (
	"context"
	"slices"
	"testing"
)

func loaded(t *testing.T) *Tables {
	t.Helper()
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	return tables
}

func texts(forms []wording) []string {
	out := make([]string, len(forms))
	for i, f := range forms {
		out[i] = f.text()
	}
	return out
}

func TestANameIsShortenedToItsHead(t *testing.T) {
	tables := loaded(t)
	for name, want := range map[string][]string{
		"борщ с фасолью и сметаной": {"борщ фасолью сметаной", "борщ фасолью", "борщ"},
		"тыквенный кекс":            {"тыквенный кекс", "кекс"},
		"гуляш говяжий":             {"гуляш говяжий", "гуляш"},
		"оладьи из печени":          {"оладьи печени", "оладьи", "печени"},
	} {
		if got := texts(tables.wordings(name, "")); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := tables.wordings("Гурмелло малиновый", "гурмелло"); len(got) != 0 {
		t.Errorf("an adjective left from a brand became a food: %q", texts(got))
	}
}

func TestAGarnishWithMeatIsTwoLines(t *testing.T) {
	tables := loaded(t)
	named := func(line Line) []string {
		var out []string
		for _, l := range tables.Split(line) {
			out = append(out, l.Name)
		}
		return out
	}
	for _, c := range []struct {
		line Line
		want []string
	}{
		{Line{Name: "рис с говядиной"}, []string{"рис", "говядина"}},
		{Line{Name: "рис с рыбой под сырным соусом"}, []string{"рис", "рыба под сырным соусом"}},
		{Line{Name: "рис с кукурузой и индейкой"}, []string{"рис с кукурузой", "индейка"}},
		{Line{Name: "рис с кукурузой"}, []string{"рис с кукурузой"}},
		{Line{Name: "рис с говядиной", Amount: "320 г"}, []string{"рис с говядиной"}},
		{Line{Name: "салат с курицей"}, []string{"салат с курицей"}},
		{Line{Name: "рис с говядиной", Brand: "Krokko"}, []string{"рис с говядиной"}},
	} {
		if got := named(c.line); !slices.Equal(got, c.want) {
			t.Errorf("%+v became %q, want %q", c.line, got, c.want)
		}
	}
}

func TestOrdinaryWordsAreKnownInAnyForm(t *testing.T) {
	tables := loaded(t)
	for _, name := range []string{"пирожок с капустой и грибами", "морс из смородины", "каша с семечками", "бутерброд с икрой", "печёночный паштет на тосте"} {
		if got := tables.Unknown(name); len(got) != 0 {
			t.Errorf("%s: unknown %q", name, got)
		}
	}
	for _, name := range []string{"рис с яйцами", "солёные огурцы", "два яйца", "стакан сока", "курицей", "пирожками", "тыквенными семечками", "острых перцев"} {
		if got := tables.Unknown(name); len(got) != 0 {
			t.Errorf("%s: unknown %q", name, got)
		}
	}
	for _, name := range []string{"булмакс", "гречмания", "сокдей", "Супрема"} {
		if tables.Generic(name) {
			t.Errorf("%s is taken for an ordinary word", name)
		}
	}
	if got := tables.Unknown("Гурмелло вишнёвое и печенье Krokko"); !slices.Equal(got, []string{"гурмелло", "krokko"}) {
		t.Errorf("brands %q", got)
	}
}

func TestOnlyAHeadWordThatIsNoFoodIsUnfamiliar(t *testing.T) {
	tables := loaded(t)
	for name, want := range map[string]string{
		"вишнёвый гурмелло 65 г": "гурмелло", "печенье Krokko": "", "чахохбили": "", "курица кубиками": "", "странный салат из моркови": "", "": "",
	} {
		if got := tables.Unfamiliar(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

type plainCatalogue []Food

func (c plainCatalogue) Search(context.Context, string, int) ([]Food, error) {
	return slices.Clone(c), nil
}

func TestASauceFromTheTableIsNotASalad(t *testing.T) {
	e := &Estimator{Tables: loaded(t), Foods: plainCatalogue{{ID: "83100100", Name: "Salad dressing", Per100: Nutrients{Kcal: 400, Fat: 40, Carbs: 8, Protein: 1}, Match: 1}}}
	item := e.Estimate(context.Background(), []Line{{Name: "салат редис и руккола", English: "radish arugula salad", Group: "vegetables_other"}}).Items[0]
	if item.FoodID != "" || item.Per100[Kcal] > 150 {
		t.Errorf("the salad became %+v", item)
	}
	if item = e.Estimate(context.Background(), []Line{{Name: "заправка для зелени", Group: "sauces"}}).Items[0]; item.FoodID == "" {
		t.Errorf("the dressing is not found: %+v", item)
	}
}

func TestAWordOfCookingMayBelongToTheName(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	items := e.Estimate(context.Background(), []Line{{Name: "картофель фри"}, {Name: "картофель фри", Flags: []string{"без масла"}}}).Items
	if items[0].Origin != originBase+"картофель фри" || items[0].Per100[Fat] != 12.5 {
		t.Errorf("fries %+v", items[0])
	}
	if items[1].Per100[Fat] >= items[0].Per100[Fat] {
		t.Errorf("fries without oil %+v", items[1])
	}
}

func TestAFamilyPackIsNotOneServing(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	line := Line{Name: "гурмелло", Brand: "Gurmello", Amount: "1", Group: "sweets", Per100: Nutrients{Kcal: 400, Protein: 5, Fat: 19, Carbs: 52}, Label: Label{Title: "Gurmello", Pack: 420, Source: "https://gurmello.example"}}
	if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.Grams.Mid > 150 {
		t.Errorf("one piece weighs %v", got.Grams.Mid)
	}
	line.Amount = "1/6"
	if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.Grams.Mid != 70 {
		t.Errorf("a sixth weighs %v", got.Grams.Mid)
	}
	line.Amount, line.Label.Pack = "1", 45
	if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.Grams.Mid != 45 {
		t.Errorf("a bar weighs %v", got.Grams.Mid)
	}
}

func TestASizeSaidTwiceCountsOnce(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	items := e.Estimate(context.Background(), []Line{
		{Name: "пельмени", Amount: "маленькая порция", Group: "ready_dishes"},
		{Name: "маленькая порция пельменей", Amount: "маленькая", Group: "ready_dishes"},
	}).Items
	if items[0].Grams.Mid != items[1].Grams.Mid {
		t.Errorf("%v g and %v g", items[0].Grams.Mid, items[1].Grams.Mid)
	}
}

func TestAFoodNamedOnlyByTheModifierOfACompoundIsNotTheDish(t *testing.T) {
	seeds := Food{ID: "12006", Name: "Семена чиа", English: "Seeds, chia seeds, dried", Per100: Nutrients{Kcal: 486, Protein: 17, Fat: 31, Carbs: 42}, Match: 1}
	pudding := Food{ID: "13210", Name: "Пудинг", English: "Pudding, vanilla, ready-to-eat", Per100: Nutrients{Kcal: 130, Protein: 2.5, Fat: 3.5, Carbs: 22}, Match: 1}
	e := &Estimator{Tables: loaded(t), Foods: fakeCatalogue{"чиа": {seeds}, "пудинг": {pudding}, "chia pudding": {seeds}}}
	line := Line{Name: "чиа-пудинг", English: "chia pudding", Group: "ready_dishes", Guess: 90, GuessLow: 60, GuessHigh: 130}
	if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.FoodName != "Пудинг" {
		t.Errorf("chia pudding took %q", got.FoodName)
	}
	cantaloupe := Food{ID: "63109010", Name: "Дыня", English: "Cantaloupe, raw", Per100: Nutrients{Kcal: 34, Protein: 0.8, Fat: 0.2, Carbs: 8.2}, Match: 1}
	e.Foods = fakeCatalogue{"дыня": {cantaloupe}}
	melon := Line{Name: "дыня кусочками", English: "cantaloupe melon pieces", Group: "fruit", Guess: 90, GuessLow: 60, GuessHigh: 130}
	if got := e.Estimate(context.Background(), []Line{melon}).Items[0]; got.FoodName != "Дыня" {
		t.Errorf("a kind of melon of the same group took %q", got.FoodName)
	}
	for _, c := range []struct {
		english, food string
		part          bool
	}{
		{"chia pudding", "Seeds, chia seeds, dried", true},
		{"chia pudding", "Pudding, vanilla, ready-to-eat", false},
		{"egg whites", "Egg, whole, cooked, scrambled", true},
		{"egg whites", "Egg, white, raw, fresh", false},
		{"almond milk", "Nuts, almonds", true},
		{"cherry tomatoes", "Cherries, sweet, raw", true},
		{"cherry tomatoes", "Tomatoes, red, ripe, raw", false},
		{"apple slices", "Apples, raw, with skin", false},
		{"salmon fillet", "Fish, salmon, Atlantic, farmed, cooked", false},
		{"spinach leaves", "Spinach, raw", false},
		{"french fries", "Potatoes, french fried, frozen, oven-heated", false},
		{"mixed vegetables", "Vegetables, mixed, frozen, cooked", false},
		{"scrambled eggs", "Egg omelet or scrambled egg, made with oil", false},
		{"pizza with ham", "Ham, sliced", false},
		{"banana", "Bananas, raw", false},
	} {
		if got := e.Tables.compoundOf(c.english, "").partOnly(Food{English: c.food}); got != c.part {
			t.Errorf("%q is only a part of %q: %v", c.food, c.english, got)
		}
	}
}

func TestTheNounOfALongNameIsSearchedAndBroccoliIsAnOtherVegetable(t *testing.T) {
	onion := Food{ID: "75117020", Name: "Лук репчатый", English: "Onions, raw", Per100: Nutrients{Kcal: 40, Protein: 1.1, Fat: 0.1, Carbs: 9.3}, Match: 1}
	broccoli := Food{ID: "72201211", Name: "Брокколи варёная", English: "Broccoli, fresh, cooked, no added fat", Per100: Nutrients{Kcal: 35, Protein: 2.4, Fat: 0.4, Carbs: 7.2}, Match: 1}
	e := &Estimator{Tables: loaded(t), Foods: fakeCatalogue{"лук": {onion}, "брокколи": {broccoli}}}
	for name, want := range map[string]string{"лук красный кольцами": "Лук репчатый", "брокколи запечённая": "Брокколи варёная"} {
		line := Line{Name: name, Group: "vegetables_other", State: "baked", Guess: 40, GuessLow: 20, GuessHigh: 60}
		if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.FoodName != want {
			t.Errorf("%q took %q, want %q", name, got.FoodName, want)
		}
	}
}
