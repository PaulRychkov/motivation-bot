package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func refused(t *testing.T, s Source, name, args, about string) {
	t.Helper()
	_, _, err := s.Execute(context.Background(), name, json.RawMessage(args))
	if err == nil || !strings.Contains(err.Error(), about) {
		t.Fatalf("%s %s: ожидался отказ про %q, а не %v", name, args, about, err)
	}
}

func (f *fakeService) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Method == method {
			n++
		}
	}
	return n
}

func TestAStartTimeDoesNotSilentlyDropTheVolume(t *testing.T) {
	stored := `{"id":"` + taskID + `","title":"Чтение","recurrence_kind":"daily","effort_minutes":60,"requires_pomodoro":true,"is_active":true}`
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/tasks":           "[" + stored + "]",
		"GET /api/v1/tasks/" + taskID: stored,
		"PUT /api/v1/tasks/" + taskID: stored,
		"POST /api/v1/tasks":          stored,
	})
	s := NewTasksTools(srv.URL, time.Now)
	refused(t, s, "tasks_update_task", `{"task":"чтение","start_time":"12:00","apply_to":"all"}`, "60 мин")
	refused(t, s, "tasks_create_task", `{"title":"Письмо","start_time":"12:00","effort_minutes":30}`, "не оба сразу")
	if f.count("PUT")+f.count("POST") != 0 {
		t.Fatalf("отказ не должен ничего менять: %+v", f.calls)
	}
	run(t, s, "tasks_update_task", `{"task":"чтение","start_time":"12:00","effort_minutes":0,"apply_to":"all"}`)
	if b := f.last("PUT").Body; b["start_time_minutes"] != 720.0 || b["effort_minutes"] != nil {
		t.Fatalf("объём снят только по явному effort_minutes=0: %+v", b)
	}
}

func TestAVolumeDoesNotSilentlyDropTheTime(t *testing.T) {
	stored := `{"id":"` + taskID + `","title":"Прогулка","recurrence_kind":"daily","start_time_minutes":600,"estimated_duration_minutes":30,"confirm_start":true,"is_active":true}`
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/tasks":           "[" + stored + "]",
		"GET /api/v1/tasks/" + taskID: stored,
		"PUT /api/v1/tasks/" + taskID: stored,
	})
	s := NewTasksTools(srv.URL, time.Now)
	refused(t, s, "tasks_update_task", `{"task":"прогулка","effort_minutes":45,"apply_to":"all"}`, "10:00–10:30")
	if f.count("PUT") != 0 {
		t.Fatalf("отказ не должен ничего менять: %+v", f.calls)
	}
	run(t, s, "tasks_update_task", `{"task":"прогулка","effort_minutes":45,"start_time":"нет","apply_to":"all"}`)
	if b := f.last("PUT").Body; b["effort_minutes"] != 45.0 || b["start_time_minutes"] != nil || b["confirm_start"] != false {
		t.Fatalf("время снято явно: %+v", b)
	}
}
