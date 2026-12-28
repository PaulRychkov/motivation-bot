package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	reportRefreshDays     = 4
	reportStampMargin     = 12 * time.Hour
	dayReportAfterSleep   = "День закончился со сном, отчёт пересчитан и сообщение обновлено"
	dayReportAfterNewData = "Дошли новые данные за этот день, отчёт пересчитан и сообщение обновлено"
)

func dayReportDataKey(chatID int64, date string) string {
	return fmt.Sprintf("day_report_data:%d:%s", chatID, date)
}

func (a *App) refreshDayReports(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time) {
	today, err := time.ParseInLocation("2006-01-02", a.dayAt(ctx, p.ChatID, loc, now, now).Date, loc)
	if err != nil {
		return
	}
	for back := 1; back <= reportRefreshDays; back++ {
		date := today.AddDate(0, 0, -back).Format("2006-01-02")
		sent, ok := a.sentDayReport(ctx, p, date)
		if !ok {
			continue
		}
		stamp, err := a.dayDataStamp(ctx, p, loc, date, now)
		if err != nil {
			a.Log.Warn("что нового в данных дня", zap.String("date", date), zap.Error(err))
			continue
		}
		key := dayReportDataKey(p.ChatID, date)
		if a.noteText(ctx, key) == stamp {
			continue
		}
		if !a.rewriteDayReport(ctx, p, loc, date, now, sent, dayReportAfterNewData) {
			continue
		}
		value, err := json.Marshal(stamp)
		if err != nil {
			continue
		}
		if err := a.UpsertNote(ctx, key, value, nil); err != nil {
			a.Log.Warn("отметка данных отчёта", zap.String("date", date), zap.Error(err))
		}
	}
}

func (a *App) noteText(ctx context.Context, key string) string {
	var note models.AgentNote
	var out string
	if a.DB.WithContext(ctx).Where("key = ?", key).Limit(1).Find(&note).Error == nil {
		_ = json.Unmarshal(note.Value, &out)
	}
	return out
}

func (a *App) sentDayReport(ctx context.Context, p models.ChatProfile, date string) (models.DialogMessage, bool) {
	var sent []models.DialogMessage
	err := a.DB.WithContext(ctx).
		Where("deleted_at IS NULL AND intervention_id IN (?)", a.DB.Model(&models.Intervention{}).Select("id").
			Where("chat_profile_id = ? AND kind = ? AND local_date = ?", p.ID, models.KindDayReport, date)).
		Order("created_at").Limit(1).Find(&sent).Error
	if err != nil || len(sent) == 0 {
		return models.DialogMessage{}, false
	}
	return sent[0], true
}

func (a *App) dayDataStamp(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time) (string, error) {
	span, err := a.daySpan(ctx, p.ChatID, loc, date, now)
	if err != nil {
		return "", err
	}
	var parts []string
	events := a.DB.WithContext(ctx).Model(&models.DeviceEvent{}).
		Where("chat_id = ? AND occurred_at >= ? AND occurred_at < ?", p.ChatID, span.From.Add(-reportStampMargin).UTC(), span.To.Add(reportStampMargin).UTC())
	var count int64
	if err := events.Count(&count).Error; err != nil {
		return "", fmt.Errorf("события телефона дня: %w", err)
	}
	parts = append(parts, fmt.Sprintf("events=%d", count))
	if known := a.bandKnownUntil(ctx, p.ChatID); known != nil && known.Before(span.To) {
		parts = append(parts, "band="+known.UTC().Format(time.RFC3339))
	} else if known != nil {
		parts = append(parts, "band=day")
	}
	for _, w := range a.toldWorkouts(ctx, date) {
		parts = append(parts, fmt.Sprintf("told=%t:%s:%s", w.Skipped, w.Name(), strings.Join(w.Groups, ",")))
	}
	var runs []models.EventRun
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND local_date = ?", p.ChatID, date).Order("task_id").Find(&runs).Error; err != nil {
		return "", fmt.Errorf("отметки событий дня: %w", err)
	}
	for _, r := range runs {
		parts = append(parts, fmt.Sprintf("run=%s:%t:%d", r.TaskID, r.Cancelled, r.StartedAt.Unix()))
	}
	return strings.Join(parts, ";"), nil
}

func (a *App) rewriteDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time, sent models.DialogMessage, reason string) bool {
	when := texts.DateRuISO(date)
	report, err := a.buildDayReport(ctx, p, loc, date, now)
	if err != nil {
		a.Log.Warn("пересчёт отчёта о дне", zap.String("date", date), zap.Error(err))
		a.broke(ctx, p.ChatID, loc, models.ThreadPlan, kindDayReportFix, "Не смог пересчитать отчёт за "+when, err.Error())
		return false
	}
	text := logic.RenderDayReport(report)
	if text == sent.Text() {
		return true
	}
	a.noteReportGaps(ctx, p, loc, when, report)
	if err := a.applyEdit(ctx, p.ChatID, &sent, text, sent.TelegramMessageID != nil && now.Sub(sent.CreatedAt) <= editableFor); err != nil {
		a.Log.Warn("отчёт о дне не дополнен", zap.String("date", date), zap.Error(err))
		a.broke(ctx, p.ChatID, loc, models.ThreadPlan, kindDayReportFix, "Не смог дополнить отчёт за "+when, err.Error())
		return false
	}
	a.recordRun(ctx, models.AgentRun{ChatID: p.ChatID, Thread: models.ThreadPlan, Kind: models.KindDayReport, Title: "Отчёт за " + when + " дополнен"},
		models.RunFinish{Status: models.RunDone, Result: reason, Data: datatypes.JSON(logic.DayReportRunData(report))})
	return true
}
