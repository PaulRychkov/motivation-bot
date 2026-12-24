package run

import (
	"fmt"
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
	return fmt.Sprintf("«сегодня» — %s, «вчера» — %s, «завтра» — %s", today, shifted(today, -1), shifted(today, 1))
}
