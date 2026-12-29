package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestUndoReturnsTheRecordExactlyAsItWasBeforeThisReply(t *testing.T) {
	k := dinner()
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) {
		s.Asked, s.Undo = "штрудель 100 грамм, нет, 90 грамм", NewMealUndo()
	})
	for _, grams := range []string{"100", "90"} {
		if _, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"of":"штрудель","grams":`+grams+`,"from":"сказал сам"}]}`); err != nil {
			t.Fatal(err)
		}
	}
	out, err := do(t, desk, "edit_meal", `{"undo":true}`)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Возвращено, как было", "штрудель: было 90 г и 225 ккал, стало 150 г и 375 ккал")
	back := k.last()
	if got := back.Items[0].Appraisal; back.Record != keptRecord || back.Title != "Ужин" || got.Grams != 150 || got.Low != 120 || got.High != 180 || got.Fat != 12 || got.Weighed {
		t.Fatalf("%+v %+v", back, got)
	}
}

func TestUndoRemovesWhatThisReplyRecorded(t *testing.T) {
	k := &kitchen{}
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) { s.Asked, s.Undo = "борщ", NewMealUndo() })
	if _, err := do(t, desk, "log_meal", `{"items":[{"name":"борщ"}]}`); err != nil {
		t.Fatal(err)
	}
	if out, err := do(t, desk, "edit_meal", `{"undo":true}`); err != nil || !k.deleted || !strings.Contains(out, "Удалена целиком") {
		t.Fatalf("%q, %v, deleted %v", out, err, k.deleted)
	}
}

func TestThereIsNothingToUndoInAnUntouchedRecord(t *testing.T) {
	k := dinner()
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) { s.Undo = NewMealUndo() })
	if _, err := do(t, desk, "edit_meal", `{"undo":true}`); err == nil || !strings.Contains(err.Error(), "возвращать нечего") || len(k.reports) != 0 {
		t.Fatalf("%v, saved %d", err, len(k.reports))
	}
}

func TestARowIsChangedOnlyWhenItIsTheFoodItIsCalled(t *testing.T) {
	k := dinner()
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) { s.Asked = "100 грамм" })
	if _, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"of":"булочка","grams":100}]}`); err == nil || !strings.Contains(err.Error(), "«булочка» — строка 2") {
		t.Errorf("another row: %v", err)
	}
	if _, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"of":"плов","grams":100}]}`); err == nil || !strings.Contains(err.Error(), "«плов» в этой записи нет") {
		t.Errorf("another record: %v", err)
	}
	if len(k.reports) != 0 {
		t.Errorf("saved %d", len(k.reports))
	}
}

func TestNumbersFromAPageThatDidNotOpenAreNotASource(t *testing.T) {
	k := &kitchen{}
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) {
		s.Page = func(context.Context, string) (string, string, error) { return "", "", errors.New("timeout") }
	})
	_, err := do(t, desk, "log_meal", `{"items":[{"name":"компот","per_100":{"kcal":40,"carbs":10},"grams":200,"from":"https://food.example/compote"}]}`)
	if err == nil || !strings.Contains(err.Error(), "не открывается") || len(k.reports) != 0 {
		t.Fatalf("%v, saved %d", err, len(k.reports))
	}
}
