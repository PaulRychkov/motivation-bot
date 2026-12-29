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

func TestWordsBesidesTheWeightSendTheRowToTheAppraiserWithItsComposition(t *testing.T) {
	k, n := &kitchen{}, &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) {
		s.Asked = "съел пачку 140 г, бульон оставил, и печенье 30 г"
	})
	if _, err := do(t, desk, "log_meal", `{"items":[
		{"name":"лапша","amount":"пачку 140 г, бульон оставил","grams":140,"per_100":{"kcal":380,"protein":8,"fat":14,"carbs":55},"from":"этикетка на фото"},
		{"name":"печенье","amount":"30 г","grams":30,"per_100":{"kcal":450,"protein":6,"fat":18,"carbs":66},"from":"этикетка на фото"}]}`); err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 1 || len(n.sheets[0].Rows) != 1 {
		t.Fatalf("only the partly eaten row is judged: %+v", n.sheets)
	}
	if row := n.sheets[0].Rows[0]; row.Name != "лапша" || row.Recipe == nil || row.Recipe.Kcal != 380 || row.Told.Grams != 140 || !row.Told.Partial {
		t.Errorf("%+v %+v", row, row.Recipe)
	}
}

func TestAnEditWithMoreThanAWeightKeepsTheCompositionAndAsksForThePortion(t *testing.T) {
	k, n := dinner(), &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "штруделя было 100 г, начинку оставил" })
	if _, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"grams":100,"amount":"100 г, начинку оставил"}]}`); err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 1 || len(n.sheets[0].Rows) != 1 {
		t.Fatalf("%+v", n.sheets)
	}
	if row := n.sheets[0].Rows[0]; row.Recipe == nil || row.Recipe.Kcal != 250 || row.Told.Grams != 100 || !row.Told.Partial {
		t.Errorf("%+v %+v", row, row.Recipe)
	}
}

func TestTheAppraiserSeesHowTheWeightWasToldEvenAfterARename(t *testing.T) {
	k, n := &kitchen{}, &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "пожарил 250 г сырой рыбы. потом чай" })
	if _, err := do(t, desk, "log_meal", `{"items":[{"name":"рыба жареная","amount":"250 г","grams":250}]}`); err != nil {
		t.Fatal(err)
	}
	if told := n.sheets[0].Rows[0].Told; told.Phrase != "пожарил 250 г сырой рыбы" {
		t.Errorf("%+v", told)
	}
}

func TestEveryRowTellsWhereItsWeightAndItsCompositionCameFrom(t *testing.T) {
	k, n := &kitchen{}, &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) {
		s.Asked = "печенье 30 г, пачка на фото и борщ"
		s.Recognized = func() string { return "на упаковке: 140 г, 380 ккал на 100 г" }
	})
	if _, err := do(t, desk, "log_meal", `{"items":[
		{"name":"печенье","amount":"30 г","grams":30,"per_100":{"kcal":450,"protein":6,"fat":18,"carbs":66},"from":"https://shop.example/cookie"},
		{"name":"лапша","grams":140,"per_100":{"kcal":380,"protein":8,"fat":14,"carbs":55},"from":"этикетка на фото"},
		{"name":"борщ"}]}`); err != nil {
		t.Fatal(err)
	}
	want := [][2]string{{"его слова", "страница https://shop.example/cookie"}, {"упаковка на фото", "этикетка на фото"}, {"обычная порция", "оценка"}}
	for i, it := range k.last().Items {
		if got := it.Appraisal; got.WeightFrom != want[i][0] || got.FoodFrom != want[i][1] {
			t.Errorf("%s: %q / %q, want %v", it.Name, got.WeightFrom, got.FoodFrom, want[i])
		}
	}
}
