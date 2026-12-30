package tools

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
)

const cycleAnswer = `{"program":{"id":"p1","data":{"title":"Круг","schedule":{"mode":"cycle","weekdays":[]},"days":[
	{"title":"День 1","groups":[{"name":"Грудь","sets":6},{"name":"Трицепс","sets":6}]},
	{"title":"День 2","groups":[{"name":"Спина","sets":7},{"name":"Икры","sets":5}]},
	{"title":"День 3","groups":[{"name":"Бицепс","sets":6},{"name":"Кисть","sets":3}]},
	{"title":"День 4","groups":[{"name":"Квадрицепс","sets":6},{"name":"Бок","sets":4}]}]}}}`

func trained(date string, day int, groups string) string {
	return fmt.Sprintf(`{"id":"%s","date":"%s","data":{"title":"Зал","status":"confirmed","program_id":"p1","program_day":%d,"groups":[%s]}}`, date, date, day, groups)
}

func nights() string {
	var out []string
	for day := 8; day <= 14; day++ {
		out = append(out, fmt.Sprintf(`{"kind":"sleep","at":"2026-12-%02dT19:00:00Z","end":"2026-12-%02dT02:00:00Z","title":"Сон","source":"браслет"}`, day-1, day))
	}
	return `{"entries":[` + strings.Join(out, ",") + `]}`
}

func cycleOverview(t *testing.T, band string, records ...string) string {
	t.Helper()
	return cycleOverviewWith(t, "[]", band, records...)
}

func cycleOverviewWith(t *testing.T, rules, band string, records ...string) string {
	t.Helper()
	_, tasks := newFake(t, map[string]string{
		"GET /api/v1/tasks":           rules,
		"GET /api/v1/sport/summary":   cycleAnswer,
		"GET /api/v1/records/workout": "[" + strings.Join(records, ",") + "]",
	})
	_, core := newFake(t, map[string]string{"GET /internal/v1/journal/7": band})
	zone := time.FixedZone("UTC+5", 5*3600)
	evening := func() time.Time { return time.Date(2026, 12, 14, 21, 0, 0, 0, zone) }
	s := NewWellness(tasks.URL, evening, evening).WithBand(coreclient.New(core.URL), 7).Tools()
	return used(t, s, "sport_overview", `{"from":"2026-12-08"}`)
}

func TestSportOverviewJudgesTheCycleAndCountsAGroupDoneNextTime(t *testing.T) {
	out := cycleOverview(t, nights(),
		trained("2026-12-08", 0, `{"name":"Грудь","sets":6},{"name":"Трицепс","sets":6}`),
		trained("2026-12-09", 1, `{"name":"Спина","sets":7},{"name":"Икры","skipped":true,"planned_sets":5}`),
		trained("2026-12-10", 2, `{"name":"Бицепс","sets":6},{"name":"Кисть","sets":3},{"name":"Икры","sets":5}`),
		trained("2026-12-12", 3, `{"name":"Квадрицепс","sets":6},{"name":"Бок","sets":4}`),
		trained("2026-12-13", 0, `{"name":"Грудь","sets":6},{"name":"Трицепс","sets":6}`),
		trained("2026-12-14", 1, `{"name":"Спина","sets":7},{"name":"Икры","sets":5}`),
	)
	contains(t, out,
		"За 7 дней тренировок: 6. Подходы против того, что требовали эти дни круга: Грудь 12 из 12, Трицепс 12 из 12, Спина 14 из 14, Икры 10 из 10, Бицепс 6 из 6, Кисть 3 из 3, Квадрицепс 6 из 6, Бок 4 из 4.\n",
		"- 08.12 «День 1»: выполнен целиком\n",
		"- 09.12 «День 2»: не хватило: Икры 0 из 5 подх. (доделано 10.12)\n",
		"- 10.12 «День 3»: выполнен целиком\n",
		"Балл за тренировки 08.12–14.12, 97 из 100: Регулярность 40 из 40 (тренировок 6; круг из 4 дней раз в неделю за 7 дней с данными — 4); "+
			"Полнота дней программы 37 из 40 (в свой день 62 из 67 подходов по 6 тренировкам с известным составом); "+
			"Пропуски без возмещения 20 из 20 (все пропуски доделаны или их не было)\n")
}

func TestSportOverviewBlamesOnlyWhatIsKnownNotToBeMadeUp(t *testing.T) {
	band := strings.Replace(nights(), `{"entries":[`, `{"entries":[{"kind":"workout","exercise":"strength_training","at":"2026-12-14T10:00:00Z","end":"2026-12-14T11:00:00Z","title":"Тренировка: силовая","source":"браслет"},`, 1)
	out := cycleOverview(t, band,
		trained("2026-12-10", 0, `{"name":"Грудь","sets":6},{"name":"Трицепс","sets":2},{"name":"Пресс","sets":3}`),
		trained("2026-12-12", 1, `{"name":"Спина","sets":7},{"name":"Икры","sets":5}`),
		trained("2026-12-13", 2, `{"name":"Бицепс","skipped":true},{"name":"Кисть","skipped":true},{"name":"Пресс","sets":2}`),
	)
	contains(t, out,
		"- 10.12 «День 1»: не хватило: Трицепс 2 из 6 подх. (не доделано); сверх: Пресс 3\n",
		"- 13.12 «День 3»: не хватило: Бицепс 0 из 6 подх., Кисть 0 из 3 подх. (состав следующей неизвестен); сверх: Пресс 2\n",
		"- Состав неизвестен, выполнение не оценить (это не пропуск): 14.12\n",
		"Трицепс 2 из 6", "Тренировок без состава: 1 — в этот счёт не входят.",
		"79 из 100: Регулярность 40 из 40", "Полнота дней программы 24 из 40 (в свой день 20 из 33 подходов по 3 тренировкам",
		"Пропуски без возмещения 15 из 20 (не доделано: Трицепс 10.12; не засчитано в вину, пока неизвестно: Бицепс 13.12, Кисть 13.12)")
}

func TestSportOverviewDoesNotCallAnOpenCountShort(t *testing.T) {
	out := cycleOverview(t, nights(),
		trained("2026-12-12", 0, `{"name":"Грудь","sets":6},{"name":"Трицепс","sets":1,"partial":true}`),
		trained("2026-12-14", 1, `{"name":"Спина","sets":7},{"name":"Икры","sets":5}`),
	)
	if strings.Contains(out, "не хватило") {
		t.Errorf("«минимум один подход» не значит, что остальных не было:\n%s", out)
	}
}

func TestSportOverviewGivesNoScoreOnTooLittleData(t *testing.T) {
	out := cycleOverview(t, `{"entries":[]}`,
		trained("2026-12-13", 0, `{"name":"Грудь","sets":6}`),
		trained("2026-12-14", 1, `{"name":"Спина","sets":7}`),
	)
	contains(t, out, "Балла за тренировки нет: дней с данными 2, нужно не меньше 7.")
}

func TestRegularityFollowsTheTaskMeasuredByWorkouts(t *testing.T) {
	week := []string{
		trained("2026-12-08", 0, `{"name":"Грудь","sets":6},{"name":"Трицепс","sets":6}`),
		trained("2026-12-10", 1, `{"name":"Спина","sets":7},{"name":"Икры","sets":5}`),
		trained("2026-12-12", 2, `{"name":"Бицепс","sets":6},{"name":"Кисть","sets":3}`),
		trained("2026-12-14", 3, `{"name":"Квадрицепс","sets":6},{"name":"Бок","sets":4}`),
	}
	for name, c := range map[string]struct{ rules, want string }{
		"every day asks for no more than five": {
			`[{"title":"Чтение","recurrence_kind":"daily","is_active":true},{"title":"Качалка","recurrence_kind":"daily","measured_by":"workout","is_active":true}]`,
			"Регулярность 32 из 40 (тренировок 4; сравнено с задачей «Качалка» (дней в неделю: 7): полный балл от 5 в неделю, за 7 дней с данными это 5)"},
		"eighty percent of the days it stands on": {
			`[{"title":"Качалка","recurrence_kind":"days_of_week","recurrence_params":{"days":[1,3,5]},"measured_by":"workout","is_active":true}]`,
			"Регулярность 40 из 40 (тренировок 4; сравнено с задачей «Качалка» (дней в неделю: 3): полный балл от 2,4 в неделю"},
		"a switched off task is no norm": {
			`[{"title":"Качалка","recurrence_kind":"daily","measured_by":"workout","is_active":false}]`,
			"Регулярность 40 из 40 (тренировок 4; круг из 4 дней раз в неделю за 7 дней с данными — 4)"},
	} {
		if out := cycleOverviewWith(t, c.rules, nights(), week...); !strings.Contains(out, c.want) {
			t.Errorf("%s: %s", name, out)
		}
	}
}

func TestCycleExpectsTheScheduledWeekdaysWhenTheProgramNamesThem(t *testing.T) {
	var p cycleProgram
	p.Schedule.Weekdays = []int{1, 3, 5}
	var week []time.Time
	for day := 8; day <= 14; day++ {
		week = append(week, time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC))
	}
	if due, rule := p.expected(week, gymTask{}); due != 3 {
		t.Fatalf("expected 3 scheduled days, got %v (%s)", due, rule)
	}
}
