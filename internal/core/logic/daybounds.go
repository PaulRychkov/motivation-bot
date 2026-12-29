package logic

import (
	"slices"
	"time"
)

const (
	DayStartSleep    = "sleep"
	DayStartActivity = "activity"
	DayStartMidnight = "midnight"

	NightGap       = 3 * time.Hour
	LatestDayStart = 12 * time.Hour
	NightsForUsual = 14 * 24 * time.Hour
	nightSleepMin  = 90 * time.Minute
	fewestNights   = 5
)

type DaySpan struct {
	Date string
	From time.Time
	To   time.Time
}

func (d DaySpan) Has(t time.Time) bool {
	return !t.Before(d.From) && t.Before(d.To)
}

type Awake struct {
	From time.Time
	To   time.Time
}

func StartOfDay(midnight, now time.Time, sleeps []HealthSession, awake []Awake, latest time.Duration) (time.Time, string) {
	if now.Before(midnight) {
		return midnight, DayStartMidnight
	}
	if at, ok := nightSleepStart(midnight, sleeps); ok {
		return at, DayStartSleep
	}
	limit := midnight.Add(min(max(latest, 0), LatestDayStart))
	var last time.Time
	for _, a := range awake {
		if a.To.After(last) && !a.From.After(midnight) {
			last = a.To
		}
	}
	if last.IsZero() || midnight.Sub(last) >= NightGap {
		bedtime := midnight.Add(usualNightStart(midnight, sleeps))
		up := slices.IndexFunc(awake, func(a Awake) bool { return a.From.After(midnight) && a.From.Before(bedtime) })
		switch {
		case up >= 0:
			last = awake[up].To
		case now.Before(bedtime):
			return limit, DayStartActivity
		default:
			return midnight, DayStartMidnight
		}
	}
	for _, a := range awake {
		if !a.From.After(midnight) {
			continue
		}
		if a.From.Sub(last) >= NightGap {
			return within(last, midnight, limit), DayStartActivity
		}
		if a.To.After(last) {
			last = a.To
		}
	}
	if now.Sub(last) >= NightGap {
		return within(last, midnight, limit), DayStartActivity
	}
	return limit, DayStartActivity
}

func usualNightStart(midnight time.Time, sleeps []HealthSession) time.Duration {
	var starts []time.Duration
	for night := midnight.Add(-NightsForUsual); night.Before(midnight); night = night.AddDate(0, 0, 1) {
		if at, ok := nightSleepStart(night, sleeps); ok {
			starts = append(starts, at.Sub(night))
		}
	}
	if len(starts) < fewestNights {
		return 0
	}
	slices.Sort(starts)
	return starts[len(starts)/2]
}

func nightSleepStart(midnight time.Time, sleeps []HealthSession) (time.Time, bool) {
	var at time.Time
	found := false
	for _, s := range sleeps {
		if s.Kind != PhoneSleep || s.End.Sub(s.Start) < nightSleepMin || !s.End.After(midnight) || !s.Start.Before(midnight.Add(LatestDayStart)) {
			continue
		}
		if !found || s.Start.Before(at) {
			at, found = s.Start, true
		}
	}
	if !found {
		return time.Time{}, false
	}
	return within(at, midnight, midnight.Add(LatestDayStart)), true
}

func within(at, from, to time.Time) time.Time {
	switch {
	case at.Before(from):
		return from
	case at.After(to):
		return to
	}
	return at.In(from.Location())
}
