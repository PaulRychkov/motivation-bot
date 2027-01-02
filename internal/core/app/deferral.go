package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const deferrableFor = 3 * time.Hour

func (a *App) deferOnReply(tx *gorm.DB, p models.ChatProfile, content *string) error {
	if content == nil {
		return nil
	}
	deferral, ok := logic.ParseDeferral(*content)
	if !ok {
		deferral, ok = logic.ParsePutOff(*content)
	}
	if !ok {
		return nil
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().UTC()
	resume := resumeAt(now, loc, deferral)
	var iv models.Intervention
	err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("chat_profile_id = ? AND kind = ?", p.ID, models.KindDeadlineReminder).
		Where("task_external_id IS NOT NULL AND target_date IS NOT NULL").
		Where("sent_at > ?", now.Add(-deferrableFor)).
		Order("sent_at DESC").First(&iv).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("load reminder to defer: %w", err)
	}
	remindedAt := iv.SentAt
	asked, ok, err := openEventQuestion(tx, p.ChatID, now)
	if err != nil {
		return err
	}
	if ok && asked.AskedAt.After(remindedAt) {
		return a.deferQuestion(tx, p, asked, resume, now)
	}
	if remindedAt.IsZero() {
		return nil
	}
	updates := map[string]any{
		"snooze_until": resume,
		"outcome":      models.OutcomeRescheduled,
		"outcome_at":   now,
		"updated_at":   now,
	}
	if err := tx.Model(&models.Intervention{}).Where("id = ?", iv.ID).Updates(updates).Error; err != nil {
		return fmt.Errorf("defer reminder: %w", err)
	}
	a.Log.Info("напоминание отложено по ответу пользователя", zap.Time("resume_at", resume))
	return nil
}

func openEventQuestion(tx *gorm.DB, chatID int64, now time.Time) (models.BotQuestion, bool, error) {
	var q models.BotQuestion
	err := tx.Where("chat_id = ? AND kind = ? AND asked_at > ? AND (answer IS NULL OR answer = ?)",
		chatID, models.QuestionEventStart, now.Add(-deferrableFor), models.AnswerNo).
		Order("asked_at DESC").First(&q).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return q, false, nil
	}
	if err != nil {
		return q, false, fmt.Errorf("load question to defer: %w", err)
	}
	return q, true, nil
}

func (a *App) deferQuestion(tx *gorm.DB, p models.ChatProfile, q models.BotQuestion, resume, now time.Time) error {
	if err := tx.Model(&models.BotQuestion{}).Where("id = ? AND answer IS NULL", q.ID).
		Updates(map[string]any{"answer": models.AnswerNo, "answered_at": now}).Error; err != nil {
		return fmt.Errorf("defer question: %w", err)
	}
	snooze := models.Snooze{TaskID: q.TaskID, Until: resume}
	if err := upsertNote(tx, snoozeKey(p.ChatID, q.LocalDate, q.TaskID), snooze, nil); err != nil {
		return fmt.Errorf("defer question: %w", err)
	}
	a.Log.Info("вопрос о старте отложен по ответу пользователя", zap.Time("resume_at", resume))
	return nil
}

func snoozePrefix(chatID int64, localDate string) string {
	return fmt.Sprintf("snooze:%d:%s:", chatID, localDate)
}

func snoozeKey(chatID int64, localDate, taskID string) string {
	return snoozePrefix(chatID, localDate) + taskID
}

func (a *App) snoozes(ctx context.Context, chatID int64, localDate string) ([]models.Snooze, error) {
	var notes []models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key LIKE ?", snoozePrefix(chatID, localDate)+"%").Order("key").Find(&notes).Error; err != nil {
		return nil, fmt.Errorf("отложенные напоминания: %w", err)
	}
	out := make([]models.Snooze, 0, len(notes))
	for _, n := range notes {
		var s models.Snooze
		if json.Unmarshal(n.Value, &s) == nil {
			out = append(out, s)
		}
	}
	return out, nil
}

func (a *App) snoozed(ctx context.Context, chatID int64, localDate, taskID string) (models.Snooze, bool) {
	list, err := a.snoozes(ctx, chatID, localDate)
	if err != nil {
		a.Log.Warn("отсрочка напоминаний", zap.Error(err))
		return models.Snooze{}, false
	}
	for _, s := range list {
		if s.TaskID == taskID {
			return s, true
		}
	}
	return models.Snooze{}, false
}

const remindByTask = "напомнить о работе без времени или в другой день — tasks_create_task с её названием и start_time"

func (a *App) Snooze(ctx context.Context, chatID int64, in models.SnoozeRequest) (models.Snooze, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.Snooze{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return models.Snooze{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	now := time.Now().UTC()
	if !in.Until.After(now) {
		return models.Snooze{}, fmt.Errorf("%w: время уже прошло", models.ErrInvalid)
	}
	localDate := logic.LocalDate(now, loc)
	if logic.LocalDate(in.Until, loc) != localDate {
		return models.Snooze{}, fmt.Errorf("%w: отложить можно только до конца сегодняшнего дня; %s", models.ErrInvalid, remindByTask)
	}
	_, event, err := a.reportedEvent(ctx, p, loc, now, localDate, models.EventStartRequest{TaskID: in.TaskID, Title: in.Event})
	if errors.Is(err, models.ErrInvalid) {
		return models.Snooze{}, fmt.Errorf("%w. Откладывается только дело со временем на сегодня; %s", err, remindByTask)
	}
	if err != nil {
		return models.Snooze{}, err
	}
	snooze := models.Snooze{TaskID: event.TaskID, Title: event.Title, Until: in.Until.UTC(), Asked: true}
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.BotQuestion{}).
			Where("chat_id = ? AND task_id = ? AND local_date = ? AND answer IS NULL", chatID, event.TaskID, localDate).
			Updates(map[string]any{"answer": models.AnswerNo, "answered_at": now}).Error; err != nil {
			return fmt.Errorf("отложить вопрос: %w", err)
		}
		return upsertNote(tx, snoozeKey(chatID, localDate, event.TaskID), snooze, nil)
	})
	return snooze, err
}

func resumeAt(now time.Time, loc *time.Location, d logic.Deferral) time.Time {
	local := now.In(loc)
	target := d.ResumeAt(local.Hour()*60 + local.Minute())
	day := local
	if target >= 24*60 {
		target -= 24 * 60
		day = day.AddDate(0, 0, 1)
	}
	resume := time.Date(day.Year(), day.Month(), day.Day(), target/60, target%60, 0, 0, loc)
	if !resume.After(local) {
		resume = resume.AddDate(0, 0, 1)
	}
	return resume.UTC()
}

func (a *App) taskSnoozed(ctx context.Context, p models.ChatProfile, taskID, localDate string, now time.Time) (snoozed bool, released bool) {
	put, found := a.snoozed(ctx, p.ChatID, localDate, taskID)
	var iv models.Intervention
	err := a.DB.WithContext(ctx).
		Where("chat_profile_id = ? AND task_external_id = ? AND target_date = ? AND snooze_until IS NOT NULL",
			p.ID, taskID, localDate).
		Order("snooze_until DESC").First(&iv).Error
	if err == nil && iv.SnoozeUntil != nil && iv.SnoozeUntil.After(put.Until) {
		put, found = models.Snooze{Until: *iv.SnoozeUntil}, true
	}
	if !found {
		return false, false
	}
	if now.Before(put.Until) || (!put.Asked && logic.Muted(p.MutedUntil, now)) {
		return true, false
	}
	a.releaseSnooze(ctx, p, taskID, localDate, now)
	return false, true
}

func (a *App) releaseSnooze(ctx context.Context, p models.ChatProfile, taskID, localDate string, now time.Time) {
	if err := a.DB.WithContext(ctx).Model(&models.Intervention{}).
		Where("chat_profile_id = ? AND task_external_id = ? AND target_date = ? AND snooze_until IS NOT NULL",
			p.ID, taskID, localDate).
		Updates(map[string]any{"snooze_until": nil, "updated_at": now}).Error; err != nil {
		a.Log.Warn("снятие отсрочки", zap.Error(err))
	}
	if err := a.DB.WithContext(ctx).Where("key = ?", snoozeKey(p.ChatID, localDate, taskID)).Delete(&models.AgentNote{}).Error; err != nil {
		a.Log.Warn("снятие отсрочки", zap.Error(err))
	}
}
