package appraise

import (
	"slices"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAlcoholBringsItsCalories(t *testing.T) {
	m := &model{answers: []string{answer(`{"n":1,"grams":100,"kcal100":40,"carbs100":10,"alcohol100":12,"kcal":40}`)}}
	got := appraised(t, m, Sheet{Rows: []Row{{Name: "вишнёвая настойка"}}})
	near(t, "kcal", got[0].Kcal, 124)
	near(t, "alcohol", got[0].Alcohol, 12)
	if !strings.Contains(m.asked[len(m.asked)-1].Messages[len(m.asked[len(m.asked)-1].Messages)-1].Content, "не сходятся с БЖУ и спиртом (124)") {
		t.Error("the model was not told that the spirit counts")
	}
}

func TestADrinkWithoutItsSpiritIsAskedForIt(t *testing.T) {
	without := answered{Grams: 100, Kcal100: 176, Carbs: 17, Kcal: 176}
	if !slices.ContainsFunc(without.faults(Row{}), func(f string) bool { return strings.Contains(f, "alcohol100") }) {
		t.Errorf("faults %q do not ask for the spirit", without.faults(Row{}))
	}
	with := without
	with.Alcohol = 15.4
	if faults := with.faults(Row{}); len(faults) != 0 {
		t.Errorf("spirit did not make the calories agree: %q", faults)
	}
}

func TestHisFiguresAreNotRaisedBySpirit(t *testing.T) {
	a := answered{Grams: 500, Kcal100: 43, Carbs: 3.5, Alcohol: 4, Kcal: 215}
	label := a.settled(Row{Recipe: &models.Appraisal{Kcal: 40, Carbs: 3, Alcohol: 4}})
	near(t, "label kcal", label.Kcal, 40)
	named := a.settled(Row{Told: Told{Kcal100: 30}})
	near(t, "named kcal", named.Kcal, 30)
}
