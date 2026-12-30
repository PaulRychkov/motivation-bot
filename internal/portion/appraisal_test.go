package portion

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"
)

func plateOfBuckwheat(appraisal Appraisal) Line {
	return Line{Name: "гречка", Amount: "тарелка", Group: "whole_grains", Appraisal: &appraisal}
}

func estimated(t *testing.T, line Line) Item {
	t.Helper()
	return (&Estimator{Tables: loaded(t)}).Estimate(context.Background(), []Line{line}).Items[0]
}

func TestAnAppraisalIsTakenAsItIs(t *testing.T) {
	item := estimated(t, plateOfBuckwheat(Appraisal{
		Grams: 230, Low: 200, High: 280, Kcal: 131, Protein: 4.2, Fat: 3.1, Carbs: 21.5, Fiber: 2.2, Why: "тарелка гарнира", Source: "https://buckwheat.example",
	}))
	if item.Evidence != EvidenceAppraised || item.Grams.Mid != 230 || item.Grams.Low != 200 || item.Grams.High != 280 || item.Locked() {
		t.Errorf("the weight: %s %+v", item.Evidence, item.Grams)
	}
	if want := math.Log(280.0/200.0) / (2 * intervalZ); !near(item.Grams.Sigma, want, 1e-9) {
		t.Errorf("sigma %v, want %v", item.Grams.Sigma, want)
	}
	for key, want := range map[string]float64{Kcal: 131, Protein: 4.2, Fat: 3.1, Carbs: 21.5, Fiber: 2.2} {
		if item.Per100[key] != want {
			t.Errorf("%s per 100 g is %v, want %v", key, item.Per100[key], want)
		}
	}
	if item.Per100["iron"] <= 0 || item.Per100[saturatedKey] > item.Per100[Fat] || item.Per100[Sugar] > item.Per100[Carbs] {
		t.Errorf("micronutrients: %v", item.Per100)
	}
	if item.Basis != "тарелка гарнира" || item.Origin != "источник: https://buckwheat.example" || item.Approx || item.Pieces != 0 || item.Scale != 0 {
		t.Errorf("the words about the row: %q %q %v %v %v", item.Basis, item.Origin, item.Approx, item.Pieces, item.Scale)
	}
	if item.Per100Sigma != sigmaMatch || !near(item.Per100Lo*item.Per100Hi, 131*131, 1e-6) || item.Per100Lo >= 131 {
		t.Errorf("the band of energy: %v %v %v", item.Per100Sigma, item.Per100Lo, item.Per100Hi)
	}
}

func TestAWeightSaidInWordsIsStated(t *testing.T) {
	item := estimated(t, plateOfBuckwheat(Appraisal{Grams: 150, Low: 100, High: 200, Kcal: 110, Protein: 4, Fat: 1, Carbs: 21, Weighed: true, Why: "отварная"}))
	if item.Evidence != EvidenceStated || item.Grams != NewInterval(150, sigmaStated) || item.Basis != "150 г, вес из твоих слов; отварная" || item.Origin != "" {
		t.Errorf("%s %+v %q %q", item.Evidence, item.Grams, item.Basis, item.Origin)
	}
	if bare := estimated(t, plateOfBuckwheat(Appraisal{Grams: 150, Kcal: 110, Weighed: true})); bare.Basis != "150 г, вес из твоих слов" {
		t.Errorf("%q", bare.Basis)
	}
}

func TestMissingOrInvertedLimitsAreDerived(t *testing.T) {
	usual := NewInterval(200, sigmaGroup)
	for name, limits := range map[string][2]float64{"missing": {0, 0}, "inverted": {300, 100}} {
		got := estimated(t, plateOfBuckwheat(Appraisal{Grams: 200, Low: limits[0], High: limits[1], Kcal: 110})).Grams
		if !near(got.Low, usual.Low, 1e-9) || got.Mid != 200 || !near(got.High, usual.High, 1e-9) || !near(got.Sigma, sigmaGroup, 1e-9) {
			t.Errorf("%s limits gave %+v", name, got)
		}
	}
	if got := estimated(t, plateOfBuckwheat(Appraisal{Grams: 200, Low: 200, High: 200, Kcal: 110})).Grams; got.Sigma != rangedSigmaLeast {
		t.Errorf("a range of one number keeps sigma %v", got.Sigma)
	}
	if got := estimated(t, plateOfBuckwheat(Appraisal{Kcal: 110})); got.Evidence == EvidenceAppraised || got.Kcal() <= 0 {
		t.Errorf("an appraisal without a weight replaced the tables: %s %v", got.Evidence, got.Kcal())
	}
}

func TestMicronutrientsFollowTheAppraisedMacros(t *testing.T) {
	table := Nutrients{
		Kcal: 100, Protein: 4, Fat: 2, Carbs: 20, Fiber: 3, Sugar: 10, AddedSugar: 5, saturatedKey: 1.9,
		"trans": 0.1, "cholesterol": 20, "omega3": 0.2, "epa_dha": 0.04, waterKey: 70, "iron": 1, "salt": 0.5,
	}
	for name, c := range map[string]struct{ macros, want Nutrients }{
		"each group by its own macro": {
			Nutrients{Kcal: 200, Protein: 10, Fat: 1, Carbs: 40, Fiber: 1},
			Nutrients{saturatedKey: 0.95, "trans": 0.05, "cholesterol": 10, "omega3": 0.1, "epa_dha": 0.02, Sugar: 20, AddedSugar: 10, waterKey: 49, "iron": 2, "salt": 1},
		},
		"a wrong match cannot explode": {
			Nutrients{Kcal: 900, Protein: 0, Fat: 0.1, Carbs: 2, Fiber: 0},
			Nutrients{saturatedKey: 0.1, "trans": 0.025, "cholesterol": 5, "omega3": 0.05, "epa_dha": 0.01, Sugar: 2, AddedSugar: 1.25, waterKey: 70, "iron": 4, "salt": 2},
		},
	} {
		got := borrowedMicros(table, c.macros)
		for key, want := range c.macros {
			if got[key] != want {
				t.Errorf("%s: %s is %v, the appraisal says %v", name, key, got[key], want)
			}
		}
		for key, want := range c.want {
			if !near(got[key], want, 1e-9) {
				t.Errorf("%s: %s is %v, want %v", name, key, got[key], want)
			}
		}
	}
}

func TestAnAppraisedRowIsTrustedButNotPastPhysics(t *testing.T) {
	tables := loaded(t)
	trusted := estimated(t, plateOfBuckwheat(Appraisal{Grams: 2000, Kcal: 50, Protein: 0, Fat: 0, Carbs: 0}))
	if wrong := Impossible(tables, []Item{trusted}); len(wrong) != 0 {
		t.Errorf("what the agent has checked was refused: %v", wrong)
	}
	dense := estimated(t, plateOfBuckwheat(Appraisal{Grams: 100, Kcal: 950, Protein: 50, Fat: 50, Carbs: 20}))
	if wrong := Impossible(tables, []Item{dense}); len(wrong) != 2 {
		t.Errorf("macros over 100 g and more energy than fat: %v", wrong)
	}
	huge := estimated(t, plateOfBuckwheat(Appraisal{Grams: 5000, Kcal: 200, Protein: 10, Fat: 5, Carbs: 30}))
	if wrong := Impossible(tables, []Item{huge}); len(wrong) != 2 {
		t.Errorf("a day of 10000 kcal and 500 g of protein: %v", wrong)
	}
}

func TestAnAppraisedLineIsNotSplit(t *testing.T) {
	tables := loaded(t)
	line := Line{Name: "гречка с котлетой"}
	if len(tables.Split(line)) != 2 {
		t.Fatalf("the line without an appraisal: %+v", tables.Split(line))
	}
	line.Appraisal = &Appraisal{Grams: 300, Kcal: 170}
	if got := tables.Split(line); len(got) != 1 {
		t.Errorf("an appraised line was split: %+v", got)
	}
}

func TestANewAppraisalReplacesARowAndLeavesAStep(t *testing.T) {
	e, now := &Estimator{Tables: loaded(t)}, time.Now()
	est := NewEstimate(e.Estimate(context.Background(), []Line{
		plateOfBuckwheat(Appraisal{Grams: 230, Kcal: 130, Protein: 4, Fat: 3, Carbs: 21}), {Name: "компот", Amount: "стакан", Group: "drinks"},
	}).Items)
	before := est.Kcal()
	line := est.Items[0].AsTold()
	line.Appraisal = &Appraisal{Grams: 120, Kcal: 130, Protein: 4, Fat: 3, Carbs: 21, Weighed: true}
	est.Replace(0, e.One(line, nil), now)
	want := Step{Verdict: VerdictReread, Item: "гречка", Grams: 230, Before: before, After: est.Kcal(), At: now}
	if len(est.History) != 1 || est.History[0] != want || est.Items[0].Grams.Mid != 120 || !near(before-est.Kcal(), 143, 0.5) {
		t.Errorf("history %+v, row %+v", est.History, est.Items[0].Grams)
	}
}

func TestNamedGramsStayInTheAppraisal(t *testing.T) {
	e := &Estimator{Tables: loaded(t)}
	appraisal := Appraisal{Grams: 230, Low: 200, High: 280, Kcal: 130, Protein: 4, Fat: 3, Carbs: 21}
	est := NewEstimate([]Item{e.One(plateOfBuckwheat(appraisal), nil)})
	first := est.Items[0].Told.Appraisal
	est.EditGrams(0, 90, time.Now())
	row := stored(t, est.Items[0])
	if got := row.Told.Appraisal; got.Grams != 90 || got.Low != 0 || got.High != 0 || !got.Weighed || first.Grams != 230 {
		t.Errorf("the appraisal after grams were named: %+v, the one before %+v", got, first)
	}
	if again := e.One(row.AsTold(), nil); again.Grams.Mid != 90 || again.Evidence != EvidenceStated || !near(again.Kcal(), 117, 0.5) {
		t.Errorf("rebuilt: %+v %s", again.Grams, again.Evidence)
	}
}

func TestAStateStoredWithLearnedFactorsStillLoads(t *testing.T) {
	raw := `{"items":[{"Name":"плов","Dish":"плов","Group":"ready_dishes","Evidence":"usual","FirstEvidence":"usual",
		"Grams":{"Low":200,"Mid":250,"High":320,"Sigma":0.15},"Per100":{"kcal":160},"Factor":1.2,"BaseKcal":333,"Sure":true,
		"Told":{"name":"плов","amount":"тарелка"}}],"first":400,"closed":true,"history":[{"verdict":"right","before":400,"after":400,"at":"2026-12-01T10:00:00Z"}]}`
	var est Estimate
	if err := json.Unmarshal([]byte(raw), &est); err != nil {
		t.Fatal(err)
	}
	if est.Kcal() != 400 || est.First != 400 || !est.Closed || est.Items[0].Words() != "тарелка" || est.Items[0].Appraised() || !est.Judged("плов") {
		t.Errorf("%+v", est)
	}
}

func TestTheTotalIsTheSumOfTheRowsHeSees(t *testing.T) {
	row := Item{Grams: Interval{Mid: 100}, Per100: Nutrients{Kcal: 100.4, Protein: 10.4, Fat: 1.5, Carbs: 3.4, Fiber: 0.6}}
	est := NewEstimate([]Item{row, row, row})
	if got, want := est.Totals(), (Totals{Kcal: 300, Protein: 30, Fat: 6, Carbs: 9, Fiber: 3}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestTheBasisNamesBothSourcesAndTheAddressOnce(t *testing.T) {
	item := estimated(t, plateOfBuckwheat(Appraisal{Grams: 150, Kcal: 110, Weighed: true, Why: "отварная", Source: "https://buckwheat.example", WeightFrom: "упаковка на фото", FoodFrom: "страница https://buckwheat.example"}))
	if item.Basis != "вес: упаковка на фото; состав: страница https://buckwheat.example, 110 ккал на 100 г; отварная" || item.Origin != "" {
		t.Errorf("%q %q", item.Basis, item.Origin)
	}
}
