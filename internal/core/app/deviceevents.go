package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/cloudevents"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const deviceEventsInsertBatch = 200

type phoneCoverage struct {
	DeviceID string    `json:"device_id"`
	To       time.Time `json:"to"`
}

func (a *App) storeActivityEvents(ctx context.Context, env cloudevents.Envelope) (models.IngestResult, error) {
	batch, err := logic.ParseActivityBatch(env.Data, env.Source, env.Subject)
	if err != nil {
		return models.IngestResult{}, err
	}
	result := models.IngestResult{Status: models.IngestStored, Received: batch.Received, Skipped: batch.Skipped}
	if len(batch.Events) > 0 {
		res := a.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
			CreateInBatches(&batch.Events, deviceEventsInsertBatch)
		if res.Error != nil {
			return models.IngestResult{}, fmt.Errorf("%w: сохранение событий телефона: %v", models.ErrUnavailable, res.Error)
		}
		result.Stored = int(res.RowsAffected)
	}
	result.Duplicates = len(batch.Events) - result.Stored
	a.notePhoneCoverage(ctx, batch)
	a.Log.Info("события телефона сохранены",
		zap.Int64("chat_id", batch.ChatID), zap.String("device_id", batch.DeviceID),
		zap.Int("received", result.Received), zap.Int("stored", result.Stored),
		zap.Int("duplicates", result.Duplicates), zap.Int("skipped", result.Skipped))
	return result, nil
}

func phoneCoverageKey(chatID int64) string {
	return fmt.Sprintf("phone_coverage:%d", chatID)
}

func (a *App) notePhoneCoverage(ctx context.Context, batch logic.ActivityBatch) {
	covered := batch.CoveredUntil
	if covered.IsZero() {
		return
	}
	if now := time.Now().UTC(); covered.After(now) {
		covered = now
	}
	if current := a.phoneCoveredUntil(ctx, batch.ChatID); !covered.After(current) {
		return
	}
	value, err := json.Marshal(phoneCoverage{DeviceID: batch.DeviceID, To: covered})
	if err != nil {
		return
	}
	if err := a.UpsertNote(ctx, phoneCoverageKey(batch.ChatID), value, nil); err != nil {
		a.Log.Warn("не удалось сохранить покрытие данных телефона", zap.Error(err))
	}
}

func (a *App) phoneCoveredUntil(ctx context.Context, chatID int64) time.Time {
	var note models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key = ?", phoneCoverageKey(chatID)).First(&note).Error; err != nil {
		return time.Time{}
	}
	var cov phoneCoverage
	if json.Unmarshal(note.Value, &cov) != nil {
		return time.Time{}
	}
	return cov.To
}

func (a *App) PhoneTimeline(ctx context.Context, chatID int64, date string) (logic.PhoneTimeline, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return logic.PhoneTimeline{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return logic.PhoneTimeline{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	now := time.Now().UTC()
	if date == "" {
		date = logic.LocalDate(now, loc)
	}
	from, end, err := logic.LocalDayBoundsUTC(loc, date)
	if err != nil {
		return logic.PhoneTimeline{}, err
	}
	to := end
	if now.Before(to) {
		to = now
	}
	timeline, err := a.phoneTimeline(ctx, chatID, from, to, loc)
	if err != nil {
		return logic.PhoneTimeline{}, err
	}
	timeline.Date = date
	timeline.Timezone = p.Timezone
	return timeline, nil
}

func (a *App) phoneTimeline(ctx context.Context, chatID int64, from, to time.Time, loc *time.Location) (logic.PhoneTimeline, error) {
	var events []models.DeviceEvent
	if err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND occurred_at >= ? AND occurred_at < ?",
			chatID, from.Add(-logic.PhoneTimelineMargin).UTC(), to.Add(logic.PhoneTimelineMargin).UTC()).
		Order("occurred_at").
		Find(&events).Error; err != nil {
		return logic.PhoneTimeline{}, fmt.Errorf("выборка событий телефона: %w", err)
	}
	opts := logic.TimelineOptions{
		OpenCap:      time.Duration(a.Cfg.PhoneOpenIntervalMin) * time.Minute,
		CoveredUntil: a.phoneCoveredUntil(ctx, chatID),
		Location:     loc,
	}
	return logic.BuildPhoneTimeline(events, from, to, opts), nil
}
