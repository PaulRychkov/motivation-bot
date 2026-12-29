package logic

import (
	"testing"
	"time"
)

func TestTheDayLastsUntilSleep(t *testing.T) {
	loc := time.FixedZone("t", 5*3600)
	midnight := time.Date(2026, 12, 14, 0, 0, 0, 0, loc)
	at := func(h, m int) time.Time {
		return midnight.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	sleep := func(from, to time.Time) HealthSession { return HealthSession{Kind: PhoneSleep, Start: from, End: to} }
	var usual []HealthSession
	for back := 1; back <= 6; back++ {
		usual = append(usual, sleep(at(2-24*back, 30), at(9-24*back, 0)))
	}
	cases := []struct {
		name   string
		now    time.Time
		sleeps []HealthSession
		awake  []Awake
		want   time.Time
		source string
	}{
		{"fell asleep after midnight", at(9, 0), []HealthSession{sleep(at(2, 41), at(7, 36))}, nil, at(2, 41), DayStartSleep},
		{"fell asleep before midnight", at(9, 0), []HealthSession{sleep(at(-1, 0), at(7, 0))}, nil, midnight, DayStartSleep},
		{"a nap in the evening is not the night", at(9, 0), []HealthSession{sleep(at(-4, 0), at(-3, 0)), sleep(at(3, 10), at(11, 0))}, nil, at(3, 10), DayStartSleep},
		{"a second sleep does not move the start", at(13, 0), []HealthSession{sleep(at(1, 0), at(4, 0)), sleep(at(5, 0), at(9, 0))}, nil, at(1, 0), DayStartSleep},
		{"still awake, no sleep yet", at(1, 30), nil, []Awake{{at(-2, 0), at(1, 29)}}, at(5, 0), DayStartActivity},
		{"no band, a long silence is the night", at(10, 0), nil, []Awake{{at(-1, 0), at(1, 10)}, {at(8, 0), at(9, 0)}}, at(1, 10), DayStartActivity},
		{"no data at all", at(10, 0), nil, nil, midnight, DayStartMidnight},
		{"nothing seen since the evening, before the usual bedtime", at(1, 20), usual, []Awake{{at(-5, 0), at(-4, -20)}}, at(5, 0), DayStartActivity},
		{"wrote at night after a silent evening, then slept", at(10, 0), usual, []Awake{{at(-5, 0), at(-4, -20)}, {at(1, 20), at(1, 21)}, {at(9, 0), at(9, 5)}}, at(1, 21), DayStartActivity},
		{"nothing seen at all, past the usual bedtime", at(10, 0), usual, nil, midnight, DayStartMidnight},
		{"the day has not come yet", at(-3, 0), nil, nil, midnight, DayStartMidnight},
	}
	for _, tc := range cases {
		got, source := StartOfDay(midnight, tc.now, tc.sleeps, tc.awake, 5*time.Hour)
		if !got.Equal(tc.want) || source != tc.source {
			t.Errorf("%s: got %s (%s), want %s (%s)", tc.name, got.Format("15:04"), source, tc.want.Format("15:04"), tc.source)
		}
	}
}
