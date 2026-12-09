package app

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
)

const dayReportBuildTimeout = 60 * time.Second

func (a *App) dayReportMinute(p models.ChatProfile) int {
	return logic.DayReportMinute(p.DayReportMin, a.Cfg.DayReportMin)
}

func (a *App) DayReport(ctx context.Context, chatID int64, date string) (logic.DayReportView, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return logic.DayReportView{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return logic.DayReportView{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	now := time.Now().UTC()
	if date == "" {
		date = logic.LocalDate(now, loc)
	}
	report, err := a.buildDayReport(ctx, p, loc, date, now)
	if err != nil {
		return logic.DayReportView{}, err
	}
	text := logic.RenderDayReport(report)
	return logic.DayReportView{Report: report, Text: text, Message: text.Fallback()}, nil
}

func (a *App) createDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localDate string) error {
	report, err := a.buildDayReport(ctx, p, loc, localDate, now)
	if err != nil {
		return err
	}
	text := logic.RenderDayReport(report)
	iv, err := a.createIntervention(ctx, p, loc, now, createParams{
		Kind:        models.KindDayReport,
		TriggeredBy: models.TriggerSchedule,
		Body:        text.Fallback(),
		Context: map[string]any{
			"kind_hint": "итог дня с объективной оценкой продуктивности",
			"report":    dayReportContext(report, text),
		},
	})
	if err != nil {
		return err
	}
	if iv != nil {
		a.Log.Info("отчёт о дне создан",
			zap.Int64("chat_id", p.ChatID), zap.String("date", localDate), zap.Float64("score", report.Score),
			zap.Int("productive_min", report.ProductiveMinutes), zap.Int("distraction_min", report.DistractionMinutes),
			zap.Int("unknown_min", report.UnknownMinutes))
	}
	return nil
}

func (a *App) buildDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time) (logic.DayReport, error) {
	reportMin := a.dayReportMinute(p)
	from, err := logic.MinuteOfLocalDay(loc, date, logic.DayReportStartMinute(p.MorningPlanMin, reportMin))
	if err != nil {
		return logic.DayReport{}, err
	}
	to, err := logic.MinuteOfLocalDay(loc, date, reportMin)
	if err != nil {
		return logic.DayReport{}, err
	}
	if now.Before(to) {
		to = now
	}
	ctx, cancel := context.WithTimeout(ctx, dayReportBuildTimeout)
	defer cancel()

	in := logic.DayReportInput{
		Date:          date,
		Location:      loc,
		From:          from,
		To:            to,
		TargetMinutes: a.Cfg.DayReportTargetMin,
	}
	if occs, err := a.Tasks.Occurrences(ctx, date, date, ""); err == nil {
		in.Tasks = logic.BuildDayTasks(occs)
		in.TasksOK = true
	} else {
		a.Log.Warn("отчёт о дне: задачи недоступны", zap.Error(err))
	}
	if date == logic.LocalDate(now, loc) {
		in.Pomodoro = a.pomodoroSummary(ctx)
	}
	if sessions, err := a.Pomo.Sessions(ctx, from, to); err == nil {
		in.Sessions = focusSessions(sessions, now)
		in.SessionsOK = true
	} else {
		a.Log.Warn("отчёт о дне: сессии помидора недоступны", zap.Error(err))
	}
	if raw, err := a.PomoReport.ActivityReport(ctx, date, loc.String()); err == nil {
		if rep, perr := logic.ParseLaptopReport(raw, loc); perr == nil {
			in.Laptop = &rep
		} else {
			a.Log.Warn("отчёт о дне: отчёт активности ноутбука не разобран", zap.Error(perr))
		}
	} else {
		a.Log.Warn("отчёт о дне: активность ноутбука недоступна", zap.Error(err))
	}
	if timeline, err := a.phoneTimeline(ctx, p.ChatID, from, to, loc); err == nil {
		in.Phone = &timeline
	} else {
		a.Log.Warn("отчёт о дне: таймлайн телефона недоступен", zap.Error(err))
	}
	return logic.BuildDayReport(in), nil
}

func focusSessions(sessions []pomoclient.Session, now time.Time) []logic.FocusSession {
	out := make([]logic.FocusSession, 0, len(sessions))
	for _, s := range sessions {
		if fs, ok := logic.FocusSessionSpan(s.Kind, s.Title(), s.StartedAt, s.EndedAt, s.PausedTotalSeconds, s.FocusSeconds, now); ok {
			out = append(out, fs)
		}
	}
	return out
}

func dayReportContext(r logic.DayReport, t logic.DayReportText) map[string]any {
	youtube := r.YouTube
	if len(youtube) > 8 {
		youtube = youtube[:8]
	}
	return map[string]any{
		"title":         t.Title,
		"justification": t.Justification,
		"facts_text":    t.Facts,
		"insights_text": t.Insights,
		"score":         r.Score,
		"score_parts":   r.ScoreParts,
		"missing":       r.Missing(),
		"metrics": map[string]any{
			"window":                      r.From + "–" + r.To,
			"window_minutes":              r.WindowMinutes,
			"target_productive_minutes":   r.TargetMinutes,
			"productive_minutes":          r.ProductiveMinutes,
			"unplaced_productive_minutes": r.UnplacedProductive,
			"distraction_minutes":         r.DistractionMinutes,
			"sport_minutes":               r.SportMinutes,
			"neutral_minutes":             r.NeutralMinutes,
			"unknown_minutes":             r.UnknownMinutes,
			"longest_focus":               r.LongestFocus,
			"pickups":                     r.Pickups,
			"phone_screen_minutes":        r.PhoneScreenMinutes,
			"plan":                        r.Plan,
			"top_distractions":            r.TopDistractions,
			"youtube":                     youtube,
		},
	}
}
