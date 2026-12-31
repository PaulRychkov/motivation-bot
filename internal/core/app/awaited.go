package app

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	awaitedFor    = 72 * time.Hour
	awaitedSettle = 2 * time.Minute
)

func (a *App) resumeAwaited(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time) {
	var waiting []models.Order
	if err := a.DB.WithContext(ctx).
		Where("chat_profile_id = ? AND status = ? AND awaits <> '' AND closed_at > ?", p.ID, models.OrderAnswered, now.Add(-awaitedFor).UTC()).
		Order("created_at").Find(&waiting).Error; err != nil {
		a.Log.Warn("вопросы, которые ждут данных", zap.Error(err))
		return
	}
	for _, o := range waiting {
		if !a.awaitedCame(ctx, p.ChatID, loc, o, now) {
			continue
		}
		if a.writeHold(ctx, heedingHisRequest(p, true), loc, now, "") != "" {
			return
		}
		if err := a.DB.WithContext(ctx).Model(&models.Order{}).Where("id = ? AND status = ?", o.ID, models.OrderAnswered).
			UpdateColumns(map[string]any{"status": models.OrderOpen, "next_at": now.UTC(), "attempts": 0, "last_reason": "", "updated_at": now.UTC()}).Error; err != nil {
			a.Log.Warn("вопрос не возобновлён", zap.String("order_id", o.ID.String()), zap.Error(err))
			continue
		}
		a.Log.Info("данные дошли, возвращаюсь к вопросу", zap.String("order_id", o.ID.String()), zap.String("данные", o.Awaits))
	}
}

func (a *App) awaitedCame(ctx context.Context, chatID int64, loc *time.Location, o models.Order, now time.Time) bool {
	if a.awaitedWhole(ctx, chatID, loc, o) {
		return true
	}
	if o.Awaits != models.AwaitsBand || o.ClosedAt == nil {
		return false
	}
	var fresh []models.DeviceEvent
	if err := a.DB.WithContext(ctx).Select("created_at").
		Where("chat_id = ? AND kind IN ? AND created_at > ?", chatID, []string{logic.PhoneSleep, logic.PhoneWorkout}, o.ClosedAt.UTC()).
		Order("created_at DESC").Limit(1).Find(&fresh).Error; err != nil {
		a.Log.Warn("новые данные браслета", zap.Error(err))
		return false
	}
	return len(fresh) > 0 && now.Sub(fresh[0].CreatedAt) >= awaitedSettle
}

func (a *App) awaitedWhole(ctx context.Context, chatID int64, loc *time.Location, o models.Order) bool {
	switch o.Awaits {
	case models.AwaitsBand:
		known := a.bandKnownUntil(ctx, chatID, loc)
		return known != nil && !known.Before(o.CreatedAt)
	case models.AwaitsPhone:
		return !a.phoneCoveredUntil(ctx, chatID).Before(o.CreatedAt)
	}
	return true
}

func (a *App) stillAwaited(ctx context.Context, p models.ChatProfile, o models.Order) string {
	if o.Awaits == "" || o.Status != models.OrderAnswered {
		return o.Awaits
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil || a.awaitedWhole(ctx, p.ChatID, loc, o) {
		return ""
	}
	return o.Awaits
}
