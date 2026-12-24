package tools

import "time"

func LivedClock(now Clock, today string) Clock {
	return func() time.Time {
		at := now()
		day, err := time.ParseInLocation(isoDay, today, at.Location())
		if err != nil || !midnightOf(at).After(day) {
			return at
		}
		return day.AddDate(0, 0, 1).Add(-time.Second)
	}
}

func midnightOf(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
}
