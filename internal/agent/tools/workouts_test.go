package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const pastBack = `[
	{"id":"aaaa1111-0000-4000-8000-000000000000","date":"2026-12-10","data":{"status":"confirmed","groups":[{"name":"Спина","sets":8,"exercises":[{"name":"Верхняя тяга","sets":4,"weight":55,"reps":10}]}]}},
	{"id":"bbbb2222-0000-4000-8000-000000000000","date":"2026-12-12","data":{"status":"confirmed","groups":[
		{"name":"Спина","sets":7,"note":"спина болела","exercises":[{"name":"Нижняя тяга","sets":1,"by_set":[{"weight":69,"reps":5,"kind":"max"}]},
			{"name":"Верхняя тяга","sets":3,"by_set":[{"weight":68,"reps":5},{"weight":68,"reps":5},{"weight":68,"reps":5}]},{"name":"Тяга гантели","sets":3}]},
		{"name":"Икры","sets":5,"exercises":[]}]}},
	{"id":"cccc3333-0000-4000-8000-000000000000","date":"2026-12-13","data":{"status":"skipped","groups":[{"name":"Спина","sets":7}]}},
	{"id":"dddd4444-0000-4000-8000-000000000000","date":"2026-12-14","data":{"status":"confirmed","groups":[{"name":"Спина","sets":2}]}}]`

func sportDesk(t *testing.T, records string) (*gym, *Static) {
	t.Helper()
	return sportDeskSaid(t, records, "", "")
}

func sportDeskSaid(t *testing.T, records, before, asked string) (*gym, *Static) {
	t.Helper()
	g := &gym{}
	core := httptest.NewServer(g)
	t.Cleanup(core.Close)
	tasks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(records)) }))
	t.Cleanup(tasks.Close)
	now := time.Date(2026, 12, 14, 21, 0, 0, 0, time.FixedZone("UTC+5", 5*3600))
	return g, NewWorkoutTools(Scope{JustBefore: before, Asked: asked, Core: coreclient.New(core.URL), Tasks: tasks.URL, ChatID: 7, Now: func() time.Time { return now }, Told: now, Today: "2026-12-14"})
}

func TestAsLastTimeCopiesTheRecordedWorkoutAndOnlyIt(t *testing.T) {
	g, s := sportDesk(t, pastBack)
	out, err := do(t, s, "save_workout", `{"date":"сегодня","groups":[{"name":"спина","as_last":true,"exercises":[{"name":"верхняя тяга","add_weight":2}]},{"name":"Икры","as_last":true}]}`)
	if err != nil {
		t.Fatal(err)
	}
	back, calves := g.told[0].Groups[0], g.told[0].Groups[1]
	if back.Sets != 7 || len(back.Exercises) != 3 || back.Note != "" {
		t.Fatalf("back %+v", back)
	}
	if low := back.Exercises[0]; low.Count() != 1 || len(low.BySet) != 1 || low.BySet[0] != (tasksclient.Set{Weight: 69, Reps: 5, Kind: tasksclient.SetMax}) {
		t.Errorf("one maximal set became %+v", low)
	}
	if up := back.Exercises[1]; up.Count() != 3 || up.BySet[2].Weight != 70 || up.BySet[2].Reps != 5 {
		t.Errorf("the upper row is %+v", up)
	}
	if row := back.Exercises[2]; row.Count() != 3 || row.Weight != 0 || len(row.BySet) != 0 {
		t.Errorf("figures were invented for %+v", row)
	}
	if calves.Sets != 5 || len(calves.Exercises) != 0 {
		t.Errorf("calves %+v", calves)
	}
	contains(t, out, "Как в прошлый раз, из записи #bbbb2222 за 12.12 (сб)", "Изменено по его словам: Верхняя тяга +2 кг.",
		"у «Тяга гантели» веса, повторов", "Икры: всего 5 подходов", "упражнений, весов и повторов", "Записано: тренировка")
}

func TestAsLastTimeRefusesToGuess(t *testing.T) {
	g, s := sportDesk(t, pastBack)
	for name, args := range map[string]string{
		"a group never recorded":         `{"date":"сегодня","groups":[{"name":"Грудь","as_last":true}]}`,
		"an exercise that was not there": `{"date":"сегодня","groups":[{"name":"Спина","as_last":true,"exercises":[{"name":"Шраги","add_weight":2}]}]}`,
		"a new weight without last time": `{"date":"сегодня","groups":[{"name":"Спина","exercises":[{"name":"Верхняя тяга","add_weight":2}]}]}`,
		"a weight that goes below zero":  `{"date":"сегодня","groups":[{"name":"Спина","as_last":true,"exercises":[{"name":"Верхняя тяга","add_weight":-90}]}]}`,
		"both a delta and the sets anew": `{"date":"сегодня","groups":[{"name":"Спина","as_last":true,"exercises":[{"name":"Верхняя тяга","add_weight":2,"done":[{"weight":70}]}]}]}`,
		"a day before the first of them": `{"date":"2026-12-09","groups":[{"name":"Спина","as_last":true}]}`,
	} {
		if _, err := do(t, s, "save_workout", args); err == nil {
			t.Errorf("%s was recorded", name)
		}
	}
	if len(g.told) != 0 {
		t.Errorf("told %+v", g.told)
	}
}

func TestTheReplySaysWhereTheSetsCameFrom(t *testing.T) {
	g := &gym{}
	out, err := do(t, gymDesk(t, g), "save_workout", `{"date":"вчера","groups":[{"name":"Трицепс","by_plan":true,"partial":true}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.told[0].ByPlan, []string{"Трицепс"}) {
		t.Errorf("told %+v", g.told[0])
	}
	contains(t, out, "В дне программы нет числа подходов для: Трицепс")
	after := models.WorkoutState{Data: tasksclient.Workout{Groups: []tasksclient.DoneGroup{{Name: "Грудь"}, {Name: "Бицепс", Sets: 6, PlannedSets: 6}}}}
	contains(t, setsOrigin(after, models.WorkoutTold{Groups: []tasksclient.DoneGroup{{Name: "грудь", Sets: 7}, {Name: "бицепс"}}, ByPlan: []string{"бицепс"}}),
		"«Грудь»: число подходов 7 не записано", "Подходы взяты из программы, сам он числа не называл: Бицепс 6")
}

func TestUnnamedSetsAreNotShownAsZero(t *testing.T) {
	_, s := wellnessTools(t, map[string]string{
		"GET /api/v1/sport/summary": sportAnswer,
		"GET /api/v1/records/workout": `[{"id":"1a2b3c4d-0000-4000-8000-000000000000","date":"2026-12-13","data":{"title":"Трицепс","status":"confirmed",
			"groups":[{"name":"Трицепс","sets":0,"exercises":[{"name":"Разгибания","sets":0}]}]}}]`,
	})
	if out := used(t, s, "sport_overview", `{}`); !strings.Contains(out, "[записано]: Трицепс; Разгибания\n") {
		t.Errorf("unknown is shown as none:\n%s", out)
	}
}

func TestEveryChangeOfAWorkoutNamesTheLastAndTheNextOne(t *testing.T) {
	_, tasks := newFake(t, map[string]string{
		"GET /api/v1/sport/summary": sportAnswer,
		"GET /api/v1/records/workout": `[{"id":"1a2b3c4d-0000-4000-8000-000000000000","date":"2026-12-12","data":{"title":"Грудь","status":"confirmed","groups":[{"name":"Грудь","sets":6,"exercises":[{"name":"Жим лёжа","sets":2,"by_set":[{"weight":80,"reps":5},{"weight":90,"reps":2}]}]}]}},
			{"id":"9a8b7c6d-0000-4000-8000-000000000000","date":"2026-12-13","data":{"title":"Отдых","status":"skipped","groups":[]}}]`,
		"DELETE /api/v1/records/workout/1a2b3c4d-0000-4000-8000-000000000000": ``,
	})
	core := httptest.NewServer(&gym{})
	t.Cleanup(core.Close)
	now := time.Date(2026, 12, 14, 21, 0, 0, 0, time.FixedZone("UTC+5", 5*3600))
	clock := func() time.Time { return now }
	s := NewWorkoutTools(Scope{Core: coreclient.New(core.URL), Tasks: tasks.URL, ChatID: 7, Now: clock, Told: now, Today: "2026-12-14"})
	want := []string{"последняя тренировка — #1a2b3c4d 12.12 (сб) Грудь [записано]: Грудь 6; Жим лёжа 2 подх. (80 кг × 5, 90 кг × 2)", "Следующая по программе — 15.12 (вт) — Грудь."}
	for name, args := range map[string]string{"save_workout": `{"date":"вчера","groups":[{"name":"Грудь"}]}`, "move_workout": `{"from":"2026-12-13","to":"2026-12-12"}`} {
		out, err := do(t, s, name, args)
		if err != nil {
			t.Fatal(name, err)
		}
		contains(t, out, want...)
	}
	contains(t, used(t, NewWellness(tasks.URL, clock, clock).Tools(), "delete_record", `{"kind":"workout","record":"#1a2b3c4d"}`), append(want, "Удалено: #1a2b3c4d")...)
}

func TestAReplacedGroupLeadsTheReplyWithTheNextDay(t *testing.T) {
	_, tasks := newFake(t, map[string]string{"GET /api/v1/sport/summary": sportAnswer, "GET /api/v1/records/workout": `[]`})
	done := func(group string) models.WorkoutState {
		return models.WorkoutState{Date: "2026-12-14", Data: tasksclient.Workout{Status: "confirmed", Groups: []tasksclient.DoneGroup{{Name: group, Sets: 6}}}}
	}
	for name, c := range map[string]struct {
		before, after string
		lead          string
	}{
		"another group instead": {"Спина", "Грудь", "Замена: вместо «Спина» записано «Грудь». Дальше по кругу: следующая тренировка — 15.12 (вт) — Грудь — назови это в ответе.\n"},
		"the same group again":  {"Грудь", "Грудь", ""},
	} {
		before := done(c.before)
		core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(models.WorkoutSaved{Before: &before, After: done(c.after)})
		}))
		t.Cleanup(core.Close)
		now := time.Date(2026, 12, 14, 21, 0, 0, 0, time.FixedZone("UTC+5", 5*3600))
		s := NewWorkoutTools(Scope{Core: coreclient.New(core.URL), Tasks: tasks.URL, ChatID: 7, Now: func() time.Time { return now }, Told: now, Today: "2026-12-14"})
		out, err := do(t, s, "save_workout", `{"date":"сегодня","groups":[{"name":"`+c.after+`"}]}`)
		if err != nil {
			t.Fatal(name, err)
		}
		if c.lead == "" && strings.Contains(out, "Дальше по кругу") || c.lead != "" && !strings.HasPrefix(out, c.lead) {
			t.Errorf("%s: %s", name, out)
		}
	}
}
