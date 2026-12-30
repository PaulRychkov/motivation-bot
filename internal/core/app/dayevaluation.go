package app

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const occurrenceMoved = "rescheduled"

func (a *App) addEvaluations(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, in *logic.DayReportInput) {
	midnight, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return
	}
	in.Food, in.Diet = a.dietFacts(ctx, midnight)
	in.Training = a.trainingFacts(ctx, p, midnight, in.To)
}

func (a *App) dietFacts(ctx context.Context, midnight time.Time) (*logic.FoodLine, *logic.DietFacts) {
	date := midnight.Format("2006-01-02")
	today, err := a.Tasks.Nutrition(ctx, date, date)
	if err != nil {
		a.Log.Warn("отчёт о дне: еда недоступна", zap.Error(err))
		return nil, nil
	}
	past, err := a.Tasks.Nutrition(ctx, midnight.AddDate(0, 0, -logic.DietWeekDays).Format("2006-01-02"), midnight.AddDate(0, 0, -1).Format("2006-01-02"))
	if err != nil {
		a.Log.Warn("отчёт о дне: еда за неделю недоступна", zap.Error(err))
		return foodLine(today, date), nil
	}
	return foodLine(today, date), &logic.DietFacts{Today: today, Past: past}
}

func (a *App) trainingFacts(ctx context.Context, p models.ChatProfile, midnight, to time.Time) *logic.TrainingFacts {
	loc := midnight.Location()
	start := midnight.AddDate(0, 0, -logic.TrainingWeekDays)
	from, date := start.Format("2006-01-02"), midnight.Format("2006-01-02")
	records, err := a.Tasks.Records(ctx, tasksclient.RecordWorkout, from, date)
	if err != nil {
		a.Log.Warn("отчёт о дне: записи тренировок недоступны", zap.Error(err))
		return nil
	}
	out := &logic.TrainingFacts{Days: map[string]*logic.TrainingDay{}, Planned: map[string]bool{}}
	day := func(date string) *logic.TrainingDay {
		if out.Days[date] == nil {
			out.Days[date] = &logic.TrainingDay{}
		}
		return out.Days[date]
	}
	for _, r := range records {
		day(r.Date).AddRecord(r)
	}
	if health, err := a.healthSessions(ctx, p.ChatID, start.Add(-logic.HealthLookback), to); err == nil {
		for _, s := range logic.Workouts(health, start, to) {
			day(logic.LocalDate(s.Start, loc)).AddBandWorkout(s.Exercise, s.Start.In(loc).Format("15:04"))
		}
	} else {
		a.Log.Warn("отчёт о дне: тренировки браслета недоступны", zap.Error(err))
	}
	if summary, err := a.Tasks.SportSummary(ctx); err != nil {
		a.Log.Warn("отчёт о дне: программа тренировок недоступна", zap.Error(err))
	} else if summary.Program != nil {
		out.ProgramID, out.Program = summary.Program.ID, programOf(summary)
	}
	occs, err := a.Tasks.Occurrences(ctx, from, date, "")
	if err != nil {
		a.Log.Warn("отчёт о дне: план тренировок недоступен", zap.Error(err))
		return out
	}
	out.PlanKnown = true
	for _, occ := range occs {
		if on, planned := plannedSportDay(occ); planned {
			out.Planned[on] = true
		}
	}
	return out
}

func plannedSportDay(occ map[string]any) (string, bool) {
	if status, _ := occ["status"].(string); status == occurrenceMoved {
		return "", false
	}
	on, _ := occ["date"].(string)
	byID, list := occurrencePlan([]map[string]any{occ})
	events := logic.PlanEventsFrom(byID, list, nil)
	if len(events) != 1 || !logic.SportEvent(events[0]) || on == "" {
		return "", false
	}
	return on[:min(len(on), len("2006-01-02"))], true
}
