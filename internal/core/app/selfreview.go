package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const (
	selfReviewSpan = 12 * time.Hour
	selfReviewBack = 6 * time.Hour
)

func (a *App) requestSelfReview(ctx context.Context, p models.ChatProfile, now time.Time) {
	every := time.Duration(a.Cfg.SelfReviewMin) * time.Minute
	if every <= 0 || a.Prod == nil {
		return
	}
	last, finished, err := a.lastSelfReview(ctx, p.ChatID)
	if err != nil {
		a.Log.Warn("прошлая проверка сообщений", zap.Error(err))
		return
	}
	if now.Sub(last) < every {
		return
	}
	since, worth := a.worthReviewing(ctx, p, finished, now)
	if !worth {
		return
	}
	b, err := json.Marshal(contracts.AgentRequest{
		CorrelationID: "review-" + uuid.NewString(), Kind: models.KindSelfReview, Context: map[string]any{"chat_id": p.ChatID, "since": since},
	})
	if err != nil {
		return
	}
	if err := a.Prod.Send(kafkax.TopicAgentRequests, fmt.Sprint(p.ChatID), b); err != nil {
		a.Log.Warn("проверка сообщений не запрошена", zap.Error(err))
		return
	}
	a.traceMu.Lock()
	a.reviewAsked[p.ChatID] = now
	a.traceMu.Unlock()
}

func (a *App) lastSelfReview(ctx context.Context, chatID int64) (last, finished time.Time, err error) {
	a.traceMu.Lock()
	last = a.reviewAsked[chatID]
	a.traceMu.Unlock()
	newest := func(q *gorm.DB) (time.Time, error) {
		var run models.AgentRun
		err := q.Select("started_at").Where("chat_id = ? AND kind = ?", chatID, models.KindSelfReview).Order("started_at DESC").Limit(1).Find(&run).Error
		return run.StartedAt, err
	}
	db := a.DB.WithContext(ctx)
	started, err := newest(db)
	if err != nil {
		return last, finished, err
	}
	if started.After(last) {
		last = started
	}
	finished, err = newest(db.Where("status IN ?", []string{models.RunDone, models.RunSkipped}))
	return last, finished, err
}

func (a *App) worthReviewing(ctx context.Context, p models.ChatProfile, last, now time.Time) (time.Time, bool) {
	count := func(model any, query string, args ...any) int64 {
		var n int64
		if err := a.DB.WithContext(ctx).Model(model).Where(query, args...).Count(&n).Error; err != nil {
			a.Log.Warn("новое для проверки сообщений", zap.Error(err))
		}
		return n
	}
	written := func(since time.Time) int64 {
		return count(&models.DialogMessage{}, "chat_profile_id = ? AND role = ? AND content IS NOT NULL AND deleted_at IS NULL AND created_at > ?",
			p.ID, models.RoleAssistant, since.UTC())
	}
	if written(now.Add(-selfReviewSpan)) == 0 {
		return now, false
	}
	since := now.Add(-selfReviewSpan)
	if last.After(since) {
		since = last
	}
	newFacts := count(&models.DeviceEvent{}, "chat_id = ? AND kind IN ? AND created_at > ?", p.ChatID, []string{logic.PhoneSleep, logic.PhoneWorkout}, since.UTC()) > 0 ||
		count(&models.EventRun{}, "chat_id = ? AND updated_at > ?", p.ChatID, since.UTC()) > 0
	if earlier := now.Add(-selfReviewBack); newFacts && earlier.Before(since) {
		return earlier.UTC(), written(earlier) > 0
	}
	return since.UTC(), written(since) > 0
}
