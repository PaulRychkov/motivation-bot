package app

import (
	"context"
	"fmt"
	"math"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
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
	today := a.dayAt(ctx, p.ChatID, loc, now, now.UTC())
	localDate := today.Date
	snap := models.DaySnapshot{Date: localDate, StartedAt: today.From.UTC(), Now: now.Format("15:04"), Tasks: []models.DayTask{}}
	occs, err := a.Tasks.Occurrences(ctx, localDate, localDate, "")
	if err != nil {
		return snap, fmt.Errorf("задачи дня: %w", err)
	}
	snap.Tasks = logic.BuildDayTasks(occs)
	pomo, pomoErr := a.pomodoroSummary(ctx, today.From, now)
	if pomoErr != nil {
		a.Log.Warn("помидоры видны не полностью для снимка дня", zap.Error(pomoErr))
	}
	if pomo != nil {
		pomo.Planned = plannedSlots(a.dayPlan(ctx, p.ChatID, localDate, pomo), snap.Tasks, true)
	}
	snap.Pomodoro = pomo
	if logic.Muted(p.MutedUntil, now) {
		snap.MutedUntil = p.MutedUntil.In(loc).Format("15:04")
	}
	byID, planOccs := occurrencePlan(occs)
	day := a.eventDay(ctx, p, loc, now.UTC(), localDate, byID, planOccs)
	covered := a.phoneCoveredUntil(ctx, p.ChatID)
	if wake := a.presence(ctx, p.ChatID, loc, now.UTC()).Wake; !covered.Before(wake.At) {
		day.Wake = wake
	}
	health, err := a.healthSessions(ctx, p.ChatID, day.Day.Add(-logic.HealthLookback), now.UTC())
	if err != nil {
		a.Log.Warn("сон и тренировки недоступны для снимка дня", zap.Error(err))
	}
	day.AsOf, day.BandUntil = now, a.bandKnownUntil(ctx, p.ChatID, loc)
	snap.Facts = append(logic.DayFacts(day, health, localDate, loc), logic.ToldFacts(a.toldWorkouts(ctx, localDate))...)
	snap.Facts = append(snap.Facts, a.nextStartAsks(ctx, p, loc, now.UTC(), localDate, day, occs)...)
	nights, err := a.healthSessions(ctx, p.ChatID, day.Day.Add(-logic.NightsForUsual-logic.HealthLookback), now.UTC())
	if err != nil {
		a.Log.Warn("прошлые ночи недоступны для снимка дня", zap.Error(err))
	}
	status := logic.DataStatusInput{
		Date: localDate, Now: now, Location: loc,
		Phone: a.phoneAppState(ctx, p.ChatID), PhoneSilent: a.phoneAppSilent(), Health: health, Nights: nights,
		BandLastSeen:   a.lastDeviceEvent(ctx, p.ChatID, []string{logic.PhoneSleep, logic.PhoneWorkout}),
		BandKnownUntil: day.BandUntil,
	}
	if !covered.IsZero() {
		status.PhoneUntil = &covered
	}
	if st, err := a.laptopStatus(ctx); err == nil && st != nil {
		status.LaptopKnown, status.LaptopTracking = true, st.Tracking
	}
	if raw, err := a.PomoReport.LaptopReport(ctx, localDate, loc.String()); err == nil {
		if report, err := logic.ParseLaptopReport(raw, loc); err == nil {
			status.LaptopUntil = report.Until
		}
	}
	snap.DataStatus, snap.BandUntil, snap.PhoneUntil = logic.DataStatus(status), status.BandKnownUntil, status.PhoneUntil
	return snap, nil
}

func (a *App) pomodoroSummary(ctx context.Context, from, now time.Time) (*models.PomodoroSummary, error) {
	if a.Pomo == nil {
		return nil, nil
	}
	slots, planErr := a.Pomo.DayPlan(ctx)
	credit, phase, planned := 0.0, "", 0
	if st, err := a.Pomo.State(ctx); err == nil {
		credit, phase, planned = st.CreditToday, st.Phase, st.DayTotal
	} else if credit, err = a.creditedPomodoros(ctx, from, now); err != nil {
		return nil, fmt.Errorf("счёт помидоров за день: %w", err)
	}
	s := logic.SummarizePomodoroPlan(slots, credit, phase)
	s.Planned = planned
	if planErr != nil {
		s.PlanLost = true
		return s, fmt.Errorf("план помидоров: %w", planErr)
	}
	return s, nil
}

func (a *App) creditedPomodoros(ctx context.Context, from, to time.Time) (float64, error) {
	sessions, err := a.sessions(ctx, from, to)
	if err != nil {
		return 0, err
	}
	return creditOf(sessions), nil
}

func creditOf(sessions []pomoclient.Session) float64 {
	sum := 0.0
	for _, s := range sessions {
		sum += s.Credit()
	}
	return math.Round(sum*100) / 100
}
