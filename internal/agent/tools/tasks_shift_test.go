package tools

import (
	"strings"
	"testing"
)

const (
	packID = "44444444-4444-4444-4444-444444444451"
	gymID  = "44444444-4444-4444-4444-444444444452"
	lawyer = "44444444-4444-4444-4444-444444444453"
)

func gymMorning(t *testing.T) (*planner, *Static) {
	t.Helper()
	p, url := workingDay(t)
	for id, slot := range map[string][2]int{packID: {400, 30}, gymID: {430, 70}} {
		p.tasks = append(p.tasks, map[string]any{
			"id": id, "title": map[string]string{packID: "Сборы в зал", gymID: "Зал"}[id], "recurrence_kind": "daily", "start_date": "2026-12-01",
			"start_time_minutes": slot[0], "estimated_duration_minutes": slot[1], "is_active": true,
		})
		p.place(id, "2026-12-11")
		p.place(id, "2026-12-14")
	}
	p.tasks = append(p.tasks, map[string]any{
		"id": lawyer, "title": "Звонок юристу", "recurrence_kind": "once", "start_date": "2026-12-11",
		"start_time_minutes": 540, "estimated_duration_minutes": 20, "is_active": true,
	})
	p.place(lawyer, "2026-12-11")
	return p, NewTasksTools(url, decemberEleventh)
}

func TestAChainOfEventsMovesByTheSameTimeOnOneDay(t *testing.T) {
	p, s := gymMorning(t)
	out := run(t, s, "tasks_shift", `{"from":"06:00","to":"09:00","tasks":["Зал","Сборы в зал"]}`)
	for _, want := range []string{"только на 11.12", "«Сборы в зал»: 06:40–07:10 → 09:40–10:10", "«Зал»: 07:10–08:20 → 10:10–11:20", "«Зал» 10:10–11:20 накладывается на «Работа» 10:00–19:00"} {
		if !strings.Contains(out, want) {
			t.Fatalf("в ответе нет %q: %s", want, out)
		}
	}
	if p.task(gymID)["start_time_minutes"] != 430 || p.task(packID)["start_time_minutes"] != 400 {
		t.Fatalf("правила не тронуты: %+v", p.tasks)
	}
	again := run(t, s, "tasks_shift", `{"from":"09:00","to":"08:00","tasks":["Сборы в зал","Зал"]}`)
	if !strings.Contains(again, "«Сборы в зал»: 09:40–10:10 → 08:40–09:10") || !strings.Contains(again, "«Зал»: 10:10–11:20 → 09:10–10:20") {
		t.Fatalf("второй сдвиг считается от нынешних часов: %s", again)
	}
	if next := run(t, s, "tasks_list_day", `{"date":"2026-12-14"}`); !strings.Contains(next, "07:10–08:20") {
		t.Fatalf("другой день на месте: %s", next)
	}
	once := run(t, s, "tasks_shift", `{"minutes":-30,"tasks":["Звонок юристу"]}`)
	if !strings.Contains(once, "«Звонок юристу»: 09:00–09:20 → 08:30–08:50") {
		t.Fatalf("разовое событие сдвигается само: %s", once)
	}
}

func TestAShiftThatCannotBeDoneChangesNothing(t *testing.T) {
	p, s := gymMorning(t)
	refused(t, s, "tasks_shift", `{"minutes":60,"tasks":["Бассейн"]}`, "нет «Бассейн»")
	refused(t, s, "tasks_shift", `{"minutes":600,"tasks":["Зал","Работа"]}`, "за пределы дня")
	refused(t, s, "tasks_shift", `{"minutes":60,"tasks":[]}`, "назови события")
	refused(t, s, "tasks_shift", `{"from":"09:00","to":"09:00","tasks":["Зал"]}`, "сдвиг нулевой")
	if len(p.tasks) != 4 {
		t.Fatalf("ничего не создано: %+v", p.tasks)
	}
}
