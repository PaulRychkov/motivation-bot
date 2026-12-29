package brand

import (
	"testing"
	"time"
)

func TestAPageOfADrinkWithSpiritIsBelieved(t *testing.T) {
	said := claim{
		URL: "https://example.com/cider", SameProduct: true, Kcal: number{43, true}, Protein: number{0, true}, Fat: number{0, true},
		Carbs: number{3.5, true}, Strength: number{4.7, true}, Quote: "на 100 мл 43 ккал, белки 0, жиры 0, углеводы 3,5",
	}
	kept, ok := screen(said)
	if !ok {
		t.Fatal("the page of a drink with spirit was thrown away")
	}
	if food := foodOf("cider", Query{Product: "сидр"}, group{kept}, time.Now()); food.Alcohol != 3.7 {
		t.Errorf("%v g of spirit kept", food.Alcohol)
	}
}
