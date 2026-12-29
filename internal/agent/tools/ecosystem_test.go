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
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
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

func TestParseDay(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC) // пятница
	tests := map[string]string{
		"": "2026-12-11", "сегодня": "2026-12-11", "Завтра": "2026-12-12", "послезавтра": "2026-12-13",
		"вчера": "2026-12-10", "2026-12-20": "2026-12-20", "20.12.2026": "2026-12-20", "3.1": "2027-01-03",
		"в понедельник": "2026-12-14", "пятница": "2026-12-18", "в среду": "2026-12-16", "в следующий вторник": "2026-12-15",
	}
	for in, want := range tests {
		got, err := ParseDay(in, now)
		if err != nil || got != want {
			t.Errorf("ParseDay(%q) = %q, %v; ожидалось %q", in, got, err, want)
		}
	}
	if _, err := ParseDay("когда-нибудь", now); err == nil {
		t.Error("непонятная дата должна давать ошибку")
	}
}

func TestParseClock(t *testing.T) {
	tests := map[string]int{"07:30": 450, "7:05": 425, "19": 1140, "9.15": 555, "1830": 1110, "0:00": 0}
	for in, want := range tests {
		got, err := ParseClock(in)
		if err != nil || got != want {
			t.Errorf("ParseClock(%q) = %d, %v; ожидалось %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"25:00", "утром", "12:75"} {
		if _, err := ParseClock(bad); err == nil {
			t.Errorf("ParseClock(%q) должен давать ошибку", bad)
		}
	}
}

func TestProfilePatch(t *testing.T) {
	got, err := ProfilePatch(json.RawMessage(`{"morning_plan":"08:30","quiet_start":"нет","default_tone":"soft"}`), models.ChatProfile{Timezone: "Europe/Moscow"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got["morning_plan_min"] != 510 || got["quiet_start_min"] != nil || got["default_tone"] != "soft" {
		t.Fatalf("патч: %+v", got)
	}
	if v, ok := got["quiet_end_min"]; !ok || v != nil {
		t.Fatalf("тихие часы убираются целиком: %+v", got)
	}
	if _, err := ProfilePatch(json.RawMessage(`{"morning_plan":"нет"}`), models.ChatProfile{Timezone: "UTC"}, time.Now()); err == nil {
		t.Fatal("утренний план нельзя убрать")
	}
	if _, err := ProfilePatch(json.RawMessage(`{"timezone":"Mars/Base"}`), models.ChatProfile{Timezone: "UTC"}, time.Now()); err == nil {
		t.Fatal("неизвестная таймзона должна давать ошибку")
	}
	if _, err := ProfilePatch(json.RawMessage(`{}`), models.ChatProfile{Timezone: "UTC"}, time.Now()); err == nil {
		t.Fatal("пустой патч должен давать ошибку")
	}
}

func TestOneBoundOfQuietHoursKeepsTheOtherAndTheSameZoneIsNoChange(t *testing.T) {
	end := 420
	got, err := ProfilePatch(json.RawMessage(`{"quiet_start":"22:00","timezone":"Asia/Qyzylorda"}`), models.ChatProfile{Timezone: "Asia/Qyzylorda", QuietEndMin: &end}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got["quiet_start_min"] != 1320 || got["quiet_end_min"] != 420 {
		t.Fatalf("патч: %+v", got)
	}
	if _, moved := got["timezone"]; moved {
		t.Fatalf("тот же часовой пояс попал в патч: %+v", got)
	}
	if _, err := ProfilePatch(json.RawMessage(`{"quiet_start":"23:00"}`), models.ChatProfile{Timezone: "UTC"}, time.Now()); err == nil {
		t.Fatal("одна граница без прежних тихих часов должна давать ошибку")
	}
}

func TestTasksCreateBuildsBody(t *testing.T) {
	f, srv := newFake(t, map[string]string{
		"POST /api/v1/tasks":      `{"id":"` + taskID + `","title":"Зал","recurrence_kind":"days_of_week","start_time_minutes":1140,"estimated_duration_minutes":90,"is_active":true}`,
		"GET /api/v1/occurrences": `[]`,
	})
	clock := func() time.Time { return time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) }
	s := NewTasksTools(srv.URL, clock)
	run(t, s, "tasks_create_task", `{"title":"Зал","start_time":"19:00","end_time":"20:30","days":[1,3,5]}`)
	b := f.last("POST").Body
	if b["start_time_minutes"] != 1140.0 || b["estimated_duration_minutes"] != 90.0 || b["recurrence_kind"] != "days_of_week" {
		t.Fatalf("тело задачи: %+v", b)
	}
	if b["requires_pomodoro"] != false || b["start_date"] != "2026-12-11" {
		t.Fatalf("событие во времени без помидоров, с сегодняшнего дня: %+v", b)
	}

	run(t, s, "tasks_create_task", `{"title":"Английский","effort_minutes":60,"repeat":"daily"}`)
	b = f.last("POST").Body
	if b["effort_minutes"] != 60.0 || b["requires_pomodoro"] != true || b["start_time_minutes"] != nil || b["recurrence_params"] != nil {
		t.Fatalf("работа объёмом: %+v", b)
	}
}

func TestTasksUpdateKeepsOtherFields(t *testing.T) {
	stored := `{"id":"` + taskID + `","title":"Зал","description":"ноги","recurrence_kind":"daily","start_date":"2026-12-01","start_time_minutes":420,"estimated_duration_minutes":90,"requires_pomodoro":false,"priority":2,"is_active":true,"activity_kind":"useful","reschedulable":false}`
	f, srv := newFake(t, map[string]string{
		"GET /api/v1/tasks":           "[" + stored + "]",
		"GET /api/v1/tasks/" + taskID: stored,
		"PUT /api/v1/tasks/" + taskID: stored,
	})
	s := NewTasksTools(srv.URL, time.Now)
	run(t, s, "tasks_update_task", `{"task":"зал","start_time":"07:30","apply_to":"all"}`)
	b := f.last("PUT").Body
	if b["start_time_minutes"] != 450.0 || b["estimated_duration_minutes"] != 90.0 || b["description"] != "ноги" || b["priority"] != 2.0 {
		t.Fatalf("PUT должен сохранить остальные поля: %+v", b)
	}
	if _, ok := b["id"]; ok {
		t.Fatalf("служебные поля не уходят в PUT: %+v", b)
	}
	run(t, s, "tasks_update_task", `{"task":"зал","start_time":"09:00","end_time":"08:30","apply_to":"all"}`)
	if b := f.last("PUT").Body; b["start_time_minutes"] != 540.0 || b["estimated_duration_minutes"] != 90.0 {
		t.Fatalf("прежний конец при переносе начала не мешает перенести событие целиком: %+v", b)
	}
	if _, _, err := s.Execute(context.Background(), "tasks_update_task", json.RawMessage(`{"task":"зал","start_time":"09:00","end_time":"08:45","apply_to":"all"}`)); err == nil {
		t.Fatal("конец раньше начала должен быть ошибкой")
	}
}

func TestTasksResolveAmbiguous(t *testing.T) {
	_, srv := newFake(t, map[string]string{
		"GET /api/v1/tasks": `[{"id":"a","title":"Зал утром","is_active":true},{"id":"b","title":"Зал вечером","is_active":true}]`,
	})
	s := NewTasksTools(srv.URL, time.Now)
	_, _, err := s.Execute(context.Background(), "tasks_delete_task", json.RawMessage(`{"task":"зал"}`))
	if err == nil || !strings.Contains(err.Error(), "Зал утром") {
		t.Fatalf("неоднозначное название должно перечислять кандидатов: %v", err)
	}
}

func TestPomodoroUnavailableIsAnError(t *testing.T) {
	s := NewPomodoroTools("http://127.0.0.1:1", nil, time.Now)
	_, handled, err := s.Execute(context.Background(), "pomodoro_control", json.RawMessage(`{"action":"pause"}`))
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

// TestToolSchemasAreSimple keeps the toolset small and its schemas plain: one JSON type per property (some
// providers reject type lists), required fields that exist, and descriptions a model can act on.
func TestToolSchemasAreSimple(t *testing.T) {
	seen := map[string]bool{}
	total := 0
	for _, src := range []*Static{NewCoreTools(nil, 1, time.Now), NewTasksTools("http://x", time.Now), NewPomodoroTools("http://x", nil, time.Now), NewStudyTools("http://x", "", time.Now)} {
		for _, d := range src.Definitions(context.Background()) {
			total++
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
			params := d.Function.Parameters
			if typ, _ := params["type"].(string); typ != "object" {
				t.Fatalf("у %s схема параметров не объект", name)
			}
			props, _ := params["properties"].(map[string]any)
			for pname, p := range props {
				checkProp(t, name+"."+pname, p)
			}
			if req, ok := params["required"].([]string); ok {
				for _, r := range req {
					if _, ok := props[r]; !ok {
						t.Fatalf("%s: обязательное поле %s не описано", name, r)
					}
				}
			}
		}
	}
	if total > 32 {
		t.Fatalf("инструментов %d — для маленькой модели слишком много", total)
	}
}

func checkProp(t *testing.T, path string, p any) {
	t.Helper()
	m, ok := p.(map[string]any)
	if !ok {
		t.Fatalf("%s: свойство не объект", path)
	}
	typ, ok := m["type"].(string)
	if !ok {
		t.Fatalf("%s: type должен быть одной строкой, а не %v", path, m["type"])
	}
	if typ == "array" {
		checkProp(t, path+"[]", m["items"])
	}
}

func TestPomodorosOfADayAreCountedByCodeInHisTime(t *testing.T) {
	raw := json.RawMessage(`{"sessions":[
		{"id":"c","kind":"focus","started_at":"2026-12-25T17:57:00Z","ended_at":"2026-12-25T18:06:00Z","focus_seconds":540,"outcome":"interrupted","label":"Чтение"},
		{"id":"b","kind":"break","started_at":"2026-12-25T10:30:00Z","ended_at":"2026-12-25T10:35:00Z","outcome":"completed"},
		{"id":"a","kind":"focus","started_at":"2026-12-25T10:03:00Z","ended_at":"2026-12-25T10:28:00Z","focus_seconds":1500,"outcome":"completed","task_external_id":"t1","task_title_snapshot":"Работа"}]}`)
	want := "Помидоров 2 (засчитан — 1, прерван — 1), работы 34 мин. По делам: Работа — 1, Чтение — 1. Перерывов 1.\n" +
		"1. с 15:03 до 15:28, работа 25 мин, Работа, засчитан, session_id a, task_id t1\n" +
		"2. с 22:57 до 23:06, работа 9 мин, Чтение, прерван, session_id c"
	if got := sessionsText(raw, decemberEleventh().In(time.FixedZone("+05", 5*3600))); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := sessionsText(json.RawMessage(`{"sessions":[]}`), decemberEleventh()); got != "Помидоров нет, перерывов 0." {
		t.Errorf("an empty day: %s", got)
	}
}

func TestTheDayAtTheLaptopIsSummedByCode(t *testing.T) {
	laptop := json.RawMessage(`{"date":"2026-12-25","totals":{"useful_seconds":3840,"remote_seconds":12720,"unplanned_seconds":600,"rest_seconds":1200},
		"activities":[{"activity":"Работа","kind":"remote","seconds":12720},{"activity":"Чтение","kind":"useful","seconds":3840},{"activity":"Счета","kind":"unplanned","seconds":600},{"activity":"Видео","kind":"rest","seconds":1200}],
		"apps":[{"app":"msrdc","kind":"remote","seconds":12660}]}`)
	full := json.RawMessage(`{"date":"2026-12-25","totals":{"useful_seconds":6720,"remote_seconds":12720,"unplanned_seconds":2400,"rest_seconds":1200,"unknown_seconds":60},
		"activities":[{"activity":"Работа","kind":"remote","seconds":12720},{"activity":"Чтение","kind":"useful","seconds":3840},{"activity":"Зал","kind":"useful","seconds":2880},{"activity":"Дорога","kind":"unplanned","seconds":1800},{"activity":"Счета","kind":"unplanned","seconds":600},{"activity":"Видео","kind":"rest","seconds":1200}]}`)
	want := "Активность за 2026-12-25, минуты.\n" +
		"Работа за ноутбуком по плану 276 (из них удалённая 212): Работа 212, Чтение 64.\n" +
		"Полезное вне плана за ноутбуком 10: Счета 10.\n" +
		"Отдых за ноутбуком 20: Видео 20.\n" +
		"Не за ноутбуком, по данным бота, это не работа: по плану 48, вне плана 30, отдых 0: Зал 48 (по плану), Дорога 30 (полезное вне плана).\n" +
		"Экран без движения 0, не определено 1.\n" +
		"Программы: msrdc 211 (удалённая работа).\n"
	if got := activityText(full, laptop); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := activityText(full, nil); !strings.Contains(got, "Отделить ноутбук от остального не вышло") || !strings.Contains(got, "по плану 324") {
		t.Errorf("без разделения это сказано прямо: %s", got)
	}
}

func TestAPausedPomodoroCountsTowardsTheWorkOfTheDay(t *testing.T) {
	raw := json.RawMessage(`{"sessions":[
		{"id":"a","kind":"focus","started_at":"2026-12-11T10:00:00Z","ended_at":"2026-12-11T10:25:00Z","focus_seconds":1500,"outcome":"completed","label":"Чтение"},
		{"id":"b","kind":"focus","started_at":"2026-12-11T10:30:00Z","planned_duration_seconds":1500,"paused_at":"2026-12-11T10:47:00Z","paused_total_seconds":120,"label":"Чтение"}]}`)
	got := sessionsText(raw, decemberEleventh())
	for _, want := range []string{"работы 40 мин (из них 15 мин в незаконченном помидоре, на паузе с 10:47)", "работа 15 мин, Чтение, на паузе с 10:47"} {
		if !strings.Contains(got, want) {
			t.Errorf("нет %q: %s", want, got)
		}
	}
}
