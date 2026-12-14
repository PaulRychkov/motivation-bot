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
