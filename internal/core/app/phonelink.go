package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	phoneLinkDays    = 7
	phoneSilenceKept = 300
)

func phoneSilencesKey(chatID int64) string { return fmt.Sprintf("phone_silences:%d", chatID) }

func (a *App) phoneSilences(ctx context.Context, chatID int64) []logic.Silence {
	var note models.AgentNote
	var out []logic.Silence
	if a.DB.WithContext(ctx).Where("key = ?", phoneSilencesKey(chatID)).Limit(1).Find(&note).Error == nil {
		_ = json.Unmarshal(note.Value, &out)
	}
	return out
}

func (a *App) recordSilence(ctx context.Context, chatID int64, previous *logic.PhoneAppState, back time.Time) {
	silentAfter := a.phoneAppSilent()
	if previous == nil || !previous.Heartbeat.Enabled || silentAfter <= 0 || back.Sub(previous.ReceivedAt) <= silentAfter {
		return
	}
	kept := append(a.phoneSilences(ctx, chatID), logic.Silence{From: previous.ReceivedAt, To: back})
	kept = kept[max(0, len(kept)-phoneSilenceKept):]
	value, err := json.Marshal(kept)
	if err == nil {
		err = a.UpsertNote(ctx, phoneSilencesKey(chatID), value, nil)
	}
	if err != nil {
		a.Log.Warn("молчание телефона не записано", zap.Int64("chat_id", chatID), zap.Error(err))
	}
}

func (a *App) PhoneLink(ctx context.Context, chatID int64, date string) (models.PhoneLink, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.PhoneLink{}, err
	}
	loc := a.location(p)
	now := time.Now().UTC()
	since := now.In(loc).AddDate(0, 0, -phoneLinkDays)
	if date != "" {
		if since, err = time.ParseInLocation("2006-01-02", date, loc); err != nil {
			return models.PhoneLink{}, fmt.Errorf("%w: since — дата YYYY-MM-DD", models.ErrInvalid)
		}
	}
	var events []models.DeviceEvent
	err = a.DB.WithContext(ctx).Select("occurred_at", "created_at").
		Where("chat_id = ? AND occurred_at >= ? AND kind IN ?", chatID, since.Add(-24*time.Hour).UTC(),
			[]string{logic.PhoneScreenOn, logic.PhoneScreenOff, logic.PhoneUnlocked, logic.PhoneLocked, logic.PhoneAppResumed}).
		Find(&events).Error
	if err != nil {
		return models.PhoneLink{}, fmt.Errorf("события телефона: %w", err)
	}
	arrivals := make([]logic.DataArrival, 0, len(events))
	for _, e := range events {
		arrivals = append(arrivals, logic.DataArrival{OccurredAt: e.OccurredAt, CreatedAt: e.CreatedAt})
	}
	silences := append(logic.LateData(arrivals, a.phoneAppSilent()), a.phoneSilences(ctx, chatID)...)
	closed := logic.WithoutOutages(logic.MergeSilences(silences, since, now), a.outages(ctx), a.phoneAppSilent())
	return logic.PhoneLinkReport(closed, a.phoneAppState(ctx, chatID), since, now, a.phoneAppSilent(), loc), nil
}
