package app

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func timedTask(id, title string, start, duration int, requiresPomodoro bool) map[string]any {
	return map[string]any{
		"id":                         id,
		"title":                      title,
		"start_time_minutes":         float64(start),
		"estimated_duration_minutes": float64(duration),
		"requires_pomodoro":          requiresPomodoro,
		"is_active":                  true,
		"progress":                   "needs_action",
	}
}

func TestOnlyTheStartOfABlockIsAnnounced(t *testing.T) {
	a := sqliteApp(t, "")
	a.Prod = &recordingSender{}
	a.Cfg.MeetingLeadMin = 15
	a.Cfg.MeetingSilenceMin = 7
	a.Cfg.MeetingMaxDurMin = 600
	ctx := context.Background()
	p, _, err := a.EnsureProfile(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	tasks := []map[string]any{
		timedTask("prep", "Сборы в зал", 400, 30, false),
		timedTask("gym", "Зал", 430, 70, false),
		timedTask("road", "Дорога из зала", 500, 30, false),
		timedTask("work", "Работа", 600, 540, true),
		timedTask("lunch", "Обед", 840, 60, false),
	}
	byID := map[string]map[string]any{}
	var occs []map[string]any
	for _, task := range tasks {
		id := task["id"].(string)
		byID[id] = task
		occs = append(occs, map[string]any{"task_id": id})
	}
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, loc)
	for minute := 360; minute < 1200; minute++ {
		now := day.Add(time.Duration(minute) * time.Minute).UTC()
		a.remindMeetingsSoon(ctx, p, loc, now, byID, occs, logic.LocalMinutes(now, loc), "2026-12-12")
	}

	var sent []models.Intervention
	if err := a.DB.Where("kind = ?", models.KindDeadlineReminder).Find(&sent).Error; err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, iv := range sent {
		stage := ""
		if iv.Stage != nil {
			stage = *iv.Stage
		}
		got = append(got, *iv.TaskExternalID+":"+stage)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != "prep:soon,work:soon,work:start" {
		t.Fatalf("reminders %v, want only the gym preparation and the start of work", got)
	}
	for _, iv := range sent {
		if !strings.Contains(iv.Body, "«") {
			t.Errorf("reminder without the task name: %q", iv.Body)
		}
	}
}

func TestAShortReminderComesAtItsTimeDuringWorkAndSilence(t *testing.T) {
	a := sqliteApp(t, "")
	a.Prod = &recordingSender{}
	ctx := context.Background()
	p, _, err := a.EnsureProfile(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, loc)
	until := day.Add(14 * time.Hour).UTC()
	p.MutedUntil = &until
	byID := map[string]map[string]any{
		"work": timedTask("work", "Работа", 600, 540, true),
		"ping": timedTask("ping", "Напоминание: Английский", 720, 5, false),
	}
	occs := []map[string]any{{"task_id": "work"}, {"task_id": "ping"}}
	sentBy := func(minute int) []models.Intervention {
		now := day.Add(time.Duration(minute) * time.Minute).UTC()
		a.remindMeetingsSoon(ctx, p, loc, now, byID, occs, logic.LocalMinutes(now, loc), "2026-12-12")
		var sent []models.Intervention
		if err := a.DB.Where("kind = ?", models.KindDeadlineReminder).Find(&sent).Error; err != nil {
			t.Fatal(err)
		}
		return sent
	}

	for minute := 700; minute < 720; minute++ {
		if n := len(sentBy(minute)); n != 0 {
			t.Fatalf("раньше названного часа не напоминает: %d в %d", n, minute)
		}
	}
	for minute := 720; minute < 740; minute++ {
		sentBy(minute)
	}
	sent := sentBy(740)
	if len(sent) != 1 || *sent[0].TaskExternalID != "ping" || !strings.Contains(sent[0].Body, "Английский") {
		t.Fatalf("одно напоминание в свой час, несмотря на работу и тишину: %+v", sent)
	}
}
