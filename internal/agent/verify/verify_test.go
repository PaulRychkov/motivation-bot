package verify

import (
	"strings"
	"testing"
)

func TestUnknownNamesOnlyWhatTheDataDoesNotSay(t *testing.T) {
	data := []string{
		"14.12 09:45–10:21 Тренировка, 36 мин; по браслету",
		`{"distracting_minutes":48}`,
		"[14.12 10:45 #1a2b3c4d] Сейчас работа стартанула",
		"пошёл в зал в 7, вернулся в 10 50",
		"Сон 02:41–07:36",
	}
	for name, tc := range map[string]struct {
		draft string
		want  string
	}{
		"measured times":        {"Зал был 09:45–10:21, это 36 мин.", ""},
		"a figure from json":    {"48 минут в телефоне", ""},
		"the span is counted":   {"Спал 4 ч 55 мин.", ""},
		"spoken times":          {"В 7:00 ушёл, в 10:50 вернулся.", ""},
		"a planned time":        {"Зал был с 07:10.", "07:10"},
		"an invented duration":  {"Работа идёт уже 28 минут.", "28 минут"},
		"hours are not a match": {"Прошло 3 часа.", "3 часа"},
		"a date is not a time":  {"Это было 14.12.", ""},
	} {
		if got := strings.Join(Gather(data...).Unknown(tc.draft), "|"); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestRemarksAskForWorkInsteadOfWords(t *testing.T) {
	facts, plans := []string{"Сон 02:41–07:36"}, []string{"07:10–08:20 Зал", "11:00 Обед"}
	for name, tc := range map[string]struct {
		draft   string
		changes int
		want    int
	}{
		"nothing to say":                  {"Следующее дело — английский.", 0, 0},
		"claims a change it did not make": {"Записал обед на 11:00.", 0, 1},
		"the change was made":             {"Записал обед на 11:00.", 1, 0},
		"Pavel did it":                    {"Ты сделал всё, что хотел.", 0, 0},
		"a plan told as a fact":           {"Зал был с 07:10.", 0, 1},
		"a plan for later":                {"Обед по плану в 11:00.", 0, 0},
		"a question":                      {"Во сколько был зал?", 0, 1},
	} {
		if got := (Check{Facts: facts, Plans: plans, Minute: 600, Changes: tc.changes}).Remarks(tc.draft); len(got) != tc.want {
			t.Errorf("%s: %v, want %d", name, got, tc.want)
		}
	}
}
