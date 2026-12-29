package tools

import (
	"strings"
	"testing"
)

func TestAReminderAboutVolumeWorkPassesAtOnce(t *testing.T) {
	p, url := workingDay(t)
	const english = "55555555-5555-5555-5555-555555555555"
	p.tasks = append(p.tasks, map[string]any{"id": english, "title": "Английский", "recurrence_kind": "daily", "start_date": "2026-12-01", "effort_minutes": 60, "is_active": true})
	p.place(english, "2026-12-12")
	s := NewTasksTools(url, decemberEleventh)

	out := run(t, s, "tasks_create_task", `{"title":"Английский","date":"2026-12-12","start_time":"12:00","duration_minutes":60}`)
	added := p.tasks[len(p.tasks)-1]
	if added["title"] != "Напоминание: Английский" || added["estimated_duration_minutes"] != 5.0 || added["requires_pomodoro"] != false {
		t.Fatalf("короткое напоминание без помидоров: %+v", added)
	}
	if p.task(english)["effort_minutes"] != 60 || !strings.Contains(out, "напоминание в 12:00 рядом с «Английский» (объём 60 мин)") {
		t.Fatalf("само дело не тронуто, и ответ это говорит: %s", out)
	}
	refused(t, s, "tasks_create_task", `{"title":"Английский","date":"2026-12-12","start_time":"13:00"}`, "уже стоит")
	refused(t, s, "tasks_create_task", `{"title":"Английский","date":"2026-12-12","effort_minutes":30}`, "уже стоит")
}
