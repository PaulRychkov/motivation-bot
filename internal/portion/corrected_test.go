package portion

import (
	"math"
	"testing"
	"time"
)

func TestALearnedCorrectionIsNotHidden(t *testing.T) {
	learned := FactorSet{Dishes: map[string]Factor{DishKey(loaded(t), "фрикадельки"): {Log: math.Log(1.25)}}}
	bigger := meatballs(t, learned, nil)
	if got := bigger.Corrected(); math.Abs(got-1.25) > 0.01 {
		t.Errorf("a portion made 1.25 times bigger says %.2f", got)
	}
	if got := meatballs(t, FactorSet{}, nil).Corrected(); got != 1 {
		t.Errorf("an ordinary portion says %.2f", got)
	}
	est := NewEstimate([]Item{bigger})
	est.EditGrams(0, 120, time.Now())
	if got := est.Items[0].Corrected(); got != 1 {
		t.Errorf("a weight he named says %.2f", got)
	}
}
