package portion

import "testing"

func TestTheKeyOfADishForgetsWhereItWasServed(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	key := DishKey(tables, "круассан миндальный")
	for _, name := range []string{"Круассан миндальный из кофейни", "миндальный круассан", "маленький круассан миндальный в кафе"} {
		if got := DishKey(tables, name); got != key {
			t.Errorf("%s: %q, want %q", name, got, key)
		}
	}
	for _, name := range []string{"круассан шоколадный", "круассан", "кофейный торт"} {
		if DishKey(tables, name) == key {
			t.Errorf("%s is taken for another dish", name)
		}
	}
}

func TestAReferenceIsTheSameDishAndNothingBroader(t *testing.T) {
	tables, err := DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"борщ в столовой":         "борщ с капустой и картофелем",
		"компот":                  "компот из сухофруктов",
		"рис отварной":            "рис отварной",
		"капучино без сахара":     "капучино",
		"котлета с макаронами":    "",
		"торт из сухофруктов":     "",
		"греча с котлетой":        "",
		"боул с тунцом и авокадо": "",
	} {
		if got, _ := tables.Reference(name); found(tables, name) != (want != "") || want != "" && got.NameRU != want {
			t.Errorf("%s: %q, want %q", name, got.NameRU, want)
		}
	}
}

func found(t *Tables, name string) bool {
	_, ok := t.Reference(name)
	return ok
}
