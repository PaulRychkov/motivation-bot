package portion

import "testing"

func TestFiguresHeNamedAreNotRefusedAsImpossible(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	row := func(named ...string) []Item {
		a := &Appraisal{Grams: 30, Kcal: 500, Protein: 133, Fat: 10, Carbs: 20, Named: named}
		return []Item{{Name: "вафля", Grams: NewInterval(30, sigmaStated), Per100: a.macros(), Told: &Line{Appraisal: a}}}
	}
	if wrong := Impossible(tables, row(Protein)); len(wrong) != 0 {
		t.Errorf("his own figure is refused: %v", wrong)
	}
	if wrong := Impossible(tables, row()); len(wrong) == 0 {
		t.Error("an impossible appraisal passes")
	}
}
