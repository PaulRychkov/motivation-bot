package app

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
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

func dayReportLateKey(chatID int64, date string) string {
	return fmt.Sprintf("day_report_late:%d:%s", chatID, date)
}

type reportMark struct {
	key    string
	stamp  func(context.Context, models.ChatProfile, *time.Location, string, time.Time) (string, error)
	adopts bool
}

func (a *App) refreshDayReports(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time) {
	today, err := time.ParseInLocation("2006-01-02", a.dayAt(ctx, p.ChatID, loc, now, now).Date, loc)
	if err != nil {
		return
	}
	for back := 0; back <= reportRefreshDays; back++ {
		date := today.AddDate(0, 0, -back).Format("2006-01-02")
		marks := []reportMark{{key: dayReportLateKey(p.ChatID, date), stamp: a.lateDataStamp, adopts: true}}
		if back > 0 {
			marks = append(marks, reportMark{key: dayReportDataKey(p.ChatID, date), stamp: a.dayDataStamp})
		}
		a.refreshDayReport(ctx, p, loc, date, now, marks)
	}
}

func (a *App) refreshDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time, marks []reportMark) {
	sent, ok := a.sentDayReport(ctx, p, date)
	if !ok {
		return
	}
	fresh, changed := map[string]string{}, false
	for _, m := range marks {
		stamp, err := m.stamp(ctx, p, loc, date, now)
		if err != nil {
			a.Log.Warn("что нового в данных дня", zap.String("date", date), zap.Error(err))
			continue
		}
		kept := a.noteText(ctx, m.key)
		if kept == stamp {
			continue
		}
		fresh[m.key] = stamp
		changed = changed || kept != "" || !m.adopts
	}
	if changed && !a.rewriteDayReport(ctx, p, loc, date, now, sent, dayReportAfterNewData) {
		return
	}
	for key, stamp := range fresh {
		a.keepStamp(ctx, key, stamp)
	}
}

func (a *App) keepStamp(ctx context.Context, key, stamp string) {
	value, err := json.Marshal(stamp)
	if err != nil {
		return
	}
	if err := a.UpsertNote(ctx, key, value, nil); err != nil {
		a.Log.Warn("отметка данных отчёта", zap.String("key", key), zap.Error(err))
	}
}

func (a *App) lateDataStamp(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time) (string, error) {
	span, err := a.daySpan(ctx, p.ChatID, loc, date, now)
	if err != nil {
		return "", err
	}
	var health int64
	if err := a.DB.WithContext(ctx).Model(&models.DeviceEvent{}).
		Where("chat_id = ? AND kind IN ? AND occurred_at >= ? AND occurred_at < ?",
			p.ChatID, []string{logic.PhoneSleep, logic.PhoneWorkout}, span.From.Add(-reportStampMargin).UTC(), span.To.Add(reportStampMargin).UTC()).
		Count(&health).Error; err != nil {
		return "", fmt.Errorf("сон и тренировки дня: %w", err)
	}
	band := ""
	if known := a.bandKnownUntil(ctx, p.ChatID, loc); known != nil && known.Before(span.To) {
		band = known.UTC().Format(time.RFC3339)
	}
	records := fnv.New64a()
	for _, kind := range []string{tasksclient.RecordWorkout, tasksclient.RecordMeal} {
		list, err := a.Tasks.Records(ctx, kind, date, date)
		if err != nil {
			return "", fmt.Errorf("записи дня: %w", err)
		}
		slices.SortFunc(list, func(x, y tasksclient.Record) int { return strings.Compare(x.ID, y.ID) })
		for _, r := range list {
			_, _ = records.Write([]byte(r.ID))
			_, _ = records.Write(r.Data)
		}
	}
	return fmt.Sprintf("health=%d;band=%s;records=%x", health, band, records.Sum64()), nil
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
	if known := a.bandKnownUntil(ctx, p.ChatID, loc); known != nil && known.Before(span.To) {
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
	if text == logic.WithoutUpdateMark(sent.Text()) {
		return true
	}
	text = logic.MarkUpdated(text, date, now.In(loc))
	a.noteReportGaps(ctx, p, loc, when, report)
	if err := a.applyEdit(ctx, p.ChatID, &sent, text, editableInTelegram(sent, now)); err != nil {
		a.Log.Warn("отчёт о дне не дополнен", zap.String("date", date), zap.Error(err))
		a.broke(ctx, p.ChatID, loc, models.ThreadPlan, kindDayReportFix, "Не смог дополнить отчёт за "+when, err.Error())
		return false
	}
	a.recordRun(ctx, models.AgentRun{ChatID: p.ChatID, Thread: models.ThreadPlan, Kind: models.KindDayReport, Title: "Отчёт за " + when + " дополнен"},
		models.RunFinish{Status: models.RunDone, Result: reason, Data: datatypes.JSON(logic.DayReportRunData(report))})
	return true
}
