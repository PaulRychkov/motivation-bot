package gate

import (
	"context"
	"strings"
	"testing"
)

func TestTheJudgeIsToldAboutAScoreThatNoDataHolds(t *testing.T) {
	for draft, unknown := range map[string]string{
		"Клетчатки мало. Оценка: 4 из 10.":                   "4 из 10",
		"Оценка дня 7,5 из 10, помидоров 5 из 10.":           "5 из 10",
		"Оценка дня 7.5 из 10.":                              "",
		"Сделано 5 из 10 помидоров.":                         "",
		"По еде день слабый: белка 112 из 152 г, оценки нет": "",
	} {
		o := &oracle{answers: []string{allDone}}
		k := keeper(o, "Оценка какая")
		k.State = "Отчёт за 27.12: оценка дня 7,5 из 10."
		if r, err := k.Rule(context.Background(), nil, draft); err != nil || !r.Passed() {
			t.Fatalf("%q: %+v, %v", draft, r, err)
		}
		_, noticed, _ := strings.Cut(o.asked[0].Messages[1].Content, noticedTitle)
		if (unknown == "") != (noticed == "") || !strings.Contains(noticed, unknown) {
			t.Errorf("%q: %q", draft, noticed)
		}
	}
}
