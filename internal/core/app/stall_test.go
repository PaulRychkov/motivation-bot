package app

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
)

func TestLastNonPomodoroEnd(t *testing.T) {
	byID := map[string]map[string]any{
		"gym":   eventTask("gym", "Зал", 420, 70, false),
		"work":  eventTask("work", "Работа", 600, 540, true),
		"lunch": eventTask("lunch", "Обед", 780, 60, false),
	}
	occs := []map[string]any{{"task_id": "gym"}, {"task_id": "work"}, {"task_id": "lunch"}}
	if _, ok := lastNonPomodoroEnd(byID, occs, 450); ok {
		t.Fatal("во время зала ни одно событие ещё не закончилось")
	}
	if end, ok := lastNonPomodoroEnd(byID, occs, 700); !ok || end != 490 {
		t.Fatalf("после зала: %d %v", end, ok)
	}
	if end, ok := lastNonPomodoroEnd(byID, occs, 900); !ok || end != 840 {
		t.Fatalf("после обеда считается последнее событие, а не работа с помидорами: %d %v", end, ok)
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
	a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin)
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("полезное вне плана — не простой, получено %d", n)
	}

	withLunch := map[string]map[string]any{"t1": byID["t1"], "lunch": eventTask("lunch", "Обед", 780, 60, false)}
	laptop.set(map[string]any{"tracking": false}, "idle")
	a.maybeStallNudge(ctx, p, loc, now, withLunch, append(occs, map[string]any{"task_id": "lunch"}), localDate, localMin)
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("офлайн на обеде не считается простоем, получено %d", n)
	}

	a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin)
	if n := len(laptopRestNudges(t, a)); n != 1 {
		t.Fatalf("пять часов без помидоров и без дел — простой, получено %d", n)
	}
}
