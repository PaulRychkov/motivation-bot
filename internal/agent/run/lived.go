package run

import (
	"fmt"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const isoDay = "2006-01-02"

type hours struct {
	now   tools.Clock
	today tools.Clock
}

func (s *Service) hoursIn(timezone string, day models.DaySnapshot) hours {
	now := s.clockIn(timezone)
	return hours{now: now, today: tools.LivedClock(now, livedOn(day, now()))}
}

func livedOn(day models.DaySnapshot, at time.Time) string {
	date := at.Format(isoDay)
	switch {
	case day.Date == "" || day.StartedAt.IsZero():
		return date
	case !at.Before(day.StartedAt):
		return day.Date
	case date >= day.Date:
		return shifted(day.Date, -1)
	}
	return date
}

func shifted(date string, days int) string {
	day, err := time.Parse(isoDay, date)
	if err != nil {
		return date
	}
	return day.AddDate(0, 0, days).Format(isoDay)
}

func namedDays(today string) string {
	names := []struct {
		name string
		days int
	}{{"сегодня", 0}, {"вчера", -1}, {"позавчера", -2}, {"позапозавчера", -3}, {"завтра", 1}, {"послезавтра", 2}}
	var parts []string
	for _, n := range names {
		date := shifted(today, n.days)
		parts = append(parts, fmt.Sprintf("«%s» — %s, %s", n.name, weekdayOf(date), date))
	}
	return strings.Join(parts, "; ")
}

func weekdayOf(date string) string {
	day, err := time.Parse(isoDay, date)
	if err != nil {
		return ""
	}
	return weekdaysRU[day.Weekday()]
}
