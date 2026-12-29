package tools

import (
	"context"
	"encoding/json"
	"fmt"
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

const occID = "22222222-2222-2222-2222-222222222222"

func markedDay(status string, minutes int) string {
	return fmt.Sprintf(`[{"id":%q,"task_id":%q,"date":"2026-12-11","status":%q,"progress_minutes":%d,"task":{"id":%q,"title":"Чтение","recurrence_kind":"daily","effort_minutes":60}}]`, occID, taskID, status, minutes, taskID)
}

func decemberEleventh() time.Time { return time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC) }

func TestAMarkCanBeTakenBack(t *testing.T) {
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/occurrences":                       markedDay("completed", 0),
		"POST /api/v1/occurrences/" + occID + "/reopen": `{"id":"` + occID + `","task_id":"` + taskID + `","date":"2026-12-11","status":"pending"}`,
	})
	s := NewTasksTools(srv.URL, decemberEleventh)
	out := run(t, s, "tasks_mark", `{"task":"чтение","action":"reopen"}`)
	if !strings.Contains(out, `"status":"pending"`) || !strings.Contains(out, `"status_was":"completed"`) {
		t.Fatalf("отметка снята: %s", out)
	}
	refused(t, s, "tasks_mark", `{"task":"чтение","action":"done"}`, "уже отмечена")
	if f.count("POST") != 1 {
		t.Fatalf("%+v", f.calls)
	}

	_, untouched := newFake(t, map[string]string{"GET /api/v1/occurrences": markedDay("pending", 0)})
	refused(t, NewTasksTools(untouched.URL, decemberEleventh), "tasks_mark", `{"occurrence_id":"`+occID+`","action":"reopen"}`, "снимать нечего")
}

func TestProgressTakesOnlyMinutesHeNamed(t *testing.T) {
	answers := map[string]string{
		"GET /api/v1/occurrences":                         markedDay("pending", 15),
		"POST /api/v1/occurrences/" + occID + "/progress": `{"id":"` + occID + `","task_id":"` + taskID + `","date":"2026-12-11","status":"pending","progress_minutes":55}`,
	}
	for _, words := range []string{"отправил сегодня 3 письма, запиши", "а не, сними это, перепутал", "26.12 всё сделал"} {
		f, srv := newFake(t, answers)
		s := NewTasksTools(srv.URL, decemberEleventh, Heard(words, ""))
		refused(t, s, "tasks_mark", `{"task":"чтение","action":"progress","minutes":1}`, "не называл")
		refused(t, s, "tasks_mark", `{"task":"чтение","action":"progress","minutes":0}`, "назвал сам Павел")
		if f.count("POST") != 0 {
			t.Fatalf("%q: минуты записаны без его слов: %+v", words, f.calls)
		}
		run(t, s, "tasks_mark", `{"task":"чтение","action":"progress","minutes":-15}`)
	}
	for _, words := range []string{"позанимался 40 минут", "час читал", "сделал два помидора", "сидел с 14:00 до 14:40", "минут сорок"} {
		f, srv := newFake(t, answers)
		s := NewTasksTools(srv.URL, decemberEleventh, Heard("запиши это в чтение", words))
		out := run(t, s, "tasks_mark", `{"task":"чтение","action":"progress","minutes":40}`)
		if f.last("POST").Body["minutes"] != 40.0 || !strings.Contains(out, `"done_minutes_was":15`) {
			t.Fatalf("%q: %s %+v", words, out, f.calls)
		}
	}
}
