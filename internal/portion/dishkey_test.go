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
