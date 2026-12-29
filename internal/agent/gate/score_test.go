package gate

import (
	"context"
	"testing"
)

func TestAScoreThatNoDataHoldsIsHeld(t *testing.T) {
	for draft, held := range map[string]bool{
		"Клетчатки мало. Оценка: 4 из 10.":                   true,
		"Оценка дня 7,5 из 10, помидоров 5 из 10.":           true,
		"Оценка дня 7.5 из 10.":                              false,
		"Сделано 5 из 10 помидоров.":                         false,
		"По еде день слабый: белка 112 из 152 г, оценки нет": false,
	} {
		o := &oracle{answers: []string{`{"done":true}`}}
		k := keeper(o, "Оценка какая")
		k.State = "Отчёт за 27.12: оценка дня 7,5 из 10."
		r, err := k.Rule(context.Background(), nil, draft)
		if err != nil || r.Passed() == held {
			t.Errorf("%q: held %v, want %v (%v)", draft, !r.Passed(), held, err)
		}
	}
	o := &oracle{answers: []string{`{"done":true}`}}
	if r, _ := keeper(o, "оцени мой день по шкале от 1 до 10").Rule(context.Background(), nil, "Оценка 6 из 10: белка мало."); !r.Passed() {
		t.Error("a score he asked for was held")
	}
}
