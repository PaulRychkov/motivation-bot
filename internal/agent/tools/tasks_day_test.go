package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

type planner struct {
	mu    sync.Mutex
	tasks []map[string]any
	occs  []map[string]any
	made  int
}

func (p *planner) id() string {
	p.made++
	return fmt.Sprintf("33333333-0000-0000-0000-%012d", p.made)
}

func (p *planner) task(id string) map[string]any {
	for _, t := range p.tasks {
		if t["id"] == id {
			return t
		}
	}
	return nil
}

func (p *planner) place(taskID, date string) {
	p.occs = append(p.occs, map[string]any{"id": p.id(), "task_id": taskID, "date": date, "status": "pending", "progress_minutes": 0})
}

func (p *planner) dayOf(date string) []map[string]any {
	out := []map[string]any{}
	for _, o := range p.occs {
		if o["date"] == date {
			full := maps.Clone(o)
			full["task"] = p.task(o["task_id"].(string))
			out = append(out, full)
		}
	}
	return out
}

func (p *planner) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	body := map[string]any{}
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &body)
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1"), "/"), "/")
	var out any
	switch {
	case parts[0] == "tasks" && r.Method == http.MethodGet && len(parts) == 1:
		out = p.tasks
	case parts[0] == "tasks" && r.Method == http.MethodGet:
		out = p.task(parts[1])
	case parts[0] == "tasks" && r.Method == http.MethodPost:
		body["id"] = p.id()
		p.tasks = append(p.tasks, body)
		p.place(body["id"].(string), body["start_date"].(string))
		out = body
	case parts[0] == "tasks" && r.Method == http.MethodPut:
		stored := p.task(parts[1])
		maps.Copy(stored, body)
		for _, o := range p.occs {
			if o["task_id"] == parts[1] && o["status"] == "pending" && stored["recurrence_kind"] == "once" {
				o["date"] = stored["start_date"]
			}
		}
		out = stored
	case parts[0] == "tasks" && r.Method == http.MethodDelete:
		p.tasks = slices.DeleteFunc(p.tasks, func(t map[string]any) bool { return t["id"] == parts[1] })
		p.occs = slices.DeleteFunc(p.occs, func(o map[string]any) bool { return o["task_id"] == parts[1] })
		out = map[string]any{"status": "ok"}
	case parts[0] == "occurrences" && r.Method == http.MethodGet:
		want := r.URL.Query().Get("task_id")
		out = slices.DeleteFunc(p.dayOf(r.URL.Query().Get("from")), func(o map[string]any) bool { return want != "" && o["task_id"] != want })
	case parts[0] == "occurrences":
		for _, o := range p.occs {
			if o["id"] != parts[1] {
				continue
			}
			switch parts[2] {
			case "skip":
				o["status"] = "skipped"
			case "reopen":
				o["status"] = "pending"
			case "complete":
				o["status"] = "completed"
			case "progress":
				o["progress_minutes"] = body["minutes"]
			}
			out = o
		}
	}
	_ = json.NewEncoder(w).Encode(out)
}

const workID = "44444444-4444-4444-4444-444444444444"

func workingDay(t *testing.T) (*planner, string) {
	t.Helper()
	p := &planner{tasks: []map[string]any{{
		"id": workID, "title": "Работа", "recurrence_kind": "weekdays", "start_date": "2026-12-01",
		"start_time_minutes": 600, "estimated_duration_minutes": 540, "requires_pomodoro": true,
		"reschedulable": false, "priority": 2, "is_active": true,
	}}}
	p.place(workID, "2026-12-11")
	p.place(workID, "2026-12-14")
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	return p, srv.URL
}

func TestOneDayOfARepeatingTaskChangesWithoutTouchingTheRule(t *testing.T) {
	p, url := workingDay(t)
	s := NewTasksTools(url, decemberEleventh)
	refused(t, s, "tasks_update_task", `{"task":"работа","start_time":"11:00","end_time":"19:00"}`, "apply_to")
	out := run(t, s, "tasks_update_task", `{"task":"работа","start_time":"11:00","end_time":"19:00","apply_to":"сегодня"}`)
	for _, want := range []string{"изменено только на 11.12", "время: 10:00–19:00 → 11:00–19:00", "не тронуты: «Работа» по будням, 10:00–19:00"} {
		if !strings.Contains(out, want) {
			t.Fatalf("в ответе нет %q: %s", want, out)
		}
	}
	rule, changed := p.task(workID), p.tasks[1]
	if rule["start_time_minutes"] != 600 || len(p.tasks) != 2 {
		t.Fatalf("правило не тронуто, добавлена одна задача дня: %+v", p.tasks)
	}
	if changed["source"] != "day_change" || changed["external_id"] != workID+":2026-12-11" || changed["recurrence_kind"] != "once" || changed["priority"] != 2.0 {
		t.Fatalf("копия дня с теми же свойствами: %+v", changed)
	}
	day := run(t, s, "tasks_list_day", `{}`)
	if strings.Count(day, `"title":"Работа"`) != 1 || !strings.Contains(day, "11:00–19:00") || !strings.Contains(day, "обычно: Работа 10:00–19:00") {
		t.Fatalf("в этот день одна верная задача: %s", day)
	}
	if next := run(t, s, "tasks_list_day", `{"date":"2026-12-14"}`); !strings.Contains(next, "10:00–19:00") {
		t.Fatalf("другой день не тронут: %s", next)
	}
	again := run(t, s, "tasks_update_task", `{"task":"работа","start_time":"12:00","end_time":"19:00","apply_to":"сегодня"}`)
	if len(p.tasks) != 2 || !strings.Contains(again, "время: 11:00–19:00 → 12:00–19:00") {
		t.Fatalf("второе изменение того же дня правит ту же задачу: %d %s", len(p.tasks), again)
	}
	if found := run(t, s, "tasks_find", `{}`); strings.Count(found, `"task_id"`) != 1 || !strings.Contains(found, "11.12 (пт): «Работа» 12:00–19:00") {
		t.Fatalf("правило одно, разовое изменение названо: %s", found)
	}
	id, _, err := TaskResolver(url, decemberEleventh)(context.Background(), "Работа")
	if err != nil || id != changed["id"] {
		t.Fatalf("помидор идёт на сегодняшнюю задачу: %s %v", id, err)
	}
}

func TestADayChangeDoesNotMakeATwinAndCanBeCancelled(t *testing.T) {
	p, url := workingDay(t)
	s := NewTasksTools(url, decemberEleventh)
	refused(t, s, "tasks_update_task", `{"task":"работа","date":"2026-12-14","apply_to":"сегодня"}`, "дал бы две")
	refused(t, s, "tasks_create_task", `{"title":"Работа (сегодня)","start_time":"12:00","duration_minutes":60}`, "уже стоит")
	refused(t, s, "tasks_update_task", `{"task":"работа","repeat":"daily","apply_to":"сегодня"}`, "самого правила")
	if len(p.tasks) != 1 || p.occs[0]["status"] != "pending" {
		t.Fatalf("отказы ничего не меняют: %+v %+v", p.tasks, p.occs)
	}
	run(t, s, "tasks_update_task", `{"task":"работа","date":"2026-12-12","apply_to":"сегодня"}`)
	moved := p.tasks[1]["id"].(string)
	if day := run(t, s, "tasks_list_day", `{}`); !strings.Contains(day, "перенесена на 12.12 (сб) только этот раз") {
		t.Fatalf("видно, куда ушла: %s", day)
	}
	out := run(t, s, "tasks_delete_task", `{"task":"`+moved+`"}`)
	if len(p.tasks) != 1 || p.occs[0]["status"] != "pending" || !strings.Contains(out, "снова по обычному правилу") {
		t.Fatalf("отмена возвращает обычный день: %s %+v", out, p.occs)
	}
}

func TestARuleChangeSaysWhatItWasAndWhichDaysItCovers(t *testing.T) {
	p, url := workingDay(t)
	s := NewTasksTools(url, decemberEleventh)
	run(t, s, "tasks_update_task", `{"task":"работа","start_time":"11:00","end_time":"19:00","apply_to":"сегодня"}`)
	out := run(t, s, "tasks_update_task", `{"task":"работа","start_time":"09:00","end_time":"18:00","apply_to":"all"}`)
	for _, want := range []string{"время: 10:00–19:00 → 09:00–18:00", "все дни по правилу (по будням), начиная с сегодня", "day_changes_kept", "11.12 (пт): «Работа» 11:00–19:00"} {
		if !strings.Contains(out, want) {
			t.Fatalf("в ответе нет %q: %s", want, out)
		}
	}
	off := run(t, s, "tasks_update_task", `{"task":"работа","is_active":false}`)
	if len(p.tasks) != 1 || !strings.Contains(off, "включена: да → нет") || !strings.Contains(off, "day_changes_removed") {
		t.Fatalf("выключенное правило не оставляет разовых копий: %s %+v", off, p.tasks)
	}
}

func TestAWorkWindowStartedLaterKeepsItsEnd(t *testing.T) {
	p, url := workingDay(t)
	s := NewTasksTools(url, decemberEleventh)
	out := run(t, s, "tasks_update_task", `{"task":"работа","start_time":"11:00","apply_to":"сегодня"}`)
	if !strings.Contains(out, "время: 10:00–19:00 → 11:00–19:00") || p.tasks[1]["estimated_duration_minutes"] != 480.0 {
		t.Fatalf("начинает позже, заканчивает как обычно: %s", out)
	}
	refused(t, s, "tasks_update_task", `{"task":"работа","start_time":"20:00","apply_to":"сегодня"}`, "end_time")
	moved := run(t, s, "tasks_update_task", `{"task":"работа","start_time":"13:00","end_time":"22:00","apply_to":"сегодня"}`)
	if !strings.Contains(moved, "время: 11:00–19:00 → 13:00–22:00") {
		t.Fatalf("с концом окно переносится целиком: %s", moved)
	}
}

func TestAnEventWithoutPomodorosMovesAsAWhole(t *testing.T) {
	p, url := workingDay(t)
	p.tasks[0]["requires_pomodoro"] = false
	out := run(t, NewTasksTools(url, decemberEleventh), "tasks_update_task", `{"task":"работа","start_time":"11:00","apply_to":"сегодня"}`)
	if !strings.Contains(out, "время: 10:00–19:00 → 11:00–20:00") {
		t.Fatalf("событие сдвигается целиком: %s", out)
	}
}
