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
)

type fakeLaptop struct {
	mu     sync.Mutex
	status map[string]any
	phase  string
}

func (f *fakeLaptop) set(status map[string]any, phase string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.phase = status, phase
}

func (f *fakeLaptop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/api/v1/activity/status":
		_ = json.NewEncoder(w).Encode(f.status)
	case "/api/v1/state":
		_ = json.NewEncoder(w).Encode(map[string]any{"phase": f.phase})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func laptopRestNudges(t *testing.T, a *App) []models.Intervention {
	t.Helper()
	var out []models.Intervention
	if err := a.DB.Where("kind = ?", models.KindQuestion).Order("created_at").Find(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLaptopRestNudgeRemindsToWorkAndWaitsBetweenReminders(t *testing.T) {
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
	now := time.Date(2026, 12, 11, 11, 0, 0, 0, loc).UTC()
	localDate, localMin := logic.LocalDate(now, loc), logic.LocalMinutes(now, loc)
	byID := map[string]map[string]any{"t1": {"id": "t1", "title": "Диплом", "progress": "needs_action"}}
	occs := []map[string]any{{"task_id": "t1"}}
	rest := func(minutes int, kind string) map[string]any {
		since := now.Add(-time.Duration(minutes) * time.Minute)
		return map[string]any{"tracking": true, "kind": kind, "activity": "Развлекательное видео", "app": "chrome", "title": "Стрим - YouTube", "rest_since": since}
	}

	laptop.set(rest(10, "rest"), "focus")
	a.maybeLaptopRestNudge(ctx, p, loc, now, byID, occs, localDate, localMin, logic.EventDay{})
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("10 minutes of rest is not a reason to nudge yet, got %d", n)
	}

	laptop.set(rest(25, "rest"), "short_break")
	a.maybeLaptopRestNudge(ctx, p, loc, now, byID, occs, localDate, localMin, logic.EventDay{})
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("rest during a pomodoro break is allowed, got %d", n)
	}

	laptop.set(rest(25, "useful"), "focus")
	a.maybeLaptopRestNudge(ctx, p, loc, now, byID, occs, localDate, localMin, logic.EventDay{})
	if n := len(laptopRestNudges(t, a)); n != 0 {
		t.Fatalf("useful work is not rest, got %d", n)
	}

	laptop.set(rest(25, "rest"), "focus")
	a.maybeLaptopRestNudge(ctx, p, loc, now, byID, occs, localDate, localMin, logic.EventDay{})
	got := laptopRestNudges(t, a)
	if len(got) != 1 {
		t.Fatalf("25 minutes of rest must bring one nudge, got %d", len(got))
	}
	want := "Уже 25 мин отдыха за ноутбуком (Развлекательное видео: «Стрим - YouTube»). В планах: «Диплом». Пора поработать — запусти помидор."
	if got[0].Body != want {
		t.Fatalf("nudge text:\n got %q\nwant %q", got[0].Body, want)
	}

	later := now.Add(10 * time.Minute)
	laptop.set(rest(35, "rest"), "focus")
	a.maybeLaptopRestNudge(ctx, p, loc, later, byID, occs, localDate, logic.LocalMinutes(later, loc), logic.EventDay{})
	if n := len(laptopRestNudges(t, a)); n != 1 {
		t.Fatalf("a second nudge 10 minutes later is spam, got %d", n)
	}

	evening := time.Date(2026, 12, 11, 22, 0, 0, 0, loc).UTC()
	laptop.set(map[string]any{"tracking": true, "kind": "rest", "rest_since": evening.Add(-2 * time.Hour)}, "focus")
	a.maybeLaptopRestNudge(ctx, p, loc, evening, byID, occs, localDate, logic.LocalMinutes(evening, loc), logic.EventDay{})
	if n := len(laptopRestNudges(t, a)); n != 1 {
		t.Fatalf("rest after the evening review is free time, got %d", n)
	}
	if !strings.Contains(got[0].Body, "Пора поработать") {
		t.Fatalf("nudge must ask to work: %q", got[0].Body)
	}
}
