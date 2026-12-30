package app

import (
	"context"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func earlyEventFixture(t *testing.T) (*App, time.Time) {
	t.Helper()
	f, day := newOfflineFixture(t)
	f.byID["prep"]["start_time_minutes"] = float64(0)
	f.byID["prep"]["estimated_duration_minutes"] = float64(1)
	today := logic.LocalDate(time.Now(), f.loc)
	day.occs[today] = day.occs[gymDate]
	midnight, _ := time.ParseInLocation("2006-01-02", today, f.loc)
	if time.Since(midnight) < 2*time.Minute {
		t.Skip("the planned minute of the day has not passed yet")
	}
	return f.a, midnight.UTC()
}

func TestAnEventReportedWithoutATimeKeepsThePlannedOne(t *testing.T) {
	a, midnight := earlyEventFixture(t)
	ctx := context.Background()
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Сборы в зал"}); err != nil {
		t.Fatal(err)
	}
	got := eventRun(t, a, "prep")
	if !got.StartByPlan || !got.EndByPlan || !got.StartedAt.Equal(midnight) || got.EndedAt == nil || !got.EndedAt.Equal(midnight.Add(time.Minute)) {
		t.Fatalf("the plan stands for the times he did not name: %+v", got)
	}

	now := time.Now().UTC().Truncate(time.Second)
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Сборы в зал", StartedAt: &now}); err != nil {
		t.Fatal(err)
	}
	if got := eventRun(t, a, "prep"); got.StartByPlan || got.EndByPlan || !got.StartedAt.Equal(now) {
		t.Fatalf("a time he names replaces the planned one: %+v", got)
	}
}

func TestAnEventHappeningNowStartsNow(t *testing.T) {
	a, _ := earlyEventFixture(t)
	before := time.Now().UTC().Add(-time.Second)
	if _, err := a.MarkEventStarted(context.Background(), testChatID, models.EventStartRequest{Title: "Сборы в зал", JustNow: true}); err != nil {
		t.Fatal(err)
	}
	if got := eventRun(t, a, "prep"); got.StartByPlan || got.EndedAt != nil || got.StartedAt.Before(before) {
		t.Fatalf("what he is doing right now starts now: %+v", got)
	}
}

func TestAStartTakenFromThePlanIsMarkedWhenHeNamedOnlyTheEnd(t *testing.T) {
	a, _, _ := todayFixture(t)
	end := time.Now().UTC().Truncate(time.Second)
	if _, err := a.MarkEventStarted(context.Background(), testChatID, models.EventStartRequest{Title: "Зал", EndedAt: &end}); err != nil {
		t.Fatal(err)
	}
	if got := eventRun(t, a, "gym"); !got.StartByPlan || got.EndByPlan {
		t.Fatalf("the start comes from the plan, the end from him: %+v", got)
	}
}

func TestAnEventThatIsOverEndsNow(t *testing.T) {
	a, midnight := earlyEventFixture(t)
	ctx := context.Background()
	report := func(in models.EventStartRequest) models.EventRun {
		t.Helper()
		in.Title = "Сборы в зал"
		if _, err := a.MarkEventStarted(ctx, testChatID, in); err != nil {
			t.Fatal(err)
		}
		return eventRun(t, a, "prep")
	}
	if got := report(models.EventStartRequest{Finished: true}); !got.StartedAt.Equal(midnight) || got.EndedAt == nil || !got.EndByPlan {
		t.Fatalf("nothing speaks against the plan: %+v", got)
	}
	before := time.Now().UTC().Add(-time.Second)
	got := report(models.EventStartRequest{Finished: true, JustNow: true})
	if got.EndedAt == nil || got.EndedAt.Before(before) || got.EndByPlan || !got.StartByPlan || got.EndedAt.Sub(got.StartedAt) != time.Minute {
		t.Fatalf("it is over just now, whatever the plan says: %+v", got)
	}
	report(models.EventStartRequest{Cancelled: true})
	started := report(models.EventStartRequest{JustNow: true}).StartedAt
	if got := report(models.EventStartRequest{Finished: true}); !got.StartedAt.Equal(started) || got.EndedAt == nil || got.EndByPlan {
		t.Fatalf("what was going on ends: %+v", got)
	}
}
