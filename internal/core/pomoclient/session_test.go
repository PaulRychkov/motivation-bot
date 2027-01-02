package pomoclient

import (
	"testing"
	"time"
)

func TestASessionLeftOpenEndsWhenItsTimeIsUp(t *testing.T) {
	start := time.Date(2026, 12, 14, 14, 9, 8, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	paused, ended := at(7), at(5)
	for name, c := range map[string]struct {
		s    Session
		now  time.Time
		want *time.Time
	}{
		"still runs":              {Session{PlannedDurationSeconds: 1320}, at(10), nil},
		"a pause moves the end":   {Session{PlannedDurationSeconds: 1320, PausedTotalSeconds: 600}, at(30), nil},
		"nobody closed it":        {Session{PlannedDurationSeconds: 1320}, at(600), ptr(at(22))},
		"left on a pause":         {Session{PlannedDurationSeconds: 1320, PausedAt: &paused}, at(600), &paused},
		"closed by its own owner": {Session{PlannedDurationSeconds: 1320, EndedAt: &ended}, at(600), &ended},
	} {
		c.s.StartedAt = start
		got := c.s.Settled(c.now).EndedAt
		if (got == nil) != (c.want == nil) || got != nil && !got.Equal(*c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func ptr(t time.Time) *time.Time { return &t }

func TestWorkEndsWhereThePomodoroWasPaused(t *testing.T) {
	now := time.Date(2027, 1, 2, 19, 37, 0, 0, time.UTC)
	began, paused, ended := now.Add(-2*time.Hour), now.Add(-102*time.Minute), now.Add(-95*time.Minute)
	for name, tc := range map[string]struct {
		s     Session
		until time.Time
		ok    bool
	}{
		"running":  {Session{Kind: "focus", StartedAt: began}, now, true},
		"paused":   {Session{Kind: "focus", StartedAt: began, PausedAt: &paused}, paused, true},
		"finished": {Session{Kind: "focus", StartedAt: began, EndedAt: &ended}, ended, true},
		"a break":  {Session{Kind: "break", StartedAt: began, EndedAt: &ended}, time.Time{}, false},
	} {
		if got, ok := tc.s.WorkedUntil(now); ok != tc.ok || !got.Equal(tc.until) {
			t.Errorf("%s: %v, %v", name, got, ok)
		}
	}
}
