package brand

import (
	"context"
	"errors"
	"testing"
)

func gateQuery(brand, said, message string) Query {
	return Query{Brand: brand, Said: said, Product: "продукт", Message: message}
}

func TestGateRefusesAndAcceptsByTheWordsTheUserWrote(t *testing.T) {
	finder := &Finder{Generic: genericForTests}
	for _, tc := range []struct {
		name  string
		query Query
		ok    bool
	}{
		{"brand as typed", gateQuery("Zorvex", "зорвекс", "съел сухарики зорвекс"), true},
		{"brand with a declension", gateQuery("Zorvex", "зорвекс", "съел сухарики зорвекса"), true},
		{"declension both ways", gateQuery("Lumino", "лумина", "съел лумину"), true},
		{"latin brand with an apostrophe", gateQuery("Hardee's", "Hardee's", "hardee's бургер"), true},
		{"yo is e", gateQuery("Ёжкин", "ёжкин", "съел ежкин батончик"), true},
		{"case is ignored", gateQuery("Zorvex", "ЗОРВЕКС", "Съел Зорвекс"), true},
		{"brand with a number", gateQuery("7Days", "7 дейз", "круассан 7 дейз"), true},
		{"generic word next to a brand", gateQuery("Dobriy", "сок добрый", "выпил сок добрый"), true},
		{"the dialog model spells the brand its own way", gateQuery("Zorvex", "зорвикс", "съел сухарики зорвекс"), true},
		{"an ordinary word is not a brand with a typo", gateQuery("Kurinara", "куринара", "съел куриная котлета"), false},
		{"punctuation is ignored", gateQuery("Zorvex", "зорвекс", "съел: зорвекс, лосось!"), true},

		{"ordinary food", gateQuery("Курица", "куриная ножка", "съел куриная ножка"), false},
		{"ordinary food in another case", gateQuery("Каша", "кашу", "съел кашу"), false},
		{"ordinary food with a word the dialog model called a brand", gateQuery("Сок", "сок", "выпил сок"), false},
		{"brand words absent from the message", gateQuery("Zorvex", "зорвекс", "съел сухарики с лососем"), false},
		{"one of two brand words absent", gateQuery("Mellow Farm", "mellow farm", "съел mellow сухарики"), false},
		{"only a number", gateQuery("7", "7", "съел 7 штук"), false},
		{"ending longer than two letters", gateQuery("Zorvex", "зорвекс", "съел зорвексовый батончик"), false},
		{"too short to share a stem", gateQuery("Ко", "ко", "съел кот"), false},
		{"empty brand", gateQuery("", "зорвекс", "съел зорвекс"), false},
		{"empty said", gateQuery("Zorvex", "", "съел зорвекс"), false},
		{"said longer than a brand name", gateQuery("Zorvex", "съел сухарики зорвекс лосось и сыр", "съел сухарики зорвекс лосось и сыр"), false},
	} {
		err := finder.Allowed(tc.query)
		if tc.ok && err != nil {
			t.Errorf("%s: refused: %v", tc.name, err)
		}
		if !tc.ok && !errors.Is(err, ErrNotBrand) {
			t.Errorf("%s: want ErrNotBrand, got %v", tc.name, err)
		}
	}
}

func TestGateWithoutVocabularyRefusesEverything(t *testing.T) {
	finder := &Finder{}
	if err := finder.Allowed(zorvexQuery()); !errors.Is(err, ErrNotBrand) {
		t.Fatalf("a finder without the generic vocabulary must refuse, got %v", err)
	}
}

func TestOrdinaryFoodNeverReachesAnyService(t *testing.T) {
	w := newWorld(t, answering(replyWith(nil)))
	for _, q := range []Query{
		gateQuery("Курица", "куриная ножка", "съел куриная ножка"),
		gateQuery("Каша", "каша", "съел каша"),
		gateQuery("Zorvex", "зорвекс", "съел сухарики"),
		gateQuery("", "", ""),
	} {
		if _, ok, err := w.finder.Find(context.Background(), q); ok || !errors.Is(err, ErrNotBrand) {
			t.Fatalf("%+v: ok=%v err=%v", q, ok, err)
		}
	}
	found := w.finder.FindAll(context.Background(), []Query{
		gateQuery("Курица", "куриная ножка", "съел куриная ножка"),
		gateQuery("Салат", "салат", "съел салат"),
	})
	for i, f := range found {
		if f.OK || !errors.Is(f.Err, ErrNotBrand) {
			t.Fatalf("FindAll[%d]: %+v", i, f)
		}
	}
	reads, saves := w.store.touched()
	if w.llm.calls() != 0 || w.site.totalHits() != 0 || reads != 0 || saves != 0 {
		t.Fatalf("a refused item touched the services: llm=%d pages=%d reads=%d saves=%d", w.llm.calls(), w.site.totalHits(), reads, saves)
	}
}

func TestQueryKeyIgnoresInflectionAndWordOrder(t *testing.T) {
	a := Query{Brand: "Zorvex", Said: "зорвекс", Product: "сухарики лосось сыр"}
	b := Query{Brand: "ZORVEX", Said: "Зорвекс", Product: "Сыр, лосось, сухарик"}
	c := Query{Brand: "Zorvex", Said: "зорвекс", Product: "сухарики сметана"}
	d := Query{Brand: "Lumino", Said: "лумино", Product: "сухарики лосось сыр"}
	if a.Key() != b.Key() {
		t.Errorf("same product, different spelling: %q vs %q", a.Key(), b.Key())
	}
	if a.Key() == c.Key() || a.Key() == d.Key() {
		t.Errorf("different products share a key: %q %q %q", a.Key(), c.Key(), d.Key())
	}
	here, there := a, a
	here.Place, there.Place = "Europe/Paris", "America/Lima"
	if here.Key() == there.Key() || here.Key() == a.Key() {
		t.Errorf("a product of another country shares the key: %q %q", here.Key(), there.Key())
	}
}

func TestQueryKeyLeavesOutTheBrandItself(t *testing.T) {
	for name, same := range map[string][]Query{
		"the brand before the food": {
			{Brand: "Zorvex", Said: "Зорвекс", Product: "сухарики сырные"},
			{Brand: "Zorvex", Said: "Зорвекс", Product: "Зорвекс сухарики сырные"},
			{Brand: "Zorvex", Said: "Зорвекс", Product: "сырные сухарики Zorvex"},
		},
		"the brand is the food": {
			{Brand: "Zorvex Cola", Said: "зорвекс кола", Product: "Зорвекс кола"},
			{Brand: "Zorvex Cola", Said: "зорвекс кола", Product: "Zorvex Cola"},
		},
	} {
		for _, q := range same[1:] {
			if q.Key() != same[0].Key() {
				t.Errorf("%s: %q and %q", name, same[0].Key(), q.Key())
			}
		}
	}
	small := Query{Brand: "Zorvex", Said: "Зорвекс", Product: "Зорвекс бургер маленький"}
	big := Query{Brand: "Zorvex", Said: "Зорвекс", Product: "Зорвекс бургер большой"}
	if small.Key() == big.Key() {
		t.Errorf("two sizes share a key: %q", small.Key())
	}
}
