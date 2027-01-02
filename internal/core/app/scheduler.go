package app

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

func (a *App) RunScheduler(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(a.Cfg.SchedulerSec) * time.Second)
	defer ticker.Stop()
	a.schedulerTick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.schedulerTick(ctx)
		}
	}
}

func (a *App) schedulerTick(ctx context.Context) {
	var profiles []models.ChatProfile
	if err := a.DB.WithContext(ctx).Find(&profiles).Error; err != nil {
		a.Log.Error("выборка профилей", zap.Error(err))
		return
	}
	now := time.Now().UTC()
	for _, p := range profiles {
		loc, err := time.LoadLocation(p.Timezone)
		if err != nil {
			a.Log.Warn("невалидная таймзона профиля", zap.String("tz", p.Timezone), zap.Error(err))
			continue
		}
		a.requestSelfReview(ctx, p, now)
		a.resumeAwaited(ctx, p, loc, now)
		a.requestDueOrders(ctx, p, now)
		localMin := logic.LocalMinutes(now, loc)
		localDate := logic.LocalDate(now, loc)
		p = a.onDay(ctx, p, localDate)
		due := logic.DueScheduled(p.MorningPlanMin, p.EveningReviewMin, localMin, localDate)
		if a.Cfg.DayReportEnabled {
			due = logic.WithoutKind(due, models.KindEveningReview)
			due = append(due, logic.DueDayReport(a.dayReportMinute(p), localMin, localDate)...)
			if held, ok := heldDayReport(p, loc, now, a.dayReportMinute(p)); ok {
				due = append(due, held)
			}
			for _, date := range logic.MissedReportDates(a.outages(ctx), a.dayReportMinute(p), now, loc) {
				due = append(due, logic.ScheduledDue{Kind: models.KindDayReport, LocalDate: date})
			}
		}
		missing := logic.MissingScheduled(due, func(kind, ld string) bool {
			var cnt int64
			a.DB.WithContext(ctx).Model(&models.Intervention{}).
				Where("chat_profile_id = ? AND kind = ? AND local_date = ?", p.ID, kind, ld).
				Count(&cnt)
			return cnt > 0
		})
		for _, d := range missing {
			if reason := a.writeHold(ctx, p, loc, now, logic.MessageTopic(d.Kind, "", false)); reason != "" {
				a.skipped(ctx, p.ChatID, loc, models.ThreadPlan, kindSchedule, "Не отправил «"+texts.KindTitle(d.Kind)+"»: "+reason)
				continue
			}
			if d.Kind == models.KindDayReport {
				if err := a.createDayReport(ctx, p, loc, now, d.LocalDate); err != nil {
					a.Log.Error("создание отчёта о дне", zap.Error(err))
				}
				continue
			}
			reqCtx := a.scheduledContext(ctx, p, d.Kind, localDate, loc)
			if _, err := a.createIntervention(ctx, p, loc, now, createParams{
				Kind:        d.Kind,
				TriggeredBy: models.TriggerSchedule,
				Context:     reqCtx,
			}); err != nil {
				a.Log.Error("создание плановой интервенции", zap.String("kind", d.Kind), zap.Error(err))
			}
		}
	}
}

func heldDayReport(p models.ChatProfile, loc *time.Location, now time.Time, reportMin int) (logic.ScheduledDue, bool) {
	if logic.LocalMinutes(now, loc) >= reportMin {
		return logic.ScheduledDue{}, false
	}
	yesterday := logic.LocalDate(now.In(loc).AddDate(0, 0, -1), loc)
	due, err := logic.MinuteOfLocalDay(loc, yesterday, reportMin)
	if err != nil || !p.CreatedAt.Before(due) {
		return logic.ScheduledDue{}, false
	}
	return logic.ScheduledDue{Kind: models.KindDayReport, LocalDate: yesterday}, true
}

func (a *App) scheduledContext(ctx context.Context, p models.ChatProfile, kind, localDate string, loc *time.Location) map[string]any {
	hint := map[string]string{
		models.KindMorningPlan:   "утренний план дня",
		models.KindEveningReview: "вечерний итог дня",
	}[kind]
	if hint == "" {
		return map[string]any{}
	}
	reqCtx := map[string]any{"kind_hint": hint}
	snap, err := a.daySnapshot(ctx, p, loc)
	if err != nil {
		a.Log.Warn("снимок дня для плановой интервенции", zap.String("kind", kind), zap.Error(err))
	}
	if kind == models.KindEveningReview {
		snap.Tasks = logic.WithoutEvents(snap.Tasks)
	}
	reqCtx["day"] = snap
	return reqCtx
}
