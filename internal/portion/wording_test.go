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
