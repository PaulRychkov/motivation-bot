package app

import (
	"context"
	"slices"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	reasonSwitchedOff  = "этот вид сообщений выключен"
	phoneUseSeconds    = 30
	presenceSlackAhead = time.Minute
	lockLookback       = 7 * 24 * time.Hour
)

var (
	phoneTouchKinds = []string{logic.PhoneUnlocked, logic.PhoneAppResumed, logic.PhoneAppPaused}
	phoneLockKinds  = []string{logic.PhoneUnlocked, logic.PhoneLocked}
)

func (a *App) writeHold(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, topic string) string {
	switch {
	case slices.Contains(p.MessagesOff, topic):
		return reasonSwitchedOff
	case logic.Muted(p.MutedUntil, now):
		return reasonMuted
	}
	localMin := logic.LocalMinutes(now, loc)
	if reason := silenceReason(p, logic.LocalDate(now, loc), localMin); reason != "" {
		return reason
	}
	return a.presence(ctx, p.ChatID, loc, now).Night(now, localMin, topic)
}

func heedingHisRequest(p models.ChatProfile, askedFor bool) models.ChatProfile {
	if askedFor {
		p.MutedUntil = nil
	}
	return p
}

func askedByHim(stage *string) bool {
	return stage != nil && (*stage == stageResume || *stage == stageMoment)
}

func (a *App) presence(ctx context.Context, chatID int64, loc *time.Location, now time.Time) logic.Presence {
	date := logic.LocalDate(now, loc)
	midnight, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return logic.Presence{}
	}
	from, to := midnight.Add(-logic.NightGap).UTC(), now.Add(presenceSlackAhead).UTC()
	laptop := a.laptopAwake(ctx, midnight, from, to)
	signs := slices.Concat(laptop, a.phoneTouches(ctx, chatID, from, to), a.phoneUse(ctx, chatID, from, to), a.saidByUser(ctx, chatID, from, to))
	health, err := a.healthSessions(ctx, chatID, midnight.Add(-logic.HealthLookback), to)
	if err != nil {
		a.Log.Warn("сон и тренировки для проверки, не спит ли Павел", zap.Error(err))
	}
	for _, s := range health {
		if s.Kind == logic.PhoneWorkout && s.End.After(from) && !s.End.After(to) {
			signs = append(signs, logic.Awake{From: s.Start, To: s.End})
		}
	}
	out := logic.Presence{
		Tracked: len(laptop) > 0 || a.phoneTracked(ctx, chatID),
		Wake:    logic.WakeTime(midnight, midnight, logic.NightSleep(health, date, loc), signs),
	}
	for _, s := range signs {
		at := s.To
		if at.After(now) {
			at = now
		}
		if !s.From.After(to) && at.After(out.LastSign) {
			out.LastSign = at
		}
	}
	return out
}

func (a *App) phoneTracked(ctx context.Context, chatID int64) bool {
	var touches, snapshots int64
	if err := a.DB.WithContext(ctx).Model(&models.DeviceEvent{}).
		Where("chat_id = ? AND kind IN ?", chatID, phoneTouchKinds).Limit(1).Count(&touches).Error; err != nil {
		a.Log.Warn("есть ли активность телефона", zap.Error(err))
	}
	if touches > 0 {
		return true
	}
	if err := a.DB.WithContext(ctx).Model(&models.InboxEvent{}).
		Where("source = ? AND type = ?", models.SourcePhone, models.TypePhoneUsageSnapshot).Limit(1).Count(&snapshots).Error; err != nil {
		a.Log.Warn("есть ли сводки телефона", zap.Error(err))
	}
	return snapshots > 0
}

func (a *App) phoneLocks(ctx context.Context, chatID int64, from, to time.Time) logic.PhoneLocks {
	var events []models.DeviceEvent
	if err := a.DB.WithContext(ctx).Select("kind", "occurred_at").
		Where("chat_id = ? AND kind IN ? AND occurred_at > ? AND occurred_at < ?", chatID, phoneLockKinds, from.Add(-lockLookback), to).
		Order("occurred_at").Find(&events).Error; err != nil {
		a.Log.Warn("блокировки телефона недоступны", zap.Error(err))
	}
	return logic.PhoneLocksOf(events)
}

func (a *App) phoneTouches(ctx context.Context, chatID int64, from, to time.Time) []logic.Awake {
	locks := a.phoneLocks(ctx, chatID, from, to)
	var events []models.DeviceEvent
	if err := a.DB.WithContext(ctx).Select("kind", "occurred_at").
		Where("chat_id = ? AND kind IN ? AND occurred_at > ? AND occurred_at < ?", chatID, phoneTouchKinds, from, to).
		Find(&events).Error; err != nil {
		a.Log.Warn("активность телефона недоступна", zap.Error(err))
	}
	out := make([]logic.Awake, 0, len(events))
	for _, ev := range events {
		if ev.Kind == logic.PhoneUnlocked || !locks.Locked(ev.OccurredAt) {
			out = append(out, logic.Awake{From: ev.OccurredAt, To: ev.OccurredAt})
		}
	}
	return out
}

func (a *App) phoneUse(ctx context.Context, chatID int64, from, to time.Time) []logic.Awake {
	var events []models.InboxEvent
	if err := a.DB.WithContext(ctx).Select("occurred_at", "payload").
		Where("source = ? AND type = ? AND occurred_at > ? AND occurred_at < ?", models.SourcePhone, models.TypePhoneUsageSnapshot, from, to).
		Find(&events).Error; err != nil {
		a.Log.Warn("сводки телефона недоступны", zap.Error(err))
	}
	locks := a.phoneLocks(ctx, chatID, from, to)
	var out []logic.Awake
	for _, ev := range events {
		payload, ok := decodePhonePayload(ev.Payload)
		if !ok || locks.Locked(ev.OccurredAt) || (payload.ChatID != 0 && payload.ChatID != chatID) || !phoneWasUsed(payload) {
			continue
		}
		out = append(out, logic.Awake{From: ev.OccurredAt, To: ev.OccurredAt})
	}
	return out
}

func phoneWasUsed(payload phonePayload) bool {
	var seconds int64
	for _, app := range payload.Apps {
		seconds += app.ForegroundSeconds
	}
	return seconds >= phoneUseSeconds
}

func (a *App) saidByUser(ctx context.Context, chatID int64, from, to time.Time) []logic.Awake {
	var said []models.DialogMessage
	if err := a.DB.WithContext(ctx).Select("dialog_messages.created_at").
		Joins("JOIN chat_profiles ON chat_profiles.id = dialog_messages.chat_profile_id").
		Where("chat_profiles.chat_id = ? AND dialog_messages.role = ? AND dialog_messages.created_at > ? AND dialog_messages.created_at < ?", chatID, models.RoleUser, from, to).
		Find(&said).Error; err != nil {
		a.Log.Warn("сообщения Павла недоступны", zap.Error(err))
	}
	out := make([]logic.Awake, 0, len(said))
	for _, m := range said {
		out = append(out, logic.Awake{From: m.CreatedAt, To: m.CreatedAt})
	}
	return out
}
