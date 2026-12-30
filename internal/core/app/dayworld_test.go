package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type dayWorld struct {
	mu        sync.Mutex
	loc       *time.Location
	tasks     []map[string]any
	statuses  map[string]string
	workouts  []tasksclient.Record
	program   *tasksclient.Program
	food      []tasksclient.DayFood
	weekFood  tasksclient.Rating
	worked    func(date string) bool
	completed []string
	a         *App
	out       *recordingSender
	p         models.ChatProfile
}

func (w *dayWorld) occurrences(date, status string) []map[string]any {
	var out []map[string]any
	for _, task := range w.tasks {
		id := task["id"].(string)
		state := w.statuses[date+"/"+id]
		if state == "" {
			state = "pending"
		}
		if status != "" && status != state {
			continue
		}
		out = append(out, map[string]any{"id": date + "/" + id, "task_id": id, "date": date, "status": state, "task": task})
	}
	return out
}

func (w *dayWorld) occurrencesBetween(from, to, status string) []map[string]any {
	day, err := time.Parse("2006-01-02", from)
	if err != nil {
		return nil
	}
	var out []map[string]any
	for ; day.Format("2006-01-02") <= to; day = day.AddDate(0, 0, 1) {
		out = append(out, w.occurrences(day.Format("2006-01-02"), status)...)
	}
	return out
}

func (w *dayWorld) nutrition(from, to string) tasksclient.Nutrition {
	out := tasksclient.Nutrition{Rating: w.weekFood}
	for _, day := range w.food {
		if day.Date >= from && day.Date <= to {
			out.Days = append(out.Days, day)
		}
	}
	return out
}

func (w *dayWorld) serveTasks(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	reply := func(v any) { _ = json.NewEncoder(rw).Encode(v) }
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	switch {
	case path == "/tasks":
		reply(map[string]any{"tasks": w.tasks})
	case path == "/occurrences":
		reply(map[string]any{"occurrences": w.occurrencesBetween(from, to, r.URL.Query().Get("status"))})
	case strings.HasPrefix(path, "/occurrences/") && r.Method == http.MethodPost:
		id, action, _ := cutLast(strings.TrimPrefix(path, "/occurrences/"))
		state := map[string]string{"complete": "completed", "reopen": "pending", "skip": "skipped"}[action]
		if state == "" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		w.statuses[id] = state
		w.completed = append(w.completed, action+" "+id)
		reply(map[string]any{"id": id, "status": state})
	case path == "/records/workout":
		list := []tasksclient.Record{}
		for _, rec := range w.workouts {
			if rec.Date >= from && rec.Date <= to {
				list = append(list, rec)
			}
		}
		reply(list)
	case path == "/records/meal":
		reply([]tasksclient.Record{})
	case path == "/sport/summary" && w.program != nil:
		data, _ := json.Marshal(w.program)
		reply(tasksclient.SportSummary{Program: &tasksclient.Record{ID: "program", Kind: "program", Data: data}})
	case path == "/nutrition/overview" && w.food != nil:
		reply(w.nutrition(from, to))
	case path == "/features":
		reply([]map[string]any{{"key": featureSport, "active": true}, {"key": featureSurvey, "active": true}})
	default:
		rw.WriteHeader(http.StatusNotFound)
	}
}

func cutLast(path string) (string, string, bool) {
	at := strings.LastIndex(path, "/")
	if at < 0 {
		return path, "", false
	}
	return path[:at], path[at+1:], true
}

func (w *dayWorld) serveLaptop(rw http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	midnight, err := time.ParseInLocation("2006-01-02", date, w.loc)
	if err != nil || !strings.Contains(r.URL.Path, "activity/report") {
		rw.WriteHeader(http.StatusNotFound)
		return
	}
	report := map[string]any{"date": date, "timeline": []any{}, "activities": []any{}, "segments": 0}
	if w.worked == nil || w.worked(date) {
		from, to := midnight.Add(10*time.Hour), midnight.Add(18*time.Hour)
		report["timeline"] = []any{map[string]any{"start": from.Format(time.RFC3339), "end": to.Format(time.RFC3339), "kind": "useful", "activity": "программирование", "category": "programming"}}
		report["activities"] = []any{map[string]any{"activity": "программирование", "kind": "useful", "category": "programming", "seconds": 8 * 3600}}
		report["totals"] = map[string]any{"useful": 8 * 3600}
		report["segments"] = 1
	}
	_ = json.NewEncoder(rw).Encode(report)
}

func newDayWorld(t *testing.T, tasks ...map[string]any) *dayWorld {
	t.Helper()
	w := &dayWorld{statuses: map[string]string{}, tasks: tasks, out: &recordingSender{}}
	w.loc, _ = time.LoadLocation("Asia/Qyzylorda")
	laptop := httptest.NewServer(http.HandlerFunc(w.serveLaptop))
	t.Cleanup(laptop.Close)
	api := httptest.NewServer(http.HandlerFunc(w.serveTasks))
	t.Cleanup(api.Close)
	w.a = sqliteApp(t, laptop.URL)
	w.a.Tasks = tasksclient.New(api.URL)
	w.a.Prod = w.out
	p, _, err := w.a.EnsureProfile(context.Background(), testChatID)
	if err != nil {
		t.Fatal(err)
	}
	w.p = p
	return w
}

func (w *dayWorld) atLocalNoon(t *testing.T) {
	t.Helper()
	w.p.Timezone = noonZone()
	loc, err := time.LoadLocation(w.p.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	w.loc = loc
	if err := w.a.DB.Model(&models.ChatProfile{}).Where("id = ?", w.p.ID).Update("timezone", w.p.Timezone).Error; err != nil {
		t.Fatal(err)
	}
}

func gymTasks() []map[string]any {
	prep := eventTask("prep", "Сборы в зал", 400, 30, false)
	prep["confirm_start"] = true
	prep["activity_kind"] = "unplanned"
	gym := eventTask("gym", "Зал", 430, 70, false)
	gym["measured_by"] = "workout"
	return []map[string]any{prep, gym}
}

func (w *dayWorld) told(date, status string, groups ...string) {
	list := []tasksclient.DoneGroup{}
	for i, name := range groups {
		list = append(list, tasksclient.DoneGroup{Name: name, Order: i + 1, Sets: 3, Exercises: []tasksclient.DoneExercise{}})
	}
	data, _ := json.Marshal(tasksclient.Workout{Title: strings.Join(groups, ", "), Type: "strength", Status: status, Groups: list})
	w.mu.Lock()
	defer w.mu.Unlock()
	w.workouts = append(w.workouts, tasksclient.Record{ID: "told-" + date + status, Kind: "workout", Date: date, Data: data})
}

func (w *dayWorld) health(t *testing.T, kind string, from, to, received time.Time) {
	t.Helper()
	id := kind + from.Format(time.RFC3339)
	detail, _ := json.Marshal(map[string]any{"record_id": id, "end": to.UTC().Format(time.RFC3339Nano), "exercise": "strength_training"})
	ev := models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: kind, OccurredAt: from.UTC(), Detail: detail, CreatedAt: received.UTC()}
	if err := w.a.DB.Create(&ev).Error; err != nil {
		t.Fatal(err)
	}
}

func (w *dayWorld) report(t *testing.T, date string) (logic.DayReport, string) {
	t.Helper()
	view, err := w.a.DayReport(context.Background(), testChatID, date)
	if err != nil {
		t.Fatal(err)
	}
	return view.Report, view.Message
}
