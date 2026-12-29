package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func workHistory(t *testing.T, sessions ...string) (string, string, *int) {
	t.Helper()
	asked := 0
	tasks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/tasks" {
			_, _ = w.Write([]byte(`[{"id":"a","title":"Поиск вариантов","recurrence_kind":"daily","effort_minutes":60,"is_active":true}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"task_id":"a","date":"2026-11-20","status":"completed","progress_minutes":30},{"task_id":"a","date":"2026-12-10","status":"missed","progress_minutes":0}]`))
	}))
	pomodoro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		from, _ := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
		to, _ := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
		var found []json.RawMessage
		for _, at := range sessions {
			started, _ := time.Parse(time.RFC3339, at)
			if !started.Before(from) && started.Before(to) {
				found = append(found, json.RawMessage(`{"id":"`+at+`","kind":"focus","started_at":"`+at+`","ended_at":"`+at+`","focus_seconds":1500,"outcome":"completed","task_external_id":"a"}`))
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"sessions": found})
	}))
	t.Cleanup(tasks.Close)
	t.Cleanup(pomodoro.Close)
	return tasks.URL, pomodoro.URL, &asked
}

func TestFindingADealSaysWhenItWasLastWorkedOn(t *testing.T) {
	tasks, pomodoro, asked := workHistory(t, "2026-08-01T10:00:00Z", "2026-11-25T10:00:00Z", "2026-11-25T11:00:00Z")
	s := NewTasksTools(tasks, decemberEleventh, Pomodoros(pomodoro))
	out := run(t, s, "tasks_find", `{"query":"поиск"}`)
	if !strings.Contains(out, `"last_worked":"25.11 (ср), 16 дн. назад: помидоры 50 мин"`) {
		t.Fatalf("последний раз — по помидорам, отметка за 20.11 старше: %s", out)
	}
	*asked = 0
	if all := run(t, s, "tasks_find", `{}`); strings.Contains(all, "last_worked") || *asked != 0 {
		t.Fatalf("без названия история не читается: %d %s", *asked, all)
	}
}

func TestADealWithoutPomodorosFallsBackToItsMarks(t *testing.T) {
	tasks, pomodoro, asked := workHistory(t)
	out := run(t, NewTasksTools(tasks, decemberEleventh, Pomodoros(pomodoro)), "tasks_find", `{"query":"поиск"}`)
	if !strings.Contains(out, "20.11 (пт), 21 дн. назад: по задаче засчитано 30 мин, отмечено сделанным") {
		t.Fatalf("по отметкам задачи: %s", out)
	}
	if *asked > 1 {
		t.Fatalf("помидоры старше последней отметки не нужны: %d запросов", *asked)
	}
}
