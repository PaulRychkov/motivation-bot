package logic

import "github.com/PaulRychkov/motivation-bot/internal/core/models"

type ScheduledDue struct {
	Kind      string
	LocalDate string
}

func DueScheduled(morningMin, eveningMin, localMin int, localDate string) []ScheduledDue {
	var out []ScheduledDue
	morningOpen := localMin >= morningMin && (eveningMin <= morningMin || localMin < eveningMin)
	if morningOpen {
		out = append(out, ScheduledDue{Kind: models.KindMorningPlan, LocalDate: localDate})
	}
	if localMin >= eveningMin {
		out = append(out, ScheduledDue{Kind: models.KindEveningReview, LocalDate: localDate})
	}
	return out
}

func WithoutKind(due []ScheduledDue, kind string) []ScheduledDue {
	out := make([]ScheduledDue, 0, len(due))
	for _, d := range due {
		if d.Kind != kind {
			out = append(out, d)
		}
	}
	return out
}

func DayReportMinute(profileMin *int, defaultMin int) int {
	if profileMin != nil && *profileMin >= 0 && *profileMin <= 1439 {
		return *profileMin
	}
	if defaultMin >= 0 && defaultMin <= 1439 {
		return defaultMin
	}
	return DefaultDayReportMinute
}

func DueDayReport(reportMin, localMin int, localDate string) []ScheduledDue {
	if localMin < reportMin {
		return nil
	}
	return []ScheduledDue{{Kind: models.KindDayReport, LocalDate: localDate}}
}

func DayReportStartMinute(dayStartMin, reportMin int) int {
	if dayStartMin >= 0 && dayStartMin < reportMin {
		return dayStartMin
	}
	return 0
}

func MissingScheduled(due []ScheduledDue, exists func(kind, localDate string) bool) []ScheduledDue {
	var out []ScheduledDue
	for _, d := range due {
		if !exists(d.Kind, d.LocalDate) {
			out = append(out, d)
		}
	}
	return out
}
