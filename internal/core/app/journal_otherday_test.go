package app

import (
	"testing"
	"time"
)

func TestTheJournalTellsItsOwnMarkFromHis(t *testing.T) {
	payload := map[string]any{"occurrence_id": "a1"}
	for name, c := range map[string]struct {
		own  []string
		kind string
		want string
	}{
		"closed by the bot": {[]string{"b2", "a1"}, "occurrence.completed", closedByBot},
		"marked by him":     {[]string{"b2"}, "occurrence.completed", taskEventTitles["occurrence.completed"]},
		"reopened by him":   {[]string{"a1"}, "occurrence.reopened", taskEventTitles["occurrence.reopened"]},
	} {
		if got := markTitle(changedDays{}, c.own, c.kind, payload); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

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
