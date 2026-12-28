package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

// recordClaim remembers what a nudge asserted: the user was idle from `from` to `to`. Everything the
// bot already knew to be busy or useful is cut off the start, so only data that arrives later (a band
// workout synced late, a late pomodoro, a start the user reports afterwards) can refute the claim.
func (a *App) recordClaim(ctx context.Context, iv *models.Intervention, reason string, from, to time.Time, day logic.EventDay) {
	if iv == nil {
		return
	}
	if end, ok := day.LastOfflineEnd(to); ok && end.After(from) {
		from = end
	}
	if useful, ok := day.LastUseful(to); ok && useful.After(from) {
		from = useful
	}
	if !to.After(from) {
		return
	}
	claim := models.NudgeClaim{InterventionID: iv.ID, Reason: reason, ClaimFrom: from.UTC(), ClaimTo: to.UTC()}
	if err := a.DB.WithContext(ctx).Create(&claim).Error; err != nil {
		a.Log.Warn("запись утверждения нуджа", zap.Error(err))
	}
}

// correctClaims checks today's nudges against what is known now and, when the facts show the user was
// busy after all, sends a correction in reply to the wrong message. Each claim is corrected once.
func (a *App) correctClaims(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, day logic.EventDay) {
	var claims []models.NudgeClaim
	err := a.DB.WithContext(ctx).
		Where("corrected_at IS NULL AND claim_to >= ?", day.Day).
		Where("intervention_id IN (?)", a.DB.Model(&models.Intervention{}).Select("id").Where("chat_profile_id = ?", p.ID)).
		Order("claim_to").Find(&claims).Error
	if err != nil {
		a.Log.Warn("утверждения нуджей недоступны", zap.Error(err))
		return
	}
	for _, c := range claims {
		text, ok := a.claimCorrection(ctx, c, loc, now, day)
		if !ok {
			continue
		}
		res := a.DB.WithContext(ctx).Model(&models.NudgeClaim{}).
			Where("id = ? AND corrected_at IS NULL", c.ID).
			Updates(map[string]any{"corrected_at": now, "correction": text})
		if res.Error != nil {
			a.Log.Warn("отметка поправки", zap.Error(res.Error))
			continue
		}
		if res.RowsAffected == 0 {
			continue
		}
		a.correctMessage(ctx, p, c, text)
		a.Log.Info("поправка к нуджу", zap.String("reason", c.Reason), zap.String("intervention", c.InterventionID.String()))
	}
}

func (a *App) correctMessage(ctx context.Context, p models.ChatProfile, c models.NudgeClaim, text string) {
	var wrong models.DialogMessage
	err := a.DB.WithContext(ctx).
		Where("chat_profile_id = ? AND intervention_id = ? AND role = ? AND deleted_at IS NULL", p.ID, c.InterventionID, models.RoleAssistant).
		Order("created_at").First(&wrong).Error
	if err == nil {
		old := wrong.Text()
		if _, err = a.EditMessage(ctx, p.ChatID, wrong.ID.String(), text); err == nil {
			a.record(ctx, p.ChatID, models.ThreadWatch, kindCorrection, "Исправил своё сообщение", models.RunDone, text,
				logStep("Было", old), logStep("Стало", text))
			return
		}
	}
	a.Log.Warn("сообщение не исправлено на месте, отправляю поправку", zap.Error(err))
	var iv models.Intervention
	var replyTo *int64
	if a.DB.WithContext(ctx).Where("id = ?", c.InterventionID).First(&iv).Error == nil {
		replyTo = iv.TelegramMessageID
	}
	if reason := a.writeHold(ctx, p, a.location(p), time.Now().UTC(), interventionTopic(iv)); reason != "" {
		a.holdBack(ctx, p, a.location(p), kindCorrection, "Не отправил поправку к своему сообщению", reason)
		return
	}
	ivID := c.InterventionID
	runID := uuid.New()
	a.sendBotMessage(ctx, p, correlationCorrection+c.ID.String(), text, replyTo, nil, &ivID, &runID)
	a.recordRun(ctx, models.AgentRun{ID: runID, ChatID: p.ChatID, Thread: models.ThreadWatch, Kind: kindCorrection, Title: "Отправил поправку к своему сообщению"},
		models.RunFinish{Status: models.RunDone, Result: text})
}

func (a *App) claimCorrection(ctx context.Context, c models.NudgeClaim, loc *time.Location, now time.Time, day logic.EventDay) (string, bool) {
	said := claimWords(c.Reason)
	if phase, ok := day.Contradiction(c.ClaimFrom, c.ClaimTo, now); ok {
		end := phase.End
		span := fmt.Sprintf("с %s до %s", phase.Start.In(loc).Format("15:04"), end.In(loc).Format("15:04"))
		if phase.Open {
			span = fmt.Sprintf("с %s", phase.Start.In(loc).Format("15:04"))
		}
		return fmt.Sprintf("Поправка: я ошибся, когда написал, что %s. По данным, которые пришли позже, %s у тебя было «%s». Извини за лишнее напоминание.", said, span, phase.Title), true
	}
	var late models.InboxEvent
	err := a.DB.WithContext(ctx).
		Where("source = ? AND occurred_at >= ? AND occurred_at <= ? AND created_at > ?", models.SourcePomodoro, c.ClaimFrom, c.ClaimTo, c.CreatedAt).
		Order("occurred_at").First(&late).Error
	if err == nil {
		return fmt.Sprintf("Поправка: я ошибся, когда написал, что %s. Данные помидора пришли позже: в %s у тебя шла работа. Извини за лишнее напоминание.", said, late.OccurredAt.In(loc).Format("15:04")), true
	}
	return "", false
}

func claimWords(reason string) string {
	switch reason {
	case "laptop_rest":
		return "ты отдыхаешь вместо работы"
	case "work_nudge":
		return "ты сидишь в телефоне вместо работы"
	default:
		return "у тебя простой"
	}
}
