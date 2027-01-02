package logic

import (
	"strings"
	"testing"
	"time"
)

func TestADayBarelySeenGetsNoScoreAndNoBlame(t *testing.T) {
	in := goodDayInput()
	in.Phone, in.PhoneSummary, in.Health, in.Sessions, in.Pomodoro = nil, nil, nil, nil, nil
	in.Tasks = in.Tasks[4:]
	in.Laptop = &LaptopReport{
		Segments:   1,
		Totals:     LaptopTotals{Useful: 70 * 60},
		Activities: []LaptopActivity{{Activity: "программирование", Kind: "useful", Category: "programming", Seconds: 70 * 60}},
		Timeline:   []LaptopSpan{{Start: at(10, 0, 0), End: at(11, 10, 0), Kind: "useful", Activity: "программирование"}},
	}
	r := BuildDayReport(in)
	text := RenderDayReport(r)
	if r.Score != nil || !strings.Contains(text, "данных почти нет") {
		t.Errorf("score %v of a day seen by %d%%:\n%s", r.Score, r.CoveragePercent, text)
	}
	for _, blame := range []string{"Не двигаются", "В этот день не начато", "Перерыв посреди", "полезной работы не было", "Первая работа только", "меньше обычного", " 0 из"} {
		if strings.Contains(text, blame) {
			t.Errorf("%q about time nobody saw:\n%s", blame, text)
		}
	}
	if !strings.Contains(text, "Не видно") {
		t.Errorf("what is missing is named:\n%s", text)
	}
}

func TestAnUpdatedReportSaysWhen(t *testing.T) {
	const text = "Итог дня, ср 30.12\n\nСледующий шаг: зал."
	at := time.Date(2026, 12, 31, 1, 15, 0, 0, time.UTC)
	marked := MarkUpdated(text, "2026-12-30", at)
	if !strings.HasSuffix(marked, "Дополнен 31.12 в 01:15.") || WithoutUpdateMark(marked) != text || WithoutUpdateMark(text) != text {
		t.Errorf("%q", marked)
	}
	if same := MarkUpdated(text, "2026-12-31", at); !strings.HasSuffix(same, "Дополнен в 01:15.") {
		t.Errorf("%q", same)
	}
}
