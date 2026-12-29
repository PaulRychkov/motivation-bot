package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func TestADayChangeIsNotARefusal(t *testing.T) {
	for _, c := range []struct {
		name, copyDay, outcome, follows string
	}{
		{"тот же день", "2026-12-11", models.OutcomePending, "copy"},
		{"перенос", "2026-12-12", models.OutcomeRescheduled, "rule"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/tasks" {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write([]byte(`[{"id":"copy","title":"Зал","source":"day_change","external_id":"rule:2026-12-11","start_date":"` + c.copyDay + `"}]`))
			}))
			defer srv.Close()
			a, ctx := sqliteApp(t, ""), context.Background()
			a.Tasks = tasksclient.New(srv.URL)
			profile, _, err := a.EnsureProfile(ctx, testChatID)
			if err != nil {
				t.Fatal(err)
			}
			day, _ := models.ParseDate("2026-12-11")
			source, rule, now := models.SourceTasks, "rule", time.Now().UTC()
			iv := models.Intervention{
				ChatProfileID: profile.ID, Kind: models.KindDeadlineReminder, TriggeredBy: models.TriggerSchedule,
				TaskSource: &source, TaskExternalID: &rule, Body: "Скоро зал", Tone: profile.DefaultTone,
				SentAt: now, WindowEndsAt: now.Add(time.Hour), Outcome: models.OutcomePending, Evidence: datatypes.JSON("[]"), LocalDate: day,
			}
			run := models.EventRun{ChatID: testChatID, TaskID: "rule", LocalDate: "2026-12-11", StartedAt: now, Source: models.EventRunSourceChat}
			for _, row := range []any{&iv, &run} {
				if err := a.DB.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}

			err = a.processInboxEvent(ctx, models.InboxEvent{
				EventID: "1", Source: models.SourceTasks, Type: "occurrence.skipped", OccurredAt: now,
				Payload: datatypes.JSON(`{"task_id":"rule","date":"2026-12-11","title":"Зал"}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.DB.First(&iv, "id = ?", iv.ID).Error; err != nil {
				t.Fatal(err)
			}
			if err := a.DB.First(&run, "id = ?", run.ID).Error; err != nil {
				t.Fatal(err)
			}
			if iv.Outcome != c.outcome || *iv.TaskExternalID != c.follows || run.TaskID != c.follows {
				t.Fatalf("напоминание %s у %s, старт у %s", iv.Outcome, *iv.TaskExternalID, run.TaskID)
			}
		})
	}
}
