package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
)

const bandNights = `{"entries":[
	{"kind":"sleep","at":"2026-12-09T19:00:00Z","end":"2026-12-10T02:00:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":420,"deep":70,"light":260,"rem":90,"awake":0}},
	{"kind":"sleep","at":"2026-12-10T19:00:00Z","end":"2026-12-11T02:00:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":420,"deep":70,"light":260,"rem":90,"awake":0}},
	{"kind":"sleep","at":"2026-12-11T19:00:00Z","end":"2026-12-12T02:00:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":420,"deep":70,"light":260,"rem":90,"awake":0}},
	{"kind":"sleep","at":"2026-12-12T19:00:00Z","end":"2026-12-13T02:00:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":420,"deep":20,"light":20,"rem":10,"awake":0}},
	{"kind":"sleep","at":"2026-12-13T23:00:00Z","end":"2026-12-14T03:16:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":256,"deep":72,"light":144,"rem":40,"awake":0}},
	{"kind":"sleep","at":"2026-12-14T10:10:00Z","end":"2026-12-14T11:00:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":50,"deep":0,"light":0,"rem":0,"awake":0}}]}`

func TestSleepOverviewCountsEveryNightByCode(t *testing.T) {
	_, tasks := newFake(t, nil)
	_, core := newFake(t, map[string]string{"GET /internal/v1/journal/7": bandNights})
	zone := time.FixedZone("UTC+5", 5*3600)
	evening := func() time.Time { return time.Date(2026, 12, 15, 21, 0, 0, 0, zone) }
	s := NewWellness(tasks.URL, evening, evening).WithBand(coreclient.New(core.URL), 7).Tools()
	out := used(t, s, "sleep_overview", `{"from":"2026-12-09"}`)
	contains(t, out,
		"Сон с 09.12 по 15.12: ночей с данными 5 из 7. В среднем спал 6 ч 27 мин, засыпал в 00:48, вставал в 07:15",
		"Его обычное (середина за 30 дней, 5 ночей): спит 7 ч",
		"- 09.12 (ср): ночь без данных\n",
		"- 13.12 (вс): 00:00–07:00, спал 7 ч (как обычно); фазы записаны не за всю ночь (глубокий 20 мин, быстрый 10 мин), доли не считаю\n",
		"- 14.12 (пн): 04:00–08:16, спал 4 ч 16 мин (на 2 ч 44 мин меньше обычного); глубокий 72 мин, 28%; быстрый 40 мин, 16%. Дневной сон 15:10–16:00, 50 мин\n",
		"- 15.12 (вт): данных об этой ночи ещё нет\n")
	if strings.Count(out, "\n- ") != 7 {
		t.Errorf("a line per date is expected:\n%s", out)
	}
}

func TestANightPassedOnHalfwayStaysOutOfTheAverages(t *testing.T) {
	_, tasks := newFake(t, nil)
	_, core := newFake(t, map[string]string{"GET /internal/v1/journal/7": `{"entries":[
	{"kind":"sleep","at":"2026-12-13T19:00:00Z","end":"2026-12-14T03:00:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":480,"deep":70,"light":320,"rem":90,"awake":0}},
	{"kind":"sleep","at":"2026-12-14T20:40:00Z","end":"2026-12-15T02:40:00Z","source":"браслет, Mi Fitness","sleep":{"asleep":360,"deep":70,"light":200,"rem":90,"awake":0,"cut":true,"awake_at":"2026-12-15T09:34:00Z"}}]}`})
	zone := time.FixedZone("UTC+5", 5*3600)
	evening := func() time.Time { return time.Date(2026, 12, 15, 21, 0, 0, 0, zone) }
	s := NewWellness(tasks.URL, evening, evening).WithBand(coreclient.New(core.URL), 7).Tools()
	contains(t, used(t, s, "sleep_overview", `{"from":"2026-12-14"}`),
		"ночей с данными 1 из 2. В среднем спал 8 ч",
		"уснул в 01:40; браслет передал ночь только до 07:40, первая активность в 14:34. Сколько спал, неизвестно")
}
