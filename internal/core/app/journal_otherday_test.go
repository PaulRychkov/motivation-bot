package app

import (
	"testing"
	"time"
)

func TestAMarkForAnotherDayNamesThatDay(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	at := time.Date(2026, 12, 29, 19, 30, 0, 0, time.UTC)
	for date, want := range map[string]string{
		"2026-12-28": " (за 28.12, а не за день отметки)",
		"2026-12-30": "",
		"":           "",
	} {
		if got := aboutOtherDay(map[string]any{"date": date}, at, loc); got != want {
			t.Errorf("%q: got %q, want %q", date, got, want)
		}
	}
}
