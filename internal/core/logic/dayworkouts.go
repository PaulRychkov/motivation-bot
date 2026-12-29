package logic

import (
	"slices"
	"strings"
	"time"
)

const (
	EventByTold       = "told"
	sourceToldWorkout = "с твоих слов"
)

type ToldWorkout struct {
	Title   string
	Groups  []string
	Start   *time.Time
	End     *time.Time
	Skipped bool
}

func (w ToldWorkout) Name() string {
	title := strings.TrimSpace(w.Title)
	if title != "" && !strings.EqualFold(title, "тренировка") {
		return title
	}
	if len(w.Groups) > 0 {
		return strings.Join(w.Groups, ", ")
	}
	return "тренировка"
}

func (w ToldWorkout) span() (time.Time, time.Time, bool) {
	if w.Start == nil || w.End == nil || !w.End.After(*w.Start) {
		return time.Time{}, time.Time{}, false
	}
	return *w.Start, *w.End, true
}

func (in DayReportInput) toldDone() bool {
	return slices.ContainsFunc(in.Told, func(w ToldWorkout) bool { return !w.Skipped })
}

func (in DayReportInput) toldSkipped() bool {
	return !in.toldDone() && slices.ContainsFunc(in.Told, func(w ToldWorkout) bool { return w.Skipped })
}

func TrainingSession(s HealthSession) bool {
	return s.Kind == PhoneWorkout && s.Exercise != "walking" && s.Exercise != "hiking"
}

func (in DayReportInput) dayWorkouts(loc *time.Location) []HealthSession {
	all := Workouts(in.Health, localMidnight(in.Date, in.From, loc), in.To)
	return slices.DeleteFunc(all, func(s HealthSession) bool { return !TrainingSession(s) })
}

func (in DayReportInput) trained(loc *time.Location) bool {
	return in.toldDone() || len(in.dayWorkouts(loc)) > 0
}

func (in DayReportInput) bandKnownUntil() *time.Time {
	var latest time.Time
	if in.BandKnownUntil != nil {
		latest = *in.BandKnownUntil
	}
	for _, s := range in.Health {
		if s.End.After(latest) {
			latest = s.End
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}

func (in DayReportInput) bandCoversDay() bool {
	known := in.bandKnownUntil()
	return in.HealthOK && !in.DayOpen && known != nil && !known.Before(in.To)
}

func (in DayReportInput) bandReachesReport() bool {
	known := in.bandKnownUntil()
	return in.HealthOK && known != nil && !known.Before(in.To.Add(-bandFreshWithin))
}

func overlapsAny(sessions []HealthSession, from, to time.Time) bool {
	return slices.ContainsFunc(sessions, func(s HealthSession) bool { return overlap(from, to, s.Start, s.End) > 0 })
}

func ToldFacts(told []ToldWorkout) []string {
	var out []string
	for _, w := range told {
		if w.Skipped {
			out = append(out, "Тренировка: по твоим словам, не было")
			continue
		}
		out = append(out, "Тренировка с твоих слов: "+w.Name())
	}
	return out
}
