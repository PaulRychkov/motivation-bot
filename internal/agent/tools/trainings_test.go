package tools

import (
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
)

const bandWeek = `{"entries":[
	{"kind":"workout","exercise":"strength_training","at":"2026-12-09T02:00:00Z","end":"2026-12-09T03:00:00Z","title":"Тренировка: силовая","source":"браслет, Mi Fitness"},
	{"kind":"sleep","at":"2026-12-09T18:00:00Z","end":"2026-12-10T02:00:00Z","title":"Сон","source":"браслет, Mi Fitness"},
	{"kind":"workout","exercise":"strength_training","at":"2026-12-12T10:00:00Z","end":"2026-12-12T11:00:00Z","title":"Тренировка: силовая","source":"браслет, Mi Fitness"},
	{"kind":"workout","exercise":"walking","at":"2026-12-14T05:00:00Z","end":"2026-12-14T05:40:00Z","title":"Тренировка: ходьба","source":"браслет, Mi Fitness"}]}`

func TestSportOverviewCountsTheTrainingsOnlyTheBandSaw(t *testing.T) {
	_, tasks := newFake(t, map[string]string{
		"GET /api/v1/sport/summary": sportAnswer,
		"GET /api/v1/records/workout": `[{"id":"1a2b3c4d-0000-4000-8000-000000000000","date":"2026-12-11","data":{"title":"Грудь","status":"confirmed","groups":[{"name":"Грудь","sets":6}]}},
			{"id":"2b3c4d5e-0000-4000-8000-000000000000","date":"2026-12-12","data":{"title":"Тренировка","status":"measured","groups":[]}},
			{"id":"3c4d5e6f-0000-4000-8000-000000000000","date":"2026-12-13","data":{"title":"Отдых","status":"skipped","groups":[]}}]`,
	})
	_, core := newFake(t, map[string]string{"GET /internal/v1/journal/7": bandWeek})
	zone := time.FixedZone("UTC+5", 5*3600)
	evening := func() time.Time { return time.Date(2026, 12, 14, 21, 0, 0, 0, zone) }
	s := NewWellness(tasks.URL, evening, evening).WithBand(coreclient.New(core.URL), 7).Tools()
	contains(t, used(t, s, "sport_overview", `{"from":"2026-12-08"}`),
		"Тренировки с 08.12 по 14.12 (записи и браслет), дней с тренировкой: 3.",
		"Состав записан (1): 11.12\n",
		"Состав неизвестен (2): 09.12 (только браслет: 07:00–08:00 силовая), 12.12 (только браслет: 15:00–16:00 силовая)\n",
		"Не было, с его слов: 13.12\n",
		"Ни данных браслета, ни записи: 08.12 —",
		"Последняя тренировка: 12.12 (сб) 15:00–16:00 силовая, только браслет",
		"За 7 дней тренировок: 3.")
}

func TestAGymHeConfirmedIsNotCalledUnknown(t *testing.T) {
	_, tasks := newFake(t, map[string]string{"GET /api/v1/sport/summary": sportAnswer, "GET /api/v1/records/workout": `[]`})
	_, core := newFake(t, map[string]string{"GET /internal/v1/journal/7": `{"entries":[
		{"kind":"event","at":"2026-12-11T01:40:00Z","end":"2026-12-11T02:10:00Z","title":"Сборы в зал","source":"со слов Павла"},
		{"kind":"event","at":"2026-12-12T11:02:00Z","end":"2026-12-12T12:12:00Z","title":"Зал","source":"со слов Павла"},
		{"kind":"event","at":"2026-12-13T11:02:00Z","end":"2026-12-13T12:12:00Z","title":"Зал","source":"расчёт от соседнего события, не измерено"}]}`})
	zone := time.FixedZone("UTC+5", 5*3600)
	evening := func() time.Time { return time.Date(2026, 12, 14, 21, 0, 0, 0, zone) }
	s := NewWellness(tasks.URL, evening, evening).WithBand(coreclient.New(core.URL), 7).Tools()
	contains(t, used(t, s, "sport_overview", `{"from":"2026-12-10"}`),
		"Сам подтвердил, что был, но ни браслета, ни записи о составе нет, в счёт дней не вошло: 12.12 (Зал 16:02–17:12)",
		"Ни данных браслета, ни записи: 10.12–11.12, 13.12 —")
}
