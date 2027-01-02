package logic

import (
	"strings"
	"testing"
	"time"
)

func TestStudyText(t *testing.T) {
	cases := []struct {
		name  string
		study *StudyLine
		want  string
	}{
		{"сервер учёбы не подключён", nil, ""},
		{"урок и карточки", &StudyLine{Minutes: 25, Answers: 34, Lessons: []string{"Горутины"}, WeekDays: 3, WeekGoal: 5, WeekStreak: 2},
			"Учёба 25 мин: урок «Горутины», 34 ответа, на этой неделе 3 дня из 5, недель подряд 2"},
		{"меньше минуты", &StudyLine{Answers: 1, WeekDays: 1, WeekGoal: 5}, "Учёба 1 мин: 1 ответ, на этой неделе 1 день из 5"},
		{"не занимался, неделя не набрана", &StudyLine{CardsLeft: 34, WeekDays: 2, WeekGoal: 5}, "Учёба: в этот день не было, на этой неделе 2 дня из 5"},
		{"не занимался, цель недели уже выполнена", &StudyLine{WeekDays: 5, WeekGoal: 5}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := studyText(tc.study); got != tc.want {
				t.Errorf("получено %q, ожидалось %q", got, tc.want)
			}
		})
	}
	in := goodDayInput()
	in.Study = &StudyLine{Minutes: 25, Answers: 34, WeekDays: 3, WeekGoal: 5}
	if text := RenderDayReport(BuildDayReport(in)); !strings.Contains(text, "\nУчёба 25 мин: 34 ответа") {
		t.Errorf("в отчёте нет строки об учёбе:\n%s", text)
	}
}

func TestPhoneStudyIsUseful(t *testing.T) {
	if got := NormalizeCategory("dev.rychkov.study", "productivity"); got != categoryStudy {
		t.Fatalf("категория приложения учёбы: %q", got)
	}
	r := BuildDayReport(DayReportInput{
		Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0),
		Phone: phoneOf(10, phoneApp("Учёба", categoryStudy, 18, 0, 18, 25), phoneApp("Chrome", "browser", 19, 0, 19, 30)),
	})
	if r.ProductiveMinutes != 25 || r.NeutralMinutes != 30 {
		t.Errorf("полезных минут %d, прочих %d, ожидалось 25 и 30", r.ProductiveMinutes, r.NeutralMinutes)
	}
	if n := hourMinutes(r, "18:00", ClassProductive); n != 25 {
		t.Errorf("занятие в 18 часов: %d", n)
	}
}

func TestPhoneLimitPatch(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  any
		ok    bool
	}{{float64(60), 60, true}, {nil, nil, true}, {float64(0), nil, false}, {float64(1441), nil, false}, {"час", nil, false}} {
		updates, err := ValidateProfilePatch(map[string]any{"phone_limit_min": tc.value})
		if (err == nil) != tc.ok || tc.ok && updates["phone_limit_min"] != tc.want {
			t.Errorf("%v: %v, %v", tc.value, updates, err)
		}
	}
}
