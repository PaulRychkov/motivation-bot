package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/datatypes"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	dayStartFresh   = time.Minute
	activeDayStarts = 5 * time.Hour
	dayStartsShared = 7
)

type dayStart struct {
	at     time.Time
	source string
	until  time.Time
}

func (a *App) dayStart(ctx context.Context, chatID int64, midnight, now time.Time) (time.Time, string) {
	if now.Before(midnight) {
		return midnight, logic.DayStartMidnight
	}
	key := fmt.Sprintf("%d:%s", chatID, midnight.Format(time.RFC3339))
	a.daysMu.Lock()
	kept, ok := a.dayStarts[key]
	a.daysMu.Unlock()
	if ok && now.Before(kept.until) {
		return kept.at, kept.source
	}
	at, source := a.readDayStart(ctx, chatID, midnight, now)
	a.daysMu.Lock()
	a.dayStarts[key] = dayStart{at: at, source: source, until: now.Add(dayStartFresh)}
	a.daysMu.Unlock()
	return at, source
}

func (a *App) readDayStart(ctx context.Context, chatID int64, midnight, now time.Time) (time.Time, string) {
	sleeps, err := a.healthSessions(ctx, chatID, midnight.Add(-logic.HealthLookback), midnight.Add(logic.LatestDayStart))
	if err != nil {
		a.Log.Warn("сон для границы дня недоступен", zap.Error(err))
		return midnight, logic.DayStartMidnight
	}
	at, source := logic.StartOfDay(midnight, now, sleeps, a.awake(ctx, chatID, midnight), activeDayStarts)
	if source == logic.DayStartSleep {
		return at, source
	}
	var kept []models.DayStart
	if err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND date = ? AND source = ?", chatID, midnight.Format("2006-01-02"), logic.DayStartSleep).
		Limit(1).Find(&kept).Error; err == nil && len(kept) > 0 {
		return kept[0].StartsAt.In(midnight.Location()), logic.DayStartSleep
	}
	return at, source
}

func (a *App) awake(ctx context.Context, chatID int64, midnight time.Time) []logic.Awake {
	var events []models.DeviceEvent
	if err := a.DB.WithContext(ctx).Select("occurred_at").
		Where("chat_id = ? AND kind IN ? AND occurred_at > ? AND occurred_at < ?", chatID,
			[]string{logic.PhoneUnlocked, logic.PhoneAppResumed, logic.PhoneAppPaused},
			midnight.Add(-logic.NightGap).UTC(), midnight.Add(logic.LatestDayStart).UTC()).
		Order("occurred_at").Find(&events).Error; err != nil {
		a.Log.Warn("активность телефона для границы дня недоступна", zap.Error(err))
		return nil
	}
	out := make([]logic.Awake, 0, len(events))
	for _, ev := range events {
		out = append(out, logic.Awake{From: ev.OccurredAt, To: ev.OccurredAt})
	}
	return out
}

func (a *App) daySpan(ctx context.Context, chatID int64, loc *time.Location, date string, now time.Time) (logic.DaySpan, error) {
	midnight, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return logic.DaySpan{}, fmt.Errorf("%w: дата %q", models.ErrInvalid, date)
	}
	from, _ := a.dayStart(ctx, chatID, midnight, now)
	to, _ := a.dayStart(ctx, chatID, midnight.AddDate(0, 0, 1), now)
	return logic.DaySpan{Date: date, From: from, To: to}, nil
}

func (a *App) dayAt(ctx context.Context, chatID int64, loc *time.Location, at, now time.Time) logic.DaySpan {
	date := logic.LocalDate(at, loc)
	span, err := a.daySpan(ctx, chatID, loc, date, now)
	if err != nil || !at.Before(span.From) {
		return span
	}
	midnight, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return span
	}
	previous, err := a.daySpan(ctx, chatID, loc, logic.LocalDate(midnight.AddDate(0, 0, -1), loc), now)
	if err != nil {
		return span
	}
	return previous
}

func (a *App) shareDayStarts(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time) {
	var kept []models.DayStart
	if err := a.DB.WithContext(ctx).Where("chat_id = ?", p.ChatID).Order("date DESC").Limit(dayStartsShared + 1).Find(&kept).Error; err != nil {
		a.Log.Warn("границы дней недоступны", zap.Error(err))
		return
	}
	known := map[string]models.DayStart{}
	for _, d := range kept {
		known[d.Date] = d
	}
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	var fresh []models.DayStart
	for back := dayStartsShared - 1; back >= 0; back-- {
		midnight := today.AddDate(0, 0, -back)
		at, source := a.dayStart(ctx, p.ChatID, midnight, now)
		if source != logic.DayStartSleep {
			continue
		}
		date := midnight.Format("2006-01-02")
		if prev, ok := known[date]; ok && prev.StartsAt.Equal(at) {
			continue
		}
		fresh = append(fresh, models.DayStart{ChatID: p.ChatID, Date: date, StartsAt: at.UTC(), Source: source, UpdatedAt: now})
	}
	if len(fresh) == 0 {
		return
	}
	if err := a.PomoReport.SaveDayStarts(ctx, fresh); err != nil {
		a.Log.Warn("границы дней не отправлены в помидор", zap.Error(err))
		return
	}
	if err := a.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}, {Name: "date"}},
		DoUpdates: clause.AssignmentColumns([]string{"starts_at", "source", "updated_at"}),
	}).Create(&fresh).Error; err != nil {
		a.Log.Warn("границы дней не сохранены", zap.Error(err))
		return
	}
	for _, d := range fresh {
		a.recordOnChange(ctx, p.ChatID, models.ThreadData, kindDayStart+":"+d.Date, "Граница дня "+texts.DateRuISO(d.Date), models.RunDone,
			fmt.Sprintf("Сутки %s начались в %s, с началом сна; всё раньше относится к предыдущему дню", texts.DateRuISO(d.Date), d.StartsAt.In(loc).Format("15:04")))
		a.completeDayReport(ctx, p, loc, d.Date, now)
	}
}

func (a *App) completeDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, nextDate string, now time.Time) {
	next, err := time.ParseInLocation("2006-01-02", nextDate, loc)
	if err != nil {
		return
	}
	date := next.AddDate(0, 0, -1).Format("2006-01-02")
	var sent []models.DialogMessage
	if err := a.DB.WithContext(ctx).
		Where("deleted_at IS NULL AND intervention_id IN (?)", a.DB.Model(&models.Intervention{}).Select("id").
			Where("chat_profile_id = ? AND kind = ? AND local_date = ?", p.ID, models.KindDayReport, date)).
		Limit(1).Find(&sent).Error; err != nil || len(sent) == 0 || now.Sub(sent[0].CreatedAt) > editableFor {
		return
	}
	when := texts.DateRuISO(date)
	report, err := a.buildDayReport(ctx, p, loc, date, now)
	if err != nil {
		a.Log.Warn("отчёт о дне после сна", zap.String("date", date), zap.Error(err))
		a.broke(ctx, p.ChatID, loc, models.ThreadPlan, kindDayReportFix, "Не смог пересчитать отчёт за "+when, err.Error())
		return
	}
	a.noteReportGaps(ctx, p, loc, when, report)
	text := logic.RenderDayReport(report)
	if _, err := a.EditMessage(ctx, p.ChatID, sent[0].ID.String(), text); err != nil {
		a.Log.Warn("отчёт о дне не дополнен", zap.String("date", date), zap.Error(err))
		a.broke(ctx, p.ChatID, loc, models.ThreadPlan, kindDayReportFix, "Не смог дополнить отчёт за "+when, err.Error())
		return
	}
	a.recordRun(ctx, models.AgentRun{ChatID: p.ChatID, Thread: models.ThreadPlan, Kind: models.KindDayReport, Title: "Отчёт за " + when + " дополнен"},
		models.RunFinish{
			Status: models.RunDone, Result: "День закончился со сном, отчёт пересчитан и сообщение обновлено",
			Data: datatypes.JSON(logic.DayReportRunData(report)),
		})
}

func (a *App) noteReportGaps(ctx context.Context, p models.ChatProfile, loc *time.Location, when string, report logic.DayReport) {
	missing := report.Missing()
	if len(missing) == 0 {
		return
	}
	lines := make([]string, 0, len(missing))
	for _, s := range missing {
		line := s.Name
		if s.Note != "" {
			line += ": " + s.Note
		}
		lines = append(lines, line)
	}
	a.broke(ctx, p.ChatID, loc, models.ThreadData, kindReportGaps, "Отчёт за "+when+" собран без части данных", strings.Join(lines, "\n"))
}
