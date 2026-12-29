package tools

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestEventReport(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 13, 14, 0, 0, 0, loc)
	at := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, loc) }
	cases := []struct {
		args       string
		title      string
		start, end time.Time
		cancelled  bool
	}{
		{args: `{"event":"Зал","started_at":"6 00"}`, title: "Зал", start: at(13, 6, 0)},
		{args: `{"event":"Зал","started_at":"06:30","ended_at":"8.10"}`, title: "Зал", start: at(13, 6, 30), end: at(13, 8, 10)},
		{args: `{"event":"Ужин","started_at":"23:40","ended_at":"00:20"}`, title: "Ужин", start: at(12, 23, 40), end: at(13, 0, 20)},
		{args: `{"event":"Обед"}`, title: "Обед"},
		{args: `{"event":"Дорога","started_at":"13:30","ended_at":"14:06"}`, title: "Дорога", start: at(13, 13, 30), end: now},
		{args: `{"title":"Обед","cancelled":true,"started_at":"13:00"}`, title: "Обед", cancelled: true},
		{args: `{"event":"Зал","started_at":"2026-12-13T07:00:00+05:00"}`, title: "Зал", start: at(13, 7, 0)},
	}
	for _, tc := range cases {
		got, err := EventReport(json.RawMessage(tc.args), now)
		if err != nil {
			t.Errorf("%s: %v", tc.args, err)
			continue
		}
		same := func(p *time.Time, want time.Time) bool {
			return (p == nil && want.IsZero()) || (p != nil && p.Equal(want))
		}
		if got.Title != tc.title || got.Cancelled != tc.cancelled || !same(got.StartedAt, tc.start) || !same(got.EndedAt, tc.end) {
			t.Errorf("%s: %+v start %v end %v", tc.args, got, got.StartedAt, got.EndedAt)
		}
	}
	for _, bad := range []string{`{}`, `{"event":"Зал","started_at":"утром"}`, `{"event":"Зал","ended_at":"25:00"}`, `{"event":"Зал","started_at":"15:30"}`} {
		if _, err := EventReport(json.RawMessage(bad), now); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	end := at(13, 8, 10)
	view := EventReportView("Зал", models.EventRun{StartedAt: at(13, 6, 0).UTC(), EndedAt: &end, LocalDate: "2026-12-13"}, loc)
	if view["started"] != "06:00" || view["ended"] != "08:10" {
		t.Errorf("view %v", view)
	}
}

func TestMuteUntil(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 13, 22, 0, 0, 0, loc)
	cases := map[string]time.Time{
		``:                  now.Add(2 * time.Hour),
		`{}`:                now.Add(2 * time.Hour),
		`{"minutes":45}`:    now.Add(45 * time.Minute),
		`{"until":"23:30"}`: now.Add(90 * time.Minute),
		`{"until":"09:00"}`: now.Add(11 * time.Hour),
		`{"minutes":9000}`:  now.Add(24 * time.Hour),
	}
	for args, want := range cases {
		got, err := MuteUntil(json.RawMessage(args), now)
		if err != nil || got == nil || !got.Equal(want) {
			t.Errorf("%s: %v %v, want %s", args, got, err, want)
		}
	}
	if got, err := MuteUntil(json.RawMessage(`{"off":true}`), now); err != nil || got != nil {
		t.Errorf("off: %v %v", got, err)
	}
}

func TestParseClockWrittenWithASpace(t *testing.T) {
	for in, want := range map[string]int{"6 00": 360, "6 30": 390, "06:45": 405, "7.15": 435, "18-20": 1100, "0930": 570, "9": 540} {
		if got, err := ParseClock(in); err != nil || got != want {
			t.Errorf("ParseClock(%q) = %d %v, want %d", in, got, err, want)
		}
	}
}

func TestAnEventThatStillGoesOnHasNoStartFromHisWords(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 40, 0, 0, time.UTC)
	in, err := EventReport(json.RawMessage(`{"event":"Зал","still":true}`), now)
	if err != nil || !in.JustNow || in.StartedAt != nil {
		t.Fatalf("%+v, %v", in, err)
	}
	if !startUnsaid(in, models.EventRun{StartedAt: now.Add(-time.Second)}, now) {
		t.Fatal("the moment of the message is not the start of the event")
	}
	if startUnsaid(in, models.EventRun{StartedAt: now.Add(-time.Hour)}, now) {
		t.Fatal("a start known earlier stays known")
	}
	told := now.Add(-30 * time.Minute)
	in.StartedAt = &told
	if startUnsaid(in, models.EventRun{StartedAt: told}, now) {
		t.Fatal("he named the start")
	}
}
