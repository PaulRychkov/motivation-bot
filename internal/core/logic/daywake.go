package logic

import (
	"sort"
	"time"
)

const (
	WakeBySleep    = "sleep"
	WakeByActivity = "activity"
	WakeByPlan     = "plan"

	earliestWake = 3 * time.Hour
	latestWake   = 16 * time.Hour
	sleepSettles = 30 * time.Minute
)

type DayWake struct {
	At     time.Time
	Source string
}

func WakeTime(midnight, planned time.Time, night *HealthSession, signs []Awake) DayWake {
	sorted := append([]Awake(nil), signs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].From.Before(sorted[j].From) })
	if night != nil {
		return wakeAfter(*night, planned, sorted)
	}
	last := midnight.Add(-NightGap)
	longest := NightGap
	wake := DayWake{At: planned, Source: WakeByPlan}
	for _, s := range sorted {
		if s.From.After(midnight.Add(latestWake)) {
			break
		}
		if gap := s.From.Sub(last); gap >= longest && !s.From.Before(midnight.Add(earliestWake)) {
			longest = gap
			wake = DayWake{At: s.From, Source: WakeByActivity}
		}
		if s.To.After(last) {
			last = s.To
		}
	}
	return wake
}

func wakeAfter(night HealthSession, planned time.Time, signs []Awake) DayWake {
	if !night.maybeUnfinished() {
		return DayWake{At: night.End, Source: WakeBySleep}
	}
	for _, s := range signs {
		switch {
		case s.To.Before(night.End):
			continue
		case s.From.Sub(night.End) <= sleepSettles:
			return DayWake{At: night.End, Source: WakeBySleep}
		}
		return DayWake{At: s.From, Source: WakeByActivity}
	}
	return DayWake{At: planned, Source: WakeByPlan}
}

func (r LaptopReport) Signs() []Awake {
	out := make([]Awake, 0, len(r.Timeline))
	for _, s := range r.Timeline {
		if class := LaptopSpanClass(s.Kind, s.Category); class != ClassAway && class != ClassUnknown {
			out = append(out, Awake{From: s.Start, To: s.End})
		}
	}
	return out
}
