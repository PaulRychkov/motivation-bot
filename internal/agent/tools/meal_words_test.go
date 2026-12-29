package tools

import "testing"

func TestAWeightToldInWordsIsFixedAndNothingUnsaidJoinsTheName(t *testing.T) {
	k, n := &kitchen{}, &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "ещё был протеин 30г, чай и каша на молоке" })
	if _, err := do(t, desk, "log_meal", `{"items":[
		{"name":"протеин (порошок) с водой","amount":"30 г"},
		{"name":"чай с сахаром","amount":"300 мл"},
		{"name":"каша на молоке"}]}`); err != nil {
		t.Fatal(err)
	}
	rows := n.sheets[0].Rows
	if rows[0].Name != "протеин (порошок)" || rows[0].Told.Grams != 30 {
		t.Errorf("his weight or the name: %q %+v", rows[0].Name, rows[0].Told)
	}
	if rows[1].Name != "чай" || rows[1].Told.ML != 0 {
		t.Errorf("a volume he did not name, or unsaid sugar: %q %+v", rows[1].Name, rows[1].Told)
	}
	if rows[2].Name != "каша на молоке" || k.last().Items[0].Name != "протеин (порошок)" {
		t.Errorf("what he said stays: %q, saved %q", rows[2].Name, k.last().Items[0].Name)
	}
}

func TestAWeightInTheWordsOfAnEditNeedsNoAppraiser(t *testing.T) {
	k, n := dinner(), &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "штруделя было 120 г" })
	if _, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"amount":"120 г"}],"add":[{"name":"чай с лимоном"}]}`); err != nil {
		t.Fatal(err)
	}
	items := k.last().Items
	if items[0].Appraisal.Grams != 120 || !items[0].Appraisal.Weighed {
		t.Errorf("%+v", items[0].Appraisal)
	}
	if len(n.sheets) != 1 || len(n.sheets[0].Rows) != 1 || n.sheets[0].Rows[0].Name != "чай с лимоном" {
		t.Errorf("only the added food is appraised: %+v", n.sheets)
	}
}
