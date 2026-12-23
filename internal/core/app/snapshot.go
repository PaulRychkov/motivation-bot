package app

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (a *App) DaySnapshot(ctx context.Context, chatID int64) (models.DaySnapshot, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.DaySnapshot{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return models.DaySnapshot{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	return a.daySnapshot(ctx, p, loc)
}

func (a *App) daySnapshot(ctx context.Context, p models.ChatProfile, loc *time.Location) (models.DaySnapshot, error) {
	now := time.Now().In(loc)
	localDate := a.dayAt(ctx, p.ChatID, loc, now, now.UTC()).Date
	snap := models.DaySnapshot{Date: localDate, Now: now.Format("15:04"), Tasks: []models.DayTask{}}
	occs, err := a.Tasks.Occurrences(ctx, localDate, localDate, "")
	if err != nil {
		return snap, fmt.Errorf("задачи дня: %w", err)
	}
	snap.Tasks = logic.BuildDayTasks(occs)
	snap.Pomodoro = a.pomodoroSummary(ctx)
	if logic.Muted(p.MutedUntil, now) {
		snap.MutedUntil = p.MutedUntil.In(loc).Format("15:04")
	}
	byID, planOccs := occurrencePlan(occs)
	day := a.eventDay(ctx, p, loc, now.UTC(), localDate, byID, planOccs)
	health, err := a.healthSessions(ctx, p.ChatID, day.Day.Add(-logic.HealthLookback), now.UTC())
	if err != nil {
		a.Log.Warn("сон и тренировки недоступны для снимка дня", zap.Error(err))
	}
	snap.Facts = logic.DayFacts(day, health, localDate, loc)
	status := logic.DataStatusInput{
		Date: localDate, Now: now, Location: loc,
		Phone: a.phoneAppState(ctx, p.ChatID), PhoneSilent: a.phoneAppSilent(), Health: health,
		BandLastSeen: a.lastDeviceEvent(ctx, p.ChatID, []string{logic.PhoneSleep, logic.PhoneWorkout}),
	}
	if st, err := a.laptopStatus(ctx); err == nil && st != nil {
		status.LaptopKnown, status.LaptopTracking = true, st.Tracking
	}
	if raw, err := a.PomoReport.LaptopReport(ctx, localDate, loc.String()); err == nil {
		if report, err := logic.ParseLaptopReport(raw, loc); err == nil {
			status.LaptopUntil = report.Until
		}
	}
	snap.DataStatus = logic.DataStatus(status)
	return snap, nil
}

func (a *App) pomodoroSummary(ctx context.Context) *models.PomodoroSummary {
	if a.Pomo == nil {
		return nil
	}
	slots, err := a.Pomo.DayPlan(ctx)
	if err != nil {
		a.Log.Warn("план помидоров недоступен для снимка дня", zap.Error(err))
		return nil
	}
	credit, phase := 0.0, ""
	if st, err := a.Pomo.State(ctx); err == nil && st != nil {
		credit, phase = st.CreditToday, st.Phase
	}
	return logic.SummarizePomodoroPlan(slots, credit, phase)
}
