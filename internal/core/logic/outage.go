package logic

import (
	"fmt"
	"slices"
	"time"
)

const (
	OutageLeast      = 15 * time.Minute
	outageTold       = 3 * time.Hour
	outageFresh      = 24 * time.Hour
	missedReportsMax = 3
)

type Outage struct {
	Silence
	Told bool `json:"told,omitempty"`
}

func (o Outage) WorthTelling(now time.Time) bool {
	return !o.Told && o.To.Sub(o.From) >= outageTold && now.Sub(o.To) < outageFresh
}

func (o Outage) Text(now time.Time, loc *time.Location, phoneKeptData bool) string {
	text := fmt.Sprintf("Бот не работал с %s до %s (%s): сервер был недоступен. Напоминания и отчёты за это время не приходили.",
		clockText(o.From, now, loc), clockText(o.To, now, loc), DurationText(int(o.To.Sub(o.From).Minutes())))
	if phoneKeptData {
		text += " Телефон ни при чём: Focus в это время собирал данные, они пришли."
	}
	return text
}

func WithoutOutages(silences []Silence, outages []Outage, least time.Duration) []Silence {
	left := slices.Clone(silences)
	for _, o := range outages {
		var next []Silence
		for _, s := range left {
			if !o.From.Before(s.To) || !o.To.After(s.From) {
				next = append(next, s)
				continue
			}
			for _, part := range []Silence{{From: s.From, To: o.From}, {From: o.To, To: s.To}} {
				if part.To.Sub(part.From) > least {
					next = append(next, part)
				}
			}
		}
		left = next
	}
	return left
}

func MissedReportDates(outages []Outage, reportMin int, now time.Time, loc *time.Location) []string {
	var out []string
	for _, o := range outages {
		if now.Sub(o.To) >= outageFresh || o.WorthTelling(now) {
			continue
		}
		for day := o.From.In(loc); LocalDate(day, loc) <= LocalDate(o.To, loc); day = day.AddDate(0, 0, 1) {
			date := LocalDate(day, loc)
			due, err := MinuteOfLocalDay(loc, date, reportMin)
			if err == nil && !due.Before(o.From) && due.Before(o.To) && !slices.Contains(out, date) {
				out = append(out, date)
			}
		}
	}
	return out[max(0, len(out)-missedReportsMax):]
}
