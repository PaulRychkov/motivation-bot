package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const kindTelegramBlocked = "telegram_blocked"

func telegramBlockedKey(chatID int64) string {
	return fmt.Sprintf("%s:%d", kindTelegramBlocked, chatID)
}

func (a *App) telegramBlocked(chatID int64) bool {
	if a.DB == nil {
		return false
	}
	var count int64
	if err := a.DB.Model(&models.AgentNote{}).Where("key = ?", telegramBlockedKey(chatID)).Count(&count).Error; err != nil {
		a.Log.Warn("закрыт ли Telegram", zap.Error(err))
		return false
	}
	return count > 0
}

func (a *App) noteTelegramBlocked(ctx context.Context, chatID int64) error {
	if a.telegramBlocked(chatID) {
		return nil
	}
	value, err := json.Marshal(time.Now().UTC())
	if err != nil {
		return err
	}
	if err := a.UpsertNote(ctx, telegramBlockedKey(chatID), value, nil); err != nil {
		return fmt.Errorf("запомнить блокировку Telegram: %w", err)
	}
	a.happened(ctx, chatID, nil, models.ThreadData, kindTelegramBlocked, "Telegram закрыт для меня", "Отвечает 403: пишу только в приложение, пока ты сам не напишешь в Telegram")
	return nil
}

func (a *App) noteTelegramOpen(ctx context.Context, chatID int64) {
	res := a.DB.WithContext(ctx).Where("key = ?", telegramBlockedKey(chatID)).Delete(&models.AgentNote{})
	if res.Error != nil {
		a.Log.Warn("снять блокировку Telegram", zap.Error(res.Error))
		return
	}
	if res.RowsAffected > 0 {
		a.happened(ctx, chatID, nil, models.ThreadData, kindTelegramBlocked, "Telegram снова открыт", "Ты написал в Telegram, отправляю и туда")
	}
}
