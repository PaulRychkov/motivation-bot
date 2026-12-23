package portion

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeCatalogue map[string][]Food

func (f fakeCatalogue) Search(_ context.Context, query string, _ int) ([]Food, error) {
	for name, foods := range f {
		if strings.Join(contentWords(name), " ") == query {
			return foods, nil
		}
	}
	return nil, nil
}

type fixture struct {
	Lines     []Line            `json:"lines"`
	Catalogue map[string][]Food `json:"catalogue"`
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/mixed_day.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	return fx
}

func newEstimator(t *testing.T, fx fixture, factors FactorSet) *Estimator {
	t.Helper()
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	return &Estimator{Tables: tables, Foods: fakeCatalogue(fx.Catalogue), Factors: factors}
}

func dayItems(t *testing.T, factors FactorSet) []Item {
	t.Helper()
	fx := loadFixture(t)
	res := newEstimator(t, fx, factors).Estimate(context.Background(), fx.Lines)
	if len(res.SearchErrors) != 0 {
		t.Fatal(res.SearchErrors)
	}
	return res.Items
}

func itemNamed(t *testing.T, items []Item, part string) Item {
	t.Helper()
	for _, it := range items {
		if strings.Contains(it.Name, part) {
			return it
		}
	}
	t.Fatalf("no item named %q", part)
	return Item{}
}

func cloneItems(items []Item) []Item {
	out := make([]Item, len(items))
	for i, it := range items {
		it.Per100 = it.Per100.Clone()
		out[i] = it
	}
	return out
}

type slowCatalogue struct{ delay time.Duration }

func (s slowCatalogue) Search(ctx context.Context, _ string, _ int) ([]Food, error) {
	select {
	case <-time.After(s.delay):
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func manyLines(n int) []Line {
	lines := make([]Line, n)
	for i := range lines {
		lines[i] = Line{Name: fmt.Sprintf("dish number %d", i), Group: "ready_dishes", Per100: Nutrients{Kcal: 150, Protein: 5, Fat: 5, Carbs: 20}}
	}
	return lines
}

func TestFifteenItemsAreSearchedAtOnce(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables, Foods: slowCatalogue{delay: 200 * time.Millisecond}, SearchTimeout: 3 * time.Second}
	start := time.Now()
	res := e.Estimate(context.Background(), manyLines(15))
	if took := time.Since(start); took > time.Second {
		t.Errorf("15 searches of 200 ms took %v, they must run in parallel", took)
	}
	if len(res.Items) != 15 || len(res.SearchErrors) != 0 {
		t.Errorf("%d items and %d errors", len(res.Items), len(res.SearchErrors))
	}
}

func TestSlowSearchDoesNotBlockTheRecord(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables, Foods: slowCatalogue{delay: time.Minute}, SearchTimeout: 100 * time.Millisecond}
	start := time.Now()
	res := e.Estimate(context.Background(), manyLines(15))
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("a stuck catalogue held the record for %v", took)
	}
	if len(res.Items) != 15 || len(res.SearchErrors) != 15 {
		t.Fatalf("%d items and %d errors", len(res.Items), len(res.SearchErrors))
	}
	for _, it := range res.Items {
		if it.Kcal() <= 0 {
			t.Errorf("%s has no energy after a failed search", it.Name)
		}
	}
}

func TestTablesLoad(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables.words.Portions) < 100 || len(tables.words.Pieces) < 50 || len(tables.words.Sizes) < 10 || len(tables.words.Modifiers) < 4 {
		t.Fatalf("tables are too small: %d %d %d %d", len(tables.words.Portions), len(tables.words.Pieces), len(tables.words.Sizes), len(tables.words.Modifiers))
	}
	for _, g := range tables.GroupIDs() {
		if _, ok := tables.GroupPortion(g); !ok {
			t.Errorf("group %s has no portion row", g)
		}
		if _, ok := tables.Profile(g); !ok {
			t.Errorf("group %s has no composition profile", g)
		}
	}
}

func TestParseAmount(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		text         string
		grams, ml    float64
		count, scale float64
		same         bool
		unit         Unit
	}{
		{"300мл", 0, 300, 0, 1, false, ""},
		{"1,5 л", 0, 1500, 0, 1, false, ""},
		{"250 г", 250, 0, 0, 1, false, ""},
		{"3", 0, 0, 3, 1, false, UnitPiece},
		{"2 ложки", 0, 0, 2, 1, false, UnitTablespoon},
		{"пара ложек", 0, 0, 2, 1, false, UnitTablespoon},
		{"немного", 0, 0, 0, 0.5, false, ""},
		{"как вчера", 0, 0, 0, 1, true, ""},
		{"", 0, 0, 0, 1, false, ""},
		{"2 котлеты по 80 г", 160, 0, 0, 1, false, ""},
		{"2 по 100 г", 200, 0, 0, 1, false, ""},
		{"3x30 г", 90, 0, 0, 1, false, ""},
		{"3 х 30 г", 90, 0, 0, 1, false, ""},
		{"200-250 г", 225, 0, 0, 1, false, ""},
		{"2-3 штуки", 0, 0, 2.5, 1, false, UnitPiece},
		{"полстакана", 0, 0, 0.5, 1, false, UnitGlass},
		{"пол литра", 0, 500, 0, 1, false, ""},
		{"1 ст. л.", 0, 0, 1, 1, false, UnitTablespoon},
		{"2 ч.л.", 0, 0, 2, 1, false, UnitTeaspoon},
	}
	for _, c := range cases {
		a := tables.ParseAmount(c.text)
		unitOK := c.unit == "" || a.Unit == c.unit
		if a.Grams != c.grams || a.ML != c.ml || a.Count != c.count || math.Abs(a.Sizing.Scale-c.scale) > 1e-9 || a.Sizing.Same != c.same || !unitOK {
			t.Errorf("%q: got %+v", c.text, a)
		}
	}
}

func TestAmountsAsPeopleSayThem(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		text string
		want Amount
	}{
		{"1 упаковка 40г", Amount{Grams: 40, Share: 1, OfPack: true, Unit: UnitPack}},
		{"2 батончика 25 г", Amount{Grams: 50, Share: 1, Single: true, Unit: UnitPiece}},
		{"1 батончик", Amount{Count: 1, Share: 1, Single: true, Unit: UnitPiece}},
		{"батончик", Amount{Count: 1, Share: 1, Single: true, Unit: UnitPiece}},
		{"полбатончика", Amount{Count: 0.5, Share: 1, Single: true, Unit: UnitPiece}},
		{"один батончик из упаковки", Amount{Count: 1, Share: 1, Single: true, Unit: UnitPiece}},
		{"1 батончик, то есть 1/5 упаковки", Amount{Count: 1, Share: 1, Parts: 5, Single: true, Unit: UnitPiece}},
		{"90г упаковка половина упаковки", Amount{Grams: 45, Share: 1, OfPack: true, Unit: UnitPack}},
		{"пачка 120 г, съел треть", Amount{Grams: 39.996, Share: 1, OfPack: true, Unit: UnitPack}},
		{"3/4 от упаковки", Amount{Share: 0.75, OfPack: true, Unit: UnitPack}},
		{"четверть пачки", Amount{Share: 0.25, OfPack: true, Unit: UnitPack}},
		{"1/8 (одна штука)", Amount{Count: 1, Share: 1, Parts: 8, Unit: UnitPiece}},
		{"1/2 стакана", Amount{Count: 0.5, Share: 1, Unit: UnitGlass}},
		{"0.4", Amount{Count: 0.4, Share: 1, Bare: true, Unit: UnitPiece}},
		{"60ккал 100мл выпито 0.6", Amount{Count: 0.6, Share: 1, Bare: true, Unit: UnitPiece, Kcal100: 60}},
		{"бутылка 1 л, выпил 300 мл", Amount{ML: 300, Share: 1, Unit: UnitPiece}},
		{"100 г - 250 ккал, съел 80 г", Amount{Grams: 80, Share: 1, Unit: UnitPiece, Kcal100: 250}},
		{"410 ккал", Amount{Kcal: 410, Share: 1, Unit: UnitPiece}},
		{"1 небольшой ломтик", Amount{Count: 1, Share: 1, Unit: UnitSlice}},
		{"150", Amount{Grams: 150, Share: 1, Unit: UnitPiece}},
		{"2 стакана", Amount{Count: 2, Share: 1, Unit: UnitGlass}},
		{"2 упаковки", Amount{Count: 2, Share: 1, OfPack: true, Unit: UnitPack}},
	}
	for _, c := range cases {
		got := tables.ParseAmount(c.text)
		got.Sizing = Sizing{}
		got.Grams = math.Round(got.Grams*1000) / 1000
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %+v, want %+v", c.text, got, c.want)
		}
	}
}

func TestNumbersAreReadFromFiguresAndWords(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	got := tables.Numbers("четыре оладьи, пара ложек мёда и 0,2 кефира")
	for _, want := range []float64{4, 2, 0.2} {
		if !slices.Contains(got, want) {
			t.Errorf("%v is missing in %v", want, got)
		}
	}
}

func TestCountTimesStatedGramsIsStated(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables}
	it := e.One(Line{Name: "котлета куриная", Amount: "2 по 80 г", Group: "poultry", Per100: Nutrients{Kcal: 190, Protein: 17, Fat: 11, Carbs: 5}}, nil)
	if it.Evidence != EvidenceStated || math.Abs(it.Grams.Mid-160) > 1e-9 {
		t.Errorf("two cutlets of 80 g: %+v %s", it.Grams, it.Evidence)
	}
}

func TestACountOfUnknownPiecesIsOnePortionNotSeveral(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables}
	per100 := Nutrients{Kcal: 130, Protein: 3, Fat: 1, Carbs: 28}
	two := e.One(Line{Name: "шарики из крупы", Amount: "2", Group: "whole_grains", Per100: per100}, nil)
	one := e.One(Line{Name: "шарики из крупы", Group: "whole_grains", Per100: per100}, nil)
	if two.Grams.Mid > one.Grams.Mid*1.01 || !strings.Contains(two.Basis, "2 шт вместе") {
		t.Errorf("two balls of an unknown weight became %v g (one portion %v g): %s", two.Grams.Mid, one.Grams.Mid, two.Basis)
	}
	portions := e.One(Line{Name: "гречка", Amount: "2 порции", Group: "whole_grains", Per100: per100}, nil)
	single := e.One(Line{Name: "гречка", Amount: "порция", Group: "whole_grains", Per100: per100}, nil)
	if math.Abs(portions.Grams.Mid-2*single.Grams.Mid) > 1 {
		t.Errorf("two portions are %v g, one is %v g", portions.Grams.Mid, single.Grams.Mid)
	}
}

func TestTheBotsGuessOfOnePieceIsUsedOnlyWhenNothingElseKnowsIt(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables}
	per100 := Nutrients{Kcal: 130, Protein: 3, Fat: 1, Carbs: 28}
	balls := e.One(Line{Name: "шарики из крупы", Amount: "2", Group: "whole_grains", Per100: per100, PieceGuess: 35}, nil)
	if math.Abs(balls.Grams.Mid-70) > 1 || !strings.Contains(balls.Basis, "оценка бота") || balls.Evidence != EvidenceUsual {
		t.Errorf("two balls of 35 g each became %v g (%s, %s)", balls.Grams.Mid, balls.Basis, balls.Evidence)
	}
	eggs := e.One(Line{Name: "яйцо с2", Amount: "2", Group: "eggs", Per100: Nutrients{Kcal: 150, Protein: 13, Fat: 11, Carbs: 1}, PieceGuess: 200}, nil)
	if eggs.Grams.Mid > 150 || strings.Contains(eggs.Basis, "оценка бота") {
		t.Errorf("the table weight of an egg lost to the guess: %v g (%s)", eggs.Grams.Mid, eggs.Basis)
	}
	portions := e.One(Line{Name: "гречка", Amount: "2 порции", Group: "whole_grains", Per100: per100, PieceGuess: 35}, nil)
	if strings.Contains(portions.Basis, "оценка бота") {
		t.Errorf("a piece guess was taken for portions: %s", portions.Basis)
	}
}

func TestFixtureFirstEstimate(t *testing.T) {
	items := dayItems(t, FactorSet{})
	chips := itemNamed(t, items, "чипсы")
	if chips.Evidence != EvidenceCount || chips.Grams.Mid < 6 || chips.Grams.Mid > 16 {
		t.Errorf("four chips: %+v", chips.Grams)
	}
	juice := itemNamed(t, items, "сок")
	if juice.Evidence != EvidenceStated || math.Abs(juice.Grams.Mid-300) > 25 {
		t.Errorf("300 ml of juice: %+v %s", juice.Grams, juice.Evidence)
	}
	vegetables := itemNamed(t, items, "овощи")
	if vegetables.Grams.Mid >= 100 {
		t.Errorf("a little vegetables: %.0f g", vegetables.Grams.Mid)
	}
	leg := itemNamed(t, items, "ножка")
	if leg.Evidence != EvidenceCount || leg.Grams.Mid > 100 {
		t.Errorf("leg: %+v %s", leg.Grams, leg.Evidence)
	}
	for _, it := range items {
		if it.Basis == "" || it.Kcal() <= 0 {
			t.Errorf("%s: empty basis or zero kcal", it.Name)
		}
	}
	total := Sum(items).Kcal
	if total < 1300 || total > 1900 {
		t.Errorf("whole day: %.0f kcal", total)
	}
}

func TestModifiersLowerFat(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables}
	plain := e.One(Line{Name: "гречка с курицей", Group: "ready_dishes", Per100: Nutrients{Kcal: 135, Protein: 9, Fat: 4.5, Carbs: 15.5}}, nil)
	lean := e.One(Line{Name: "гречка с курицей", Flags: []string{"пп"}, Group: "ready_dishes", Per100: Nutrients{Kcal: 135, Protein: 9, Fat: 4.5, Carbs: 15.5}}, nil)
	if lean.Per100[Fat] >= plain.Per100[Fat] || lean.Per100[Kcal] >= plain.Per100[Kcal] {
		t.Errorf("diet flag did not lower fat and energy: %v against %v", lean.Per100, plain.Per100)
	}
	rich := e.One(Line{Name: "картошка во фритюре", Group: "vegetables_other", Per100: Nutrients{Kcal: 150, Protein: 2, Fat: 5, Carbs: 24}}, nil)
	base := e.One(Line{Name: "картошка", Group: "vegetables_other", Per100: Nutrients{Kcal: 150, Protein: 2, Fat: 5, Carbs: 24}}, nil)
	if rich.Per100[Fat] <= base.Per100[Fat] {
		t.Errorf("deep frying did not raise fat: %v against %v", rich.Per100, base.Per100)
	}
}

func TestSugarWordInTheNameIsAModifierNotASize(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables}
	line := Line{Name: "compote", Group: "drinks", Amount: "300 g", Per100: Nutrients{Kcal: 50, Protein: 0, Fat: 0, Carbs: 12.5}}
	plain := e.One(line, nil)
	line.Name = "compote немного сахара"
	sweetened := e.One(line, nil)
	if sweetened.Grams.Mid != plain.Grams.Mid {
		t.Errorf("a modifier in the name changed the stated portion: %v against %v", sweetened.Grams, plain.Grams)
	}
	if sweetened.Per100[Carbs] >= plain.Per100[Carbs] {
		t.Errorf("less sugar did not lower the carbohydrates: %v against %v", sweetened.Per100, plain.Per100)
	}
}

func TestBadPer100IsReplaced(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables}
	it := e.One(Line{Name: "салат овощной", Group: "vegetables_leafy", Per100: Nutrients{Kcal: 900, Protein: 1, Fat: 1, Carbs: 1}}, nil)
	if it.Per100[Kcal] > 100 {
		t.Errorf("impossible value was kept: %v", it.Per100)
	}
}

func TestHistoryBeatsUsualPortion(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	line := Line{Name: "каша пшённая на молоке", Group: "whole_grains", Per100: Nutrients{Kcal: 120, Protein: 3.8, Fat: 3.6, Carbs: 17.6}}
	e := &Estimator{Tables: tables, History: lastPortions{DishKey(tables, line.Name): {Grams: 180}}}
	it := e.One(line, nil)
	if it.Evidence != EvidenceLast || math.Abs(it.Grams.Mid-180) > 1e-9 {
		t.Errorf("last portion was not taken: %+v %s", it.Grams, it.Evidence)
	}
	stated := e.One(Line{Name: line.Name, Amount: "250 г", Group: line.Group, Per100: line.Per100}, nil)
	if stated.Evidence != EvidenceStated || stated.Grams.Mid != 250 {
		t.Errorf("stated grams did not win: %+v", stated.Grams)
	}
}

type lastPortions map[string]LastPortion

func (l lastPortions) Last(dish string, _ bool) (LastPortion, bool) {
	v, ok := l[dish]
	return v, ok
}

type storedDay struct {
	est *Estimate
	at  time.Time
}

func replayCorrectedDay(t *testing.T, confirmEveryDay bool) {
	t.Helper()
	fx := loadFixture(t)
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	var stored []storedDay
	start := time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC)
	previousAll := 0.0
	for day := 0; day < 10; day++ {
		at := start.Add(time.Duration(day) * 24 * time.Hour)
		var contributions []Contribution
		newestFirst := make([]*Estimate, 0, len(stored))
		for i := len(stored) - 1; i >= 0; i-- {
			contributions = append(contributions, stored[i].est.Contributions(stored[i].at)...)
			newestFirst = append(newestFirst, stored[i].est)
		}
		factors := FitFactors(contributions, at)
		e := &Estimator{Tables: tables, Foods: fakeCatalogue(fx.Catalogue), History: NewEstimateHistory(newestFirst), Factors: factors}
		est := NewEstimate(e.Estimate(context.Background(), fx.Lines).Items)
		switch {
		case day == 0:
			if _, err := est.Revise(Revision{TotalKcal: 1500}, at); err != nil {
				t.Fatal(err)
			}
		default:
			if math.Abs(est.Kcal()-1500) > 1500*0.05 {
				t.Errorf("day %d (confirmed daily: %v): %.0f kcal instead of 1500", day+1, confirmEveryDay, est.Kcal())
			}
			if day >= 2 && math.Abs(factors.All.Log-previousAll) > 0.02 {
				t.Errorf("day %d (confirmed daily: %v): the common factor drifted from %.3f to %.3f", day+1, confirmEveryDay, previousAll, factors.All.Log)
			}
			if confirmEveryDay {
				if _, err := est.Revise(Revision{Verdict: VerdictRight}, at); err != nil {
					t.Fatal(err)
				}
			}
		}
		previousAll = factors.All.Log
		stored = append(stored, storedDay{est: est, at: at})
	}
}

func TestCorrectedDayHoldsWithHistory(t *testing.T) {
	replayCorrectedDay(t, false)
	replayCorrectedDay(t, true)
}

func TestUnconfirmedRecordIsWeakSource(t *testing.T) {
	items := dayItems(t, FactorSet{})
	raw := NewEstimate(items)
	history := NewEstimateHistory([]*Estimate{raw})
	if _, ok := history.Last(items[0].Dish, false); ok {
		t.Error("an estimate that was never revised or confirmed was used as the last portion")
	}
	if _, ok := history.Last(items[0].Dish, true); !ok {
		t.Error("the same-as-before words did not find the engine record")
	}
	if _, err := raw.Revise(Revision{Verdict: VerdictRight}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, ok := NewEstimateHistory([]*Estimate{raw}).Last(items[0].Dish, false); !ok {
		t.Error("a confirmed estimate was not used as the last portion")
	}
}

func TestLowerThreeTimes(t *testing.T) {
	est := NewEstimate(cloneItems(dayItems(t, FactorSet{})))
	juice := itemNamed(t, est.Items, "сок")
	now := time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC)
	prev := est.Kcal()
	for step := 1; step <= 3; step++ {
		before := cloneItems(est.Items)
		if _, err := est.Revise(Revision{Verdict: VerdictLower}, now); err != nil {
			t.Fatal(err)
		}
		cur := est.Kcal()
		if cur > prev*0.92+0.5 {
			t.Errorf("step %d: was %.0f, now %.0f, the drop is under 8%%", step, prev, cur)
		}
		for i, it := range est.Items {
			if it.Kcal() > before[i].Kcal()+1e-6 {
				t.Errorf("step %d: %s grew from %.1f to %.1f", step, it.Name, before[i].Kcal(), it.Kcal())
			}
		}
		if got := itemNamed(t, est.Items, "сок").Grams.Mid; got != juice.Grams.Mid {
			t.Errorf("step %d: millilitres of juice changed: %.1f instead of %.1f", step, got, juice.Grams.Mid)
		}
		prev = cur
	}
}

func TestHigherMirrorsLower(t *testing.T) {
	est := NewEstimate(cloneItems(dayItems(t, FactorSet{})))
	now := time.Now()
	prev := est.Kcal()
	for step := 1; step <= 3; step++ {
		if _, err := est.Revise(Revision{Verdict: VerdictHigher}, now); err != nil {
			t.Fatal(err)
		}
		cur := est.Kcal()
		if cur < prev*1.08-0.5 {
			t.Errorf("step %d: was %.0f, now %.0f, the rise is under 8%%", step, prev, cur)
		}
		prev = cur
	}
}

func TestTotalKcalIsExactAndMovesUncertainItems(t *testing.T) {
	est := NewEstimate(cloneItems(dayItems(t, FactorSet{})))
	before := cloneItems(est.Items)
	if _, err := est.Revise(Revision{TotalKcal: 1500}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if math.Abs(est.Kcal()-1500) > 1 {
		t.Fatalf("total %.2f instead of 1500", est.Kcal())
	}
	biggest, shift := -1, 0.0
	for i, it := range est.Items {
		change := math.Abs(math.Log(it.Kcal() / before[i].Kcal()))
		if change > shift {
			biggest, shift = i, change
		}
	}
	if ev := est.Items[biggest].Evidence; ev != EvidenceUsual && ev != EvidenceGuess {
		t.Errorf("the biggest shift is %q with evidence %s", est.Items[biggest].Name, ev)
	}
	if !est.Closed {
		t.Error("a stated total must close the estimate")
	}
}

func TestVerdictForOneItemMovesOnlyIt(t *testing.T) {
	est := NewEstimate(cloneItems(dayItems(t, FactorSet{})))
	before := cloneItems(est.Items)
	if _, err := est.Revise(Revision{Items: []ItemRevision{{Name: "рис с индейкой", Verdict: VerdictLower}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for i, it := range est.Items {
		same := math.Abs(it.Kcal()-before[i].Kcal()) < 1e-9
		if strings.Contains(it.Name, "рис с") == same {
			t.Errorf("%s: unexpected change %.2f -> %.2f", it.Name, before[i].Kcal(), it.Kcal())
		}
	}
	for _, name := range []string{"борщ", "макароны с курицей"} {
		_, err := est.Revise(Revision{Items: []ItemRevision{{Name: name, Grams: 100}}}, time.Now())
		if err == nil || !strings.Contains(err.Error(), "эклер") {
			t.Errorf("%s is not there, the answer names what is: %v", name, err)
		}
	}
}

func TestGramsOfItemAreStatedAndScaleNutrients(t *testing.T) {
	est := NewEstimate(cloneItems(dayItems(t, FactorSet{})))
	if _, err := est.Revise(Revision{Items: []ItemRevision{{Name: "каша", Grams: 150}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	porridge := itemNamed(t, est.Items, "каша")
	if porridge.Evidence != EvidenceStated || porridge.Grams.Mid != 150 || !porridge.Taught() {
		t.Errorf("porridge after the edit: %+v %s", porridge.Grams, porridge.Evidence)
	}
}

func TestRightTeachesNextDay(t *testing.T) {
	est := NewEstimate(cloneItems(dayItems(t, FactorSet{})))
	now := time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC)
	if _, err := est.Revise(Revision{TotalKcal: 1500}, now); err != nil {
		t.Fatal(err)
	}
	factors := FitFactors(est.Contributions(now), now.Add(24*time.Hour))
	next := Sum(dayItems(t, factors)).Kcal
	if math.Abs(next-1500) > 1500*0.05 {
		t.Errorf("next day %.0f instead of 1500", next)
	}
}

func TestStatedGramsNeverTeach(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	e := &Estimator{Tables: tables}
	it := e.One(Line{Name: "гречка", Amount: "200 г", Group: "whole_grains", Per100: Nutrients{Kcal: 110, Protein: 4, Fat: 1, Carbs: 21}}, nil)
	est := NewEstimate([]Item{it})
	if _, err := est.Revise(Revision{Verdict: VerdictLower}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := est.Contributions(time.Now()); len(got) != 0 {
		t.Errorf("stated grams taught portions: %+v", got)
	}
}

func TestFactorsAreClipped(t *testing.T) {
	now := time.Now()
	set := FitFactors([]Contribution{{Dish: "а", Group: Dairy, R: -5, W: 300, At: now}}, now)
	if f := set.For("а", Dairy); f < factorLeast-1e-9 || f > factorLeast+1e-6 {
		t.Errorf("factor %.3f is not 0.4", f)
	}
	set = FitFactors([]Contribution{{Dish: "б", Group: Dairy, R: 5, W: 300, At: now}}, now)
	if f := set.For("б", Dairy); f > factorMost+1e-9 {
		t.Errorf("factor %.3f is above 2", f)
	}
}

func TestDeletionTakesEvidenceBack(t *testing.T) {
	now := time.Now()
	one := []Contribution{{Dish: "каша", Group: WholeGrains, R: -0.3, W: 3, At: now}}
	with := FitFactors(one, now).For("каша", WholeGrains)
	without := FitFactors(nil, now).For("каша", WholeGrains)
	if with >= without || without != 1 {
		t.Errorf("with the record %.3f, without it %.3f", with, without)
	}
}

var simulationDishes = []Line{
	{Name: "каша овсяная на молоке", Group: "whole_grains", Per100: Nutrients{Kcal: 110, Protein: 3.5, Fat: 3.5, Carbs: 16.5}},
	{Name: "гречка отварная", Group: "whole_grains", Per100: Nutrients{Kcal: 110, Protein: 4, Fat: 1.5, Carbs: 20}},
	{Name: "куриная котлета", Group: "poultry", Per100: Nutrients{Kcal: 190, Protein: 17, Fat: 11, Carbs: 5}},
	{Name: "салат овощной", Group: "vegetables_other", Per100: Nutrients{Kcal: 70, Protein: 1.5, Fat: 4, Carbs: 7}},
	{Name: "борщ", Group: "ready_dishes", Per100: Nutrients{Kcal: 50, Protein: 2, Fat: 2, Carbs: 6}},
	{Name: "омлет", Group: "eggs", Per100: Nutrients{Kcal: 170, Protein: 11, Fat: 13, Carbs: 2}},
	{Name: "сырники", Group: "dairy", Per100: Nutrients{Kcal: 220, Protein: 14, Fat: 9, Carbs: 21}},
	{Name: "картофельное пюре", Group: "vegetables_other", Per100: Nutrients{Kcal: 100, Protein: 2, Fat: 4, Carbs: 14}},
	{Name: "рыба запечённая", Group: "fish", Per100: Nutrients{Kcal: 150, Protein: 22, Fat: 6, Carbs: 0}},
	{Name: "плов с курицей", Group: "ready_dishes", Per100: Nutrients{Kcal: 160, Protein: 7, Fat: 6, Carbs: 20}},
	{Name: "кусок торта", Group: "sweets", Per100: Nutrients{Kcal: 350, Protein: 4, Fat: 18, Carbs: 43}},
	{Name: "кефир стакан", Group: "dairy", Per100: Nutrients{Kcal: 55, Protein: 3, Fat: 2.5, Carbs: 4.5}},
}

func simulatedDay(rng *rand.Rand) []Line {
	picked := rng.Perm(len(simulationDishes))[:5+rng.Intn(4)]
	out := make([]Line, 0, len(picked))
	for _, i := range picked {
		out = append(out, simulationDishes[i])
	}
	return out
}

func TestSimulationConverges(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(11))
	const owners, days = 5, 10
	var firstErr, tenthErr float64
	for owner := 0; owner < owners; owner++ {
		scale := math.Exp(rng.Float64()*math.Log(1.5/0.65) + math.Log(0.65))
		var learned []Contribution
		start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		for day := 0; day < days; day++ {
			at := start.Add(time.Duration(day) * 24 * time.Hour)
			factors := FitFactors(learned, at)
			e := &Estimator{Tables: tables, Factors: factors}
			lines := simulatedDay(rng)
			items := make([]Item, len(lines))
			truth := 0.0
			for i, l := range lines {
				items[i] = e.One(l, nil)
				truth += items[i].BaseKcal * scale * math.Exp(rng.NormFloat64()*0.08)
			}
			est := NewEstimate(items)
			miss := math.Abs(est.Kcal()/truth - 1)
			if day == 0 {
				firstErr += miss
			}
			if day == days-1 {
				tenthErr += miss
			}
			for verdicts := 0; verdicts < 6; verdicts++ {
				ratio := est.Kcal() / truth
				var rev Revision
				switch {
				case math.Abs(ratio-1) <= 0.04:
					rev.Verdict = VerdictRight
				case ratio > 1:
					rev.Verdict = VerdictLower
				default:
					rev.Verdict = VerdictHigher
				}
				if _, err := est.Revise(rev, at); err != nil {
					t.Fatal(err)
				}
				if rev.Verdict == VerdictRight {
					break
				}
			}
			if final := math.Abs(est.Kcal()/truth - 1); final > 0.07 {
				t.Errorf("owner %d, day %d: after six verdicts the miss is %.1f%%", owner, day+1, final*100)
			}
			learned = append(learned, est.Contributions(at)...)
		}
	}
	if tenthErr*2 > firstErr {
		t.Errorf("the tenth day is not twice as close: first %.3f, tenth %.3f", firstErr/owners, tenthErr/owners)
	}
}

func TestAFoodNamedInAnotherStateGivesWayToTheSameState(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	peaches := fakeCatalogue{"peach": {
		{ID: "63135140", Name: "Peach, dried", English: "Peach, dried", Per100: Nutrients{Kcal: 239, Protein: 3.6, Fat: 0.8, Carbs: 61}, Match: 0.99},
		{ID: "63135010", Name: "Персик", English: "Peach, raw", Per100: Nutrients{Kcal: 42, Protein: 0.9, Fat: 0.3, Carbs: 10}, Match: 0.99},
	}}
	e := &Estimator{Tables: tables, Foods: peaches}
	for state, want := range map[string]string{"raw": "Персик", "dry": "Peach, dried", "": "Peach, dried"} {
		line := Line{Name: "кусок персика", English: "peach", Group: "fruit", State: state, Guess: 100, GuessLow: 70, GuessHigh: 140}
		if got := e.Estimate(context.Background(), []Line{line}).Items[0]; got.FoodName != want {
			t.Errorf("state %q took %q, want %q", state, got.FoodName, want)
		}
	}
}

func TestAStateFitsTheFoodNamesThatSayTheSame(t *testing.T) {
	for _, c := range []struct {
		state State
		food  string
		fits  bool
	}{
		{StateRaw, "Peach, raw", true}, {StateRaw, "Peach, dried", false}, {StateRaw, "Spinach, cooked", false},
		{StateBaked, "Chicken breast, cooked", true}, {StateBaked, "Potato, roasted", true}, {StateBaked, "Potato, fried", false},
		{StateFried, "Egg, whole, fried with oil", true}, {StateDry, "Rice, white, uncooked", true}, {StateDry, "Rice, white, cooked", false},
		{StateUnknown, "Peach, dried", true}, {StateRaw, "Peach nectar", true},
		{StateBoiled, "Cauliflower, fresh, cooked, no added fat", true}, {StateRaw, "Cauliflower, fresh, cooked, no added fat", false},
	} {
		if got := c.state.Fits(c.food); got != c.fits {
			t.Errorf("%s fits %q: %v", c.state, c.food, got)
		}
	}
}

func TestOilTheFoodRowAlreadyHasIsNotAddedAgain(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	fat := func(english string) float64 {
		eggs := fakeCatalogue{"scrambled eggs": {{ID: "32105000", Name: english, English: english, Per100: Nutrients{Kcal: 190, Protein: 12, Fat: 15, Carbs: 1.5}, Match: 0.99}}}
		e := &Estimator{Tables: tables, Foods: eggs}
		line := Line{Name: "яичница-болтунья", English: "scrambled eggs", Group: "eggs", State: "fried", Flags: []string{"на масле"}, Guess: 120, GuessLow: 90, GuessHigh: 160}
		return e.Estimate(context.Background(), []Line{line}).Items[0].Per100[Fat]
	}
	if got := fat("Egg omelet or scrambled egg, made with oil"); !near(got, 15, 0.01) {
		t.Errorf("a row made with oil got fat %v, want the row's 15", got)
	}
	if got := fat("Egg omelet or scrambled egg, NS as to fat"); got <= 15 {
		t.Errorf("a row silent about fat kept fat %v for eggs fried in oil", got)
	}
}
