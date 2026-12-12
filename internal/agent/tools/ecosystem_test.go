package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

type call struct {
	Method, Path, Query string
	Body                map[string]any
}

// fakeService records the requests and answers each "METHOD /path" with a canned JSON body.
type fakeService struct {
	mu      sync.Mutex
	calls   []call
	answers map[string]string
}

func newFake(t *testing.T, answers map[string]string) (*fakeService, *httptest.Server) {
	t.Helper()
	f := &fakeService{answers: answers}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c := call{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &c.Body)
		}
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.mu.Unlock()
		ans, ok := answers[r.Method+" "+r.URL.Path]
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(ans))
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeService) last(method string) call {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i].Method == method {
			return f.calls[i]
		}
	}
	return call{}
}

func run(t *testing.T, s Source, name, args string) string {
	t.Helper()
	out, handled, err := s.Execute(context.Background(), name, json.RawMessage(args))
	if !handled {
		t.Fatalf("%s не обработан", name)
	}
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out
}

const taskID = "11111111-1111-1111-1111-111111111111"

func TestRestBase(t *testing.T) {
	tests := []struct{ mcp, fallback, want string }{
		{"http://host:8081/mcp", "http://other", "http://host:8081"},
		{"http://host:8082/mcp/", "", "http://host:8082"},
		{"", "http://localhost:8081/", "http://localhost:8081"},
		{"  ", "", ""},
	}
	for _, tt := range tests {
		if got := RestBase(tt.mcp, tt.fallback); got != tt.want {
			t.Fatalf("RestBase(%q, %q) = %q, ожидалось %q", tt.mcp, tt.fallback, got, tt.want)
		}
	}
}

func TestMergeTaskPatch(t *testing.T) {
	current := map[string]any{
		"id": taskID, "title": "Зал", "description": "ноги", "topic_id": "t1", "recurrence_kind": "daily",
		"start_time_minutes": 420.0, "estimated_duration_minutes": 90.0, "requires_pomodoro": false,
		"priority": 2.0, "is_active": true, "created_at": "2026-01-01T00:00:00Z", "topic": map[string]any{"name": "Спорт"},
	}

	t.Run("меняется только переданное поле", func(t *testing.T) {
		got := MergeTaskPatch(current, map[string]any{"start_time_minutes": 450.0})
		if got["start_time_minutes"] != 450.0 || got["estimated_duration_minutes"] != 90.0 || got["description"] != "ноги" || got["topic_id"] != "t1" {
			t.Fatalf("слияние потеряло поля: %+v", got)
		}
		if _, ok := got["id"]; ok {
			t.Fatalf("служебные поля не должны уходить в PUT: %+v", got)
		}
		if _, ok := got["topic"]; ok {
			t.Fatalf("вложенная тема не должна уходить в PUT: %+v", got)
		}
	})

	t.Run("объём убирает фиксированное время", func(t *testing.T) {
		got := MergeTaskPatch(current, map[string]any{"effort_minutes": 60.0})
		if got["effort_minutes"] != 60.0 || got["start_time_minutes"] != nil || got["estimated_duration_minutes"] != nil {
			t.Fatalf("время и длительность должны очиститься: %+v", got)
		}
	})

	t.Run("время убирает объём", func(t *testing.T) {
		effort := map[string]any{"title": "Английский", "recurrence_kind": "daily", "effort_minutes": 60.0}
		got := MergeTaskPatch(effort, map[string]any{"start_time_minutes": 600.0, "estimated_duration_minutes": 30.0})
		if got["effort_minutes"] != nil || got["start_time_minutes"] != 600.0 {
			t.Fatalf("объём должен очиститься: %+v", got)
		}
	})

	t.Run("null очищает поле", func(t *testing.T) {
		got := MergeTaskPatch(current, map[string]any{"description": nil})
		if v, ok := got["description"]; !ok || v != nil {
			t.Fatalf("description должен стать null: %+v", got)
		}
	})
}

func TestTasksUpdateTaskMergesBeforePut(t *testing.T) {
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/tasks/" + taskID: `{"id":"` + taskID + `","title":"Зал","recurrence_kind":"daily","start_time_minutes":420,"estimated_duration_minutes":90,"requires_pomodoro":false,"priority":2,"is_active":true}`,
		"PUT /api/v1/tasks/" + taskID: `{"id":"` + taskID + `","title":"Зал","start_time_minutes":450}`,
	})
	s := NewTasksTools(srv.URL, func() string { return "2026-12-12" })
	run(t, s, "tasks_update_task", `{"task_id":"`+taskID+`","start_time_minutes":450,"bogus":1}`)
	put := f.last(http.MethodPut)
	if put.Body["start_time_minutes"] != 450.0 || put.Body["estimated_duration_minutes"] != 90.0 || put.Body["title"] != "Зал" || put.Body["recurrence_kind"] != "daily" {
		t.Fatalf("PUT должен нести всё правило с изменённым временем: %+v", put.Body)
	}
	if _, ok := put.Body["bogus"]; ok {
		t.Fatalf("неизвестные поля не должны уходить в tasks: %+v", put.Body)
	}
	if _, ok := put.Body["task_id"]; ok {
		t.Fatalf("task_id не поле правила: %+v", put.Body)
	}
}

func TestTasksUpdateTaskValidates(t *testing.T) {
	s := NewTasksTools("http://127.0.0.1:1", func() string { return "2026-12-12" })
	if _, _, err := s.Execute(context.Background(), "tasks_update_task", json.RawMessage(`{"task_id":"x","title":"a"}`)); err == nil {
		t.Fatal("невалидный task_id должен давать ошибку")
	}
	if _, _, err := s.Execute(context.Background(), "tasks_update_task", json.RawMessage(`{"task_id":"`+taskID+`"}`)); err == nil {
		t.Fatal("пустой патч должен давать ошибку")
	}
}

func TestTasksListOccurrencesDefaultsToTodayAndCompacts(t *testing.T) {
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/occurrences": `[{"id":"o1","task_id":"` + taskID + `","date":"2026-12-12","status":"pending","progress_minutes":25,"created_at":"x",
			"task":{"title":"Английский","effort_minutes":60,"requires_pomodoro":true,"reschedulable":false,"recurrence_kind":"daily","priority":2,"topic":{"name":"Языки"},"description":"длинное описание"}}]`,
	})
	s := NewTasksTools(srv.URL, func() string { return "2026-12-12" })
	out := run(t, s, "tasks_list_occurrences", `{}`)
	get := f.last(http.MethodGet)
	if get.Query != "from=2026-12-12&to=2026-12-12" {
		t.Fatalf("по умолчанию — сегодня: %q", get.Query)
	}
	var list []dayOccurrence
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 1 {
		t.Fatalf("ответ: %s (%v)", out, err)
	}
	o := list[0]
	if o.OccurrenceID != "o1" || o.TaskID != taskID || o.Title != "Английский" || o.Topic != "Языки" || o.EffortMinutes == nil || *o.EffortMinutes != 60 || o.ProgressMinutes != 25 {
		t.Fatalf("сжатое вхождение: %+v", o)
	}
	if strings.Contains(out, "длинное описание") {
		t.Fatalf("лишние поля должны уходить: %s", out)
	}
}

func TestTasksUpdateTopicMerges(t *testing.T) {
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/topics/" + taskID: `{"id":"` + taskID + `","name":"Go","parent_id":"p1","description":"d","is_archived":false}`,
		"PUT /api/v1/topics/" + taskID: `{"id":"` + taskID + `","name":"Golang"}`,
	})
	s := NewTasksTools(srv.URL, func() string { return "2026-12-12" })
	run(t, s, "tasks_update_topic", `{"topic_id":"`+taskID+`","name":"Golang"}`)
	put := f.last(http.MethodPut)
	if put.Body["name"] != "Golang" || put.Body["parent_id"] != "p1" || put.Body["description"] != "d" {
		t.Fatalf("PUT темы должен сохранить родителя и описание: %+v", put.Body)
	}
}

func TestPomodoroUpdateSettingsConvertsAndKeepsRest(t *testing.T) {
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/settings": `{"focus_duration_seconds":1500,"short_break_seconds":300,"long_break_seconds":900,"day_blocks":[4,4],"day_start_minutes":360,"day_end_minutes":1200,"window_share_percent":67,"auto_start_break":true,"auto_start_focus":false,"sound_enabled":true,"overlay":{"size":200},"activity":{"agent_api_key":"secret"}}`,
		"PUT /api/v1/settings": `{"focus_duration_seconds":3000,"short_break_seconds":300,"long_break_seconds":900,"day_blocks":[4,4],"auto_start_focus":true,"activity":{"agent_api_key":"secret"}}`,
	})
	s := NewPomodoroTools(srv.URL)
	out := run(t, s, "pomodoro_update_settings", `{"focus_minutes":50,"auto_start_focus":true}`)
	put := f.last(http.MethodPut)
	if put.Body["focus_duration_seconds"] != 3000.0 || put.Body["auto_start_focus"] != true || put.Body["short_break_seconds"] != 300.0 {
		t.Fatalf("PUT настроек: %+v", put.Body)
	}
	if _, ok := put.Body["activity"]; !ok {
		t.Fatalf("PUT должен сохранить настройки трекера: %+v", put.Body)
	}
	if _, ok := put.Body["focus_minutes"]; ok {
		t.Fatalf("минуты должны превратиться в секунды: %+v", put.Body)
	}
	if strings.Contains(out, "secret") || strings.Contains(out, "activity") {
		t.Fatalf("настройки трекера не должны попадать в диалог: %s", out)
	}

	if _, _, err := s.Execute(context.Background(), "pomodoro_update_settings", json.RawMessage(`{"focus_minutes":0}`)); err == nil {
		t.Fatal("нулевая длина фокуса должна давать ошибку")
	}
}

func TestPomodoroGetSettingsHidesTracker(t *testing.T) {
	_, srv := newFake(t, map[string]string{
		"GET /api/v1/settings": `{"focus_duration_seconds":1500,"activity":{"agent_api_key":"secret"},"overlay":{}}`,
	})
	out := run(t, NewPomodoroTools(srv.URL), "pomodoro_get_settings", ``)
	if !strings.Contains(out, "1500") || strings.Contains(out, "secret") {
		t.Fatalf("настройки: %s", out)
	}
}

func TestPomodoroControls(t *testing.T) {
	state := `{"phase":"focus","paused":false,"remaining_seconds":600,"settings_stamp":"x"}`
	f, srv := newFake(t, map[string]string{
		"POST /api/v1/rpc/start-slot":      state,
		"POST /api/v1/rpc/pause":           state,
		"POST /api/v1/rpc/start-next":      state,
		"PATCH /api/v1/sessions/" + taskID: `{"session":{"id":"` + taskID + `"}}`,
		"PUT /api/v1/rpc/preset-schedule":  `[]`,
	})
	s := NewPomodoroTools(srv.URL)

	out := run(t, s, "pomodoro_start_slot", `{"idx":0}`)
	if got := f.last(http.MethodPost); got.Path != "/api/v1/rpc/start-slot" || got.Body["idx"] != 0.0 {
		t.Fatalf("start-slot: %+v", got)
	}
	if strings.Contains(out, "settings_stamp") || !strings.Contains(out, `"remaining_seconds":600`) {
		t.Fatalf("состояние должно быть сжатым: %s", out)
	}

	run(t, s, "pomodoro_pause", ``)
	if got := f.last(http.MethodPost); got.Path != "/api/v1/rpc/pause" {
		t.Fatalf("pause: %+v", got)
	}

	run(t, s, "pomodoro_start_next", `{"task_id":"`+taskID+`","task_title":"Английский"}`)
	task, _ := f.last(http.MethodPost).Body["task"].(map[string]any)
	if task["source"] != "tasks" || task["external_id"] != taskID || task["title_snapshot"] != "Английский" {
		t.Fatalf("привязка к задаче: %+v", task)
	}

	run(t, s, "pomodoro_relabel_session", `{"session_id":"`+taskID+`","label":"почта"}`)
	if got := f.last(http.MethodPatch); got.Body["label"] != "почта" {
		t.Fatalf("relabel: %+v", got)
	}

	run(t, s, "pomodoro_assign_preset", `{"weekday":6,"preset_name":"выходной"}`)
	if got := f.last(http.MethodPut); got.Body["weekday"] != 6.0 || got.Body["preset_name"] != "выходной" {
		t.Fatalf("assign preset: %+v", got)
	}

	if _, _, err := s.Execute(context.Background(), "pomodoro_start_slot", json.RawMessage(`{}`)); err == nil {
		t.Fatal("start_slot без idx должен давать ошибку")
	}
	if _, _, err := s.Execute(context.Background(), "pomodoro_assign_preset", json.RawMessage(`{"weekday":8}`)); err == nil {
		t.Fatal("день недели вне 1..7 должен давать ошибку")
	}
}

func TestPomodoroUnavailableIsAnError(t *testing.T) {
	s := NewPomodoroTools("http://127.0.0.1:1")
	_, handled, err := s.Execute(context.Background(), "pomodoro_pause", nil)
	if !handled || err == nil || !strings.Contains(err.Error(), "недоступен") {
		t.Fatalf("недоступный помидор должен давать понятную ошибку: handled=%v err=%v", handled, err)
	}
}

type fixedSource struct {
	defs  []string
	label string
}

func (f fixedSource) Definitions(context.Context) []openrouter.Tool {
	out := make([]openrouter.Tool, 0, len(f.defs))
	for _, n := range f.defs {
		out = append(out, openrouter.Tool{Type: "function", Function: openrouter.ToolFunction{Name: n, Description: f.label}})
	}
	return out
}

func (f fixedSource) Execute(context.Context, string, json.RawMessage) (string, bool, error) {
	return "", false, nil
}

func TestCombinedDropsDuplicateNames(t *testing.T) {
	c := NewCombined(fixedSource{defs: []string{"tasks_update_task", "a"}, label: "own"}, fixedSource{defs: []string{"tasks_update_task", "b"}, label: "mcp"})
	defs := c.Definitions(context.Background())
	if len(defs) != 3 {
		t.Fatalf("дубликат имени должен уйти: %+v", defs)
	}
	for _, d := range defs {
		if d.Function.Name == "tasks_update_task" && d.Function.Description != "own" {
			t.Fatalf("при совпадении имени остаётся первый источник: %+v", d)
		}
	}
}

func TestToolNamesAreUniqueAndValid(t *testing.T) {
	seen := map[string]bool{}
	for _, src := range []*Static{NewCoreTools(nil, 1), NewTasksTools("http://x", func() string { return "" }), NewPomodoroTools("http://x")} {
		for _, d := range src.Definitions(context.Background()) {
			name := d.Function.Name
			if seen[name] {
				t.Fatalf("имя %s повторяется", name)
			}
			seen[name] = true
			if len(name) > 64 || strings.ContainsAny(name, " .") {
				t.Fatalf("недопустимое имя инструмента %q", name)
			}
			if d.Function.Description == "" {
				t.Fatalf("у %s нет описания", name)
			}
			if typ, _ := d.Function.Parameters["type"].(string); typ != "object" {
				t.Fatalf("у %s схема параметров не объект", name)
			}
		}
	}
}
