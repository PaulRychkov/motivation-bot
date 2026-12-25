package app

import (
	"context"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func seenPlan(ahead, done, overflow int) *models.PomodoroSummary {
	s := &models.PomodoroSummary{Total: ahead + done, Done: done, Overflow: overflow}
	for i := range ahead + done + overflow {
		s.Slots = append(s.Slots, models.PlanSlot{Idx: i, TaskID: "work", Title: "Работа", Done: i < done, Overflow: i >= ahead+done})
	}
	return s
}

func TestTheMorningPlanOutlivesTheDay(t *testing.T) {
	a, ctx := sqliteApp(t, ""), context.Background()
	const day, next = "2026-12-25", "2026-12-26"
	for _, step := range []struct {
		name string
		date string
		seen *models.PomodoroSummary
		want int
	}{
		{"nothing seen yet", day, nil, 0},
		{"first look in the morning", day, seenPlan(20, 0, 0), 20},
		{"a task is added", day, seenPlan(23, 0, 0), 23},
		{"half of the time has passed", day, seenPlan(8, 3, 9), 23},
		{"the evening", day, seenPlan(0, 4, 12), 23},
		{"the laptop is silent", day, &models.PomodoroSummary{PlanLost: true}, 23},
		{"the next day", next, seenPlan(5, 0, 0), 5},
		{"a day first seen in the evening", "2026-12-27", seenPlan(0, 4, 12), 0},
	} {
		if got := a.dayPlan(ctx, testChatID, step.date, step.seen).Slots(); got != step.want {
			t.Fatalf("%s: %d, want %d", step.name, got, step.want)
		}
	}
	if got := a.keptPlan(ctx, testChatID, day).Slots(); got != 23 {
		t.Fatalf("kept: %d", got)
	}
	tasks := []models.DayTask{{TaskID: "work", Status: "skipped"}}
	plan := a.keptPlan(ctx, testChatID, day)
	if got := plannedSlots(plan, tasks, true); got != 0 {
		t.Fatalf("a skipped window stays planned: %d", got)
	}
	if got := plannedSlots(plan, nil, false); got != 23 {
		t.Fatalf("unknown tasks drop nothing: %d", got)
	}
}
