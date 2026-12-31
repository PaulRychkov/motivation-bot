package app

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestLastOfflineEndByPlan(t *testing.T) {
	byID := map[string]map[string]any{
		"gym":   eventTask("gym", "Зал", 420, 70, false),
		"work":  eventTask("work", "Работа", 600, 540, true),
		"lunch": eventTask("lunch", "Обед", 780, 60, false),
	}
	occs := []map[string]any{{"task_id": "gym"}, {"task_id": "work"}, {"task_id": "lunch"}}
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	dayStart := time.Date(2026, 12, 11, 0, 0, 0, 0, loc)
	day := logic.EventDay{Day: dayStart, Events: logic.PlanEventsFrom(byID, occs, nil)}
	at := func(minute int) time.Time { return dayStart.Add(time.Duration(minute) * time.Minute) }
	if _, ok := day.LastOfflineEnd(at(450)); ok {
		t.Fatal("во время зала ни одно событие ещё не закончилось")
	}
	if end, ok := day.LastOfflineEnd(at(700)); !ok || !end.Equal(at(490)) {
		t.Fatalf("после зала: %s %v", end, ok)
	}
	if end, ok := day.LastOfflineEnd(at(900)); !ok || !end.Equal(at(840)) {
		t.Fatalf("после обеда считается последнее событие, а не работа с помидорами: %s %v", end, ok)
	}
}

func TestStallNudgeSparesUnplannedWorkAndOfflineEvents(t *testing.T) {
	laptop := &fakeLaptop{}
	srv := httptest.NewServer(laptop)
	defer srv.Close()
	a := sqliteApp(t, srv.URL)
	a.Prod = &recordingSender{}
	ctx := context.Background()
	p, _, err := a.EnsureProfile(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	now := time.Date(2026, 12, 11, 14, 0, 0, 0, loc).UTC()
	localDate, localMin := logic.LocalDate(now, loc), logic.LocalMinutes(now, loc)
	byID := map[string]map[string]any{"t1": {"id": "t1", "title": "Диплом", "progress": "needs_action"}}
	occs := []map[string]any{{"task_id": "t1"}}

	laptop.set(map[string]any{"tracking": true, "kind": "unplanned", "activity": "Почта"}, "idle")
	a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin, a.eventDay(ctx, p, loc, now, localDate, byID, occs))
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("полезное вне плана — не простой, получено %d", n)
	}

	withLunch := map[string]map[string]any{"t1": byID["t1"], "lunch": eventTask("lunch", "Обед", 780, 60, false)}
	laptop.set(map[string]any{"tracking": false}, "idle")
	lunchOccs := append(occs, map[string]any{"task_id": "lunch"})
	a.maybeStallNudge(ctx, p, loc, now, withLunch, lunchOccs, localDate, localMin, a.eventDay(ctx, p, loc, now, localDate, withLunch, lunchOccs))
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("офлайн на обеде не считается простоем, получено %d", n)
	}

	a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin, a.eventDay(ctx, p, loc, now, localDate, byID, occs))
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("ни ноутбук, ни телефон ничего не присылают — про простой говорить не с чего, получено %d", n)
	}

	healthBatch(t, a, "w", `{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:25:00.000Z","record_id":"old","modified_ms":1,"exercise":"yoga"}`)
	a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin, a.eventDay(ctx, p, loc, now, localDate, byID, occs))
	if n := len(laptopRestNudges(t, a)); n != 1 {
		t.Fatalf("пять часов без помидоров и без дел — простой, получено %d", n)
	}

	after := func(minutes, want int) {
		t.Helper()
		later := now.Add(time.Duration(minutes) * time.Minute)
		a.maybeStallNudge(ctx, p, loc, later, byID, occs, localDate, logic.LocalMinutes(later, loc), a.eventDay(ctx, p, loc, later, localDate, byID, occs))
		if n := len(laptopRestNudges(t, a)); n != want {
			t.Fatalf("через %d мин напоминаний %d, а не %d", minutes, n, want)
		}
	}
	after(50, 1)
	after(62, 2)
	text := "Работа стоит"
	if err := a.DB.Create(&models.DialogMessage{ID: uuid.New(), ChatProfileID: p.ID, Role: models.RoleAssistant, Origin: models.OriginBackground, Content: &text, InterventionID: &laptopRestNudges(t, a)[1].ID}).Error; err != nil {
		t.Fatal(err)
	}
	after(150, 2)
	after(185, 3)
}
