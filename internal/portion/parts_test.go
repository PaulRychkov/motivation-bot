package portion

import (
	"context"
	"testing"
)

func TestAPartOfAFoodIsNeverAWholePortion(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	for _, c := range []struct {
		name, amount, group string
		low, high           float64
	}{
		{"лист салата", "", "vegetables_leafy", 5, 15},
		{"долька лимона", "", "fruit", 5, 15},
		{"зубчик чеснока", "", "vegetables_other", 2, 5},
		{"веточка укропа", "", "vegetables_leafy", 0.5, 3},
		{"ложка мёда", "", "sweets", 12, 30},
		{"чайная ложка сахара", "", "sweets", 3, 6},
		{"стакан кефира", "", "dairy", 200, 270},
		{"хлеб", "2 ломтика", "refined_grains", 45, 70},
		{"шоколад", "2 дольки", "sweets", 8, 30},
		{"лист салата", "лист", "vegetables_leafy", 5, 15},
		{"салат", "2 листа", "vegetables_leafy", 12, 30},
		{"салат айсберг", "3 листика", "vegetables_leafy", 18, 40},
		{"чеснок", "зубчик", "vegetables_other", 2, 5},
		{"чеснок", "2 зубчика", "vegetables_other", 4, 10},
		{"укроп", "веточка", "vegetables_leafy", 0.5, 3},
		{"лимон", "долька", "fruit", 5, 15},
		{"апельсин", "3 дольки", "fruit", 30, 70},
		{"помидор", "2 ломтика", "vegetables_red", 30, 60},
		{"огурец", "4 кружочка", "vegetables_other", 30, 60},
		{"лук", "2 кольца", "vegetables_other", 6, 20},
		{"плавленый сыр", "2 листа", "cheese", 30, 50},
		{"плавленый сыр", "ломтик", "cheese", 15, 25},
		{"мёд", "ложка", "sweets", 12, 30},
		{"мёд", "чайная ложка", "sweets", 4, 10},
		{"кефир", "стакан", "dairy", 200, 270},
		{"чай", "кружка", "drinks", 200, 300},
	} {
		item := e.Estimate(context.Background(), []Line{{Name: c.name, Amount: c.amount, Group: c.group}}).Items[0]
		if item.Grams.Mid < c.low || item.Grams.Mid > c.high {
			t.Errorf("%s, %s: %v g outside %v-%v, %s", c.name, c.amount, item.Grams.Mid, c.low, c.high, item.Basis)
		}
	}
}

func TestALeafOfDoughIsAWholePiece(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	if item := e.One(Line{Name: "лаваш", Amount: "1 лист", Group: "refined_grains"}, nil); item.Grams.Mid < 40 {
		t.Errorf("a sheet of flatbread weighs %v g: %s", item.Grams.Mid, item.Basis)
	}
}

func TestWholeThingsKeepTheirWeight(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	for _, c := range []struct {
		name, amount, group string
		grams               float64
	}{
		{"помидор", "1", "vegetables_red", 123},
		{"апельсин", "2", "fruit", 308},
		{"яблоко", "1 штука", "fruit", 200},
	} {
		if item := e.One(Line{Name: c.name, Amount: c.amount, Group: c.group}, nil); item.Grams.Mid != c.grams {
			t.Errorf("%s, %s: %v g, want %v, %s", c.name, c.amount, item.Grams.Mid, c.grams, item.Basis)
		}
	}
}

func TestAVegetableInsideADishIsSliced(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	for name, grams := range map[string]float64{"огурец": 30, "помидор": 60} {
		if item := e.One(Line{Name: name, Group: "vegetables_other", Addition: true}, nil); item.Grams.Mid != grams {
			t.Errorf("%s in a sandwich weighs %v g, want %v, %s", name, item.Grams.Mid, grams, item.Basis)
		}
	}
	if item := e.One(Line{Name: "сметана", Group: "dairy", Addition: true}, nil); item.Grams.Mid > 25 {
		t.Errorf("sour cream on top weighs %v g, %s", item.Grams.Mid, item.Basis)
	}
}

func TestTheMeasureComesFromHisOwnWords(t *testing.T) {
	tables := loaded(t)
	message := "2 бутерброда с курицей 1 плавленным листом сыра на каждый, огурец и 3 дольки лимона"
	others := []string{"бутерброд с курицей", "огурец"}
	for _, c := range []struct{ name, amount, want string }{
		{"плавленый сыр", "1", "1 листом"},
		{"плавленый сыр", "1 ломтик", "1 ломтик"},
		{"плавленый сыр", "20 г", "20 г"},
		{"лимон", "3", "3 дольки"},
		{"лимон", "2", "2"},
	} {
		if got := tables.Heard(message, c.name, "", c.amount, others).Amount; got != c.want {
			t.Errorf("%s, %q became %q, want %q", c.name, c.amount, got, c.want)
		}
	}
	e := &Estimator{Tables: tables}
	if item := e.One(Line{Name: "сыр", Amount: "2", Group: "cheese"}, nil); item.Grams.Mid != 42 {
		t.Errorf("two pieces of cheese weigh %v g, %s", item.Grams.Mid, item.Basis)
	}
	if item := e.One(Line{Name: "лимон", Amount: "1", Group: "fruit"}, nil); item.Grams.Mid < 40 {
		t.Errorf("a whole lemon weighs %v g, %s", item.Grams.Mid, item.Basis)
	}
}

func TestTheNameOfASauceIsKept(t *testing.T) {
	tables := loaded(t)
	for _, c := range []struct {
		message, name, want string
		others              []string
	}{
		{"огурец и лист салата и ПП соус бургер\nПол маленькой пачки чокобой", "ПП соус", "ПП соус бургер", []string{"огурец", "лист салата"}},
		{"наггетсы, соус барбекю", "соус", "соус барбекю", []string{"наггетсы"}},
		{"соус с чесноком", "соус", "соус", nil},
		{"чесночный соус 2 ложки", "чесночный соус", "чесночный соус", nil},
		{"соус много", "соус", "соус", nil},
		{"гречка с соусом", "соус", "соус", []string{"гречка"}},
		{"соус бургер", "соус", "соус", []string{"бургер"}},
		{"соус цезарь", "соус цезарь", "соус цезарь", nil},
	} {
		if got := tables.TitleOfSauce(c.name, c.others, c.message); got != c.want {
			t.Errorf("%q in %q became %q, want %q", c.name, c.message, got, c.want)
		}
	}
}
