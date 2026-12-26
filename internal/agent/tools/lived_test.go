package tools

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestFoodToldBeforeSleepBelongsToTheDayThatStillLasts(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	told := time.Date(2026, 12, 15, 1, 30, 0, 0, zone)
	log := func(args string) models.MealReport {
		t.Helper()
		forms := &openedForms{}
		srv := httptest.NewServer(forms)
		defer srv.Close()
		tool := NewStatic()
		FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Told: told, Today: "2026-12-14", Now: func() time.Time { return told.Add(time.Minute) }}.addMeal(tool)
		if _, err := logMeal(t, tool, args); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		return forms.meals()[0]
	}
	const food = `"items":[{"name":"плов","amount":""}]}`
	for date, want := range map[string]string{"сегодня": "2026-12-14", "вчера": "2026-12-13", "позавчера": "2026-12-12", "2026-12-15": "2026-12-14", "2026-12-14": "2026-12-14", "2026-12-13": "2026-12-13"} {
		if got := log(`{"date":"` + date + `",` + food).Date; got != want {
			t.Errorf("%s is %s, want %s", date, got, want)
		}
	}
	for _, date := range []string{"", "сегодня"} {
		for clock, want := range map[string]time.Time{
			"01:00": time.Date(2026, 12, 15, 1, 0, 0, 0, zone),
			"23:00": time.Date(2026, 12, 14, 23, 0, 0, 0, zone),
			"14:20": time.Date(2026, 12, 14, 14, 20, 0, 0, zone),
		} {
			if at := log(`{"date":"` + date + `","time":"` + clock + `",` + food).At; at == nil || !at.Equal(want) {
				t.Errorf("%q %s was eaten at %v, want %v", date, clock, at, want)
			}
		}
	}
}

func TestTheLivedClockFollowsTheCalendarByDay(t *testing.T) {
	noon := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	night := time.Date(2026, 12, 15, 1, 30, 0, 0, time.UTC)
	clock := func(at time.Time, today string) time.Time { return LivedClock(func() time.Time { return at }, today)() }
	if got := clock(noon, "2026-12-15"); !got.Equal(noon) {
		t.Errorf("noon became %v", got)
	}
	if got := clock(noon, ""); !got.Equal(noon) {
		t.Errorf("an unknown day changed the clock: %v", got)
	}
	if day, err := ParseDay("завтра", clock(night, "2026-12-14")); err != nil || day != "2026-12-15" {
		t.Errorf("tomorrow is %s, %v", day, err)
	}
}
