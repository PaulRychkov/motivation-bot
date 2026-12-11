package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func occurrenceOf(task map[string]any, status string) map[string]any {
	return map[string]any{"task_id": task["id"], "status": status, "progress_minutes": 0, "task": task}
}

func TestDayReportUsesConfirmedEventStarts(t *testing.T) {
	lunch := eventTask("lunch", "Обед", 840, 60, false)
	lunch["confirm_start"] = true
	walk := eventTask("walk", "Прогулка", 1140, 30, false)
	work := eventTask("work", "Работа", 600, 240, true)
	occs := []map[string]any{occurrenceOf(work, "pending"), occurrenceOf(lunch, "pending"), occurrenceOf(walk, "pending")}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/occurrences" || r.URL.Query().Get("from") != gymDate {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"occurrences": occs})
	}))
	defer srv.Close()

	a := sqliteApp(t, "")
	a.Tasks = tasksclient.New(srv.URL)
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	started := time.Date(2026, 12, 9, 14, 20, 0, 0, loc).UTC()
	if err := a.DB.Create(&models.EventRun{ChatID: testChatID, TaskID: "lunch", LocalDate: gymDate, StartedAt: started, Source: models.EventRunSourceButton}).Error; err != nil {
		t.Fatal(err)
	}

	view, err := a.DayReport(context.Background(), testChatID, gymDate)
	if err != nil {
		t.Fatal(err)
	}
	r := view.Report
	var got []string
	for _, e := range r.Events {
		got = append(got, e.From+"-"+e.To+" "+e.Title+" "+e.Source)
	}
	want := []string{"14:20-15:20 Обед " + logic.EventByConfirmed, "19:00-19:30 Прогулка " + logic.EventByPlan}
	if strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Fatalf("events of the report:\n got %v\nwant %v", got, want)
	}
	if r.NeutralMinutes != 90 {
		t.Fatalf("lunch 60 by fact and the walk 30 by plan, got neutral %d", r.NeutralMinutes)
	}
	if !strings.Contains(view.Message, "14:20–15:20 Обед (старт подтверждён)") {
		t.Fatalf("the report says when the lunch really was:\n%s", view.Message)
	}
	var missing []string
	for _, s := range r.Missing() {
		missing = append(missing, s.Name)
	}
	if strings.Contains(strings.Join(missing, ","), "задачи") {
		t.Fatalf("tasks are available: %v", missing)
	}
}
