package foodphoto

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func sampleBlock() Block {
	return Block{Number: 1, Photos: []int{1}, Items: []models.MealItem{
		{Name: "куриная грудка жареная", Group: "poultry", State: "fried", Flags: []string{"на масле"}, Guess: 150, GuessLow: 95, GuessHigh: 235, Food: "Курица", Per100: map[string]float64{"kcal": 190, "protein": 28, "fat": 8, "carbs": 0}},
		{Name: "рис отварной", Group: "refined_grains", State: "boiled", Guess: 180, GuessLow: 115, GuessHigh: 280, Per100: map[string]float64{"kcal": 130}},
	}}
}

func TestABlockWithoutAdditionsIsPassedOnUnchanged(t *testing.T) {
	block := sampleBlock()
	got := block.Merge(nil)
	if !reflect.DeepEqual(got, block.Items) {
		t.Fatalf("got %+v, want %+v", got, block.Items)
	}
	got[0].Flags[0] = "changed"
	got[1].Per100["kcal"] = 1
	if block.Items[0].Flags[0] != "на масле" || block.Items[1].Per100["kcal"] != 130 {
		t.Error("the merge shares memory with the block")
	}
}

func TestAnAddedProductIsAppended(t *testing.T) {
	block := sampleBlock()
	juice := models.MealItem{Name: "сок апельсиновый", Amount: "200мл", Per100: map[string]float64{"kcal": 45}}
	got := block.Merge([]models.MealItem{juice})
	if len(got) != 3 || !reflect.DeepEqual(got[:2], block.Items) || got[2].Name != "сок апельсиновый" || got[2].Amount != "200мл" {
		t.Errorf("got %+v", got)
	}
}

func TestASpokenWeightChangesOnlyTheNamedItem(t *testing.T) {
	block := sampleBlock()
	got := block.Merge([]models.MealItem{{Name: "рис", Grams: 250, Guess: 999, Per100: map[string]float64{"kcal": 1}}})
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	rice := got[1]
	if rice.Grams != 250 || rice.Guess != 0 || rice.GuessLow != 0 || rice.GuessHigh != 0 || rice.Per100["kcal"] != 130 || rice.Name != "рис отварной" {
		t.Errorf("rice %+v", rice)
	}
	if !reflect.DeepEqual(got[0], block.Items[0]) {
		t.Errorf("the chicken changed: %+v", got[0])
	}
}

func TestASpokenAmountReplacesThePhotoWeight(t *testing.T) {
	block := sampleBlock()
	got := block.Merge([]models.MealItem{{Name: "рис отварной", Amount: " половина "}})
	if rice := got[1]; rice.Amount != "половина" || rice.Grams != 0 || rice.Guess != 0 || rice.GuessHigh != 0 {
		t.Errorf("rice %+v", rice)
	}
}

func TestFlagsFromTheCaptionAreAddedOnce(t *testing.T) {
	block := sampleBlock()
	got := block.Merge([]models.MealItem{{Name: "куриная грудка", Flags: []string{"без масла", "на масле", " "}}})
	chicken := got[0]
	if !reflect.DeepEqual(chicken.Flags, []string{"на масле", "без масла"}) {
		t.Errorf("flags %v", chicken.Flags)
	}
	if chicken.Guess != 150 || chicken.GuessLow != 95 || chicken.GuessHigh != 235 {
		t.Errorf("the photo weight was lost: %+v", chicken)
	}
}

func TestACopyOfTheBlockItemChangesNothing(t *testing.T) {
	block := sampleBlock()
	got := block.Merge([]models.MealItem{{Name: "рис отварной", Guess: 180, GuessLow: 115, GuessHigh: 280, Per100: map[string]float64{"kcal": 130}}})
	if !reflect.DeepEqual(got, block.Items) {
		t.Errorf("got %+v", got)
	}
}

func TestAnUnknownBlockNumberIsAClearError(t *testing.T) {
	shelf := &Shelf{}
	shelf.Put("run", []Block{sampleBlock()})
	_, err := shelf.Find("run", 2)
	if err == nil || !strings.Contains(err.Error(), "блока фото 2 нет") || !strings.Contains(err.Error(), "есть блоки: 1") {
		t.Errorf("error %v", err)
	}
	_, err = shelf.Find("another run", 1)
	if err == nil || !strings.Contains(err.Error(), "не разбиралось") {
		t.Errorf("error %v", err)
	}
	block, err := shelf.Find("run", 1)
	if err != nil || block.Number != 1 || len(block.Items) != 2 {
		t.Errorf("block %+v, error %v", block, err)
	}
}

func TestTheShelfHandsOutCopies(t *testing.T) {
	shelf := &Shelf{}
	shelf.Put("run", []Block{sampleBlock()})
	first, _ := shelf.Find("run", 1)
	first.Items[0].Flags[0] = "changed"
	first.Items[1].Per100["kcal"] = 1
	second, _ := shelf.Find("run", 1)
	if second.Items[0].Flags[0] != "на масле" || second.Items[1].Per100["kcal"] != 130 {
		t.Error("the shelf shares memory with its readers")
	}
}

func TestTheShelfForgetsOldRunsAndKeepsAFewest(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	shelf := &Shelf{TTL: time.Minute, Limit: 2, Now: func() time.Time { return now }}
	shelf.Put("old", []Block{sampleBlock()})
	now = now.Add(2 * time.Minute)
	if _, err := shelf.Find("old", 1); err == nil {
		t.Error("an expired run is still on the shelf")
	}
	shelf.Put("a", []Block{sampleBlock()})
	now = now.Add(time.Second)
	shelf.Put("b", []Block{sampleBlock()})
	now = now.Add(time.Second)
	shelf.Put("c", []Block{sampleBlock()})
	if _, err := shelf.Find("a", 1); err == nil {
		t.Error("the oldest run was not dropped over the limit")
	}
	for _, key := range []string{"b", "c"} {
		if _, err := shelf.Find(key, 1); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestEmptyPutsAreIgnored(t *testing.T) {
	shelf := &Shelf{}
	shelf.Put("", []Block{sampleBlock()})
	shelf.Put("run", nil)
	if _, err := shelf.Find("run", 1); err == nil {
		t.Error("an empty put was stored")
	}
}
