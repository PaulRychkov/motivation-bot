package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	offlineSyncEvery = 5 * time.Minute
	offlineSyncDays  = 7
)

func offlineSyncKey(chatID int64) string { return fmt.Sprintf("offline_sync:%d", chatID) }

func (a *App) syncOffline(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time) {
	if a.Cfg.PomodoroReportKey == "" || a.PomoReport == nil || !a.offlineSyncDue(p.ChatID, now) {
		return
	}
	a.shareDayStarts(ctx, p, loc, now)
	sent := a.offlineSent(ctx, p.ChatID)
	kept := map[string]string{}
	changed, delivered := false, 0
	for back := offlineSyncDays - 1; back >= 0; back-- {
		date := logic.LocalDate(now.In(loc).AddDate(0, 0, -back), loc)
		hash, err := a.sendOfflineDay(ctx, p, loc, date, now, sent[date])
		if err != nil {
			a.Log.Warn("активность вне ноутбука не отправлена в помидор", zap.String("date", date), zap.Error(err))
			a.broke(ctx, p.ChatID, loc, models.ThreadData, kindOfflineSync, "Не отправил в помидор активность вне ноутбука", texts.DateRuISO(date)+": "+err.Error())
			hash = sent[date]
		}
		if hash != "" {
			kept[date] = hash
		}
		if hash != sent[date] {
			changed = true
			delivered++
		}
	}
	if !changed {
		return
	}
	a.decide(ctx, decision{
		ChatID: p.ChatID, Thread: models.ThreadData, Kind: kindOfflineSync, Title: "Отправил в помидор активность вне ноутбука",
		Status: models.RunDone, Tally: []tally{{Label: "дней", Count: delivered}}, Loc: loc,
	})
	value, err := json.Marshal(kept)
	if err != nil {
		return
	}
	if err := a.UpsertNote(ctx, offlineSyncKey(p.ChatID), value, nil); err != nil {
		a.Log.Warn("состояние отправки активности вне ноутбука", zap.Error(err))
	}
}

func (a *App) offlineSyncDue(chatID int64, now time.Time) bool {
	a.offlineMu.Lock()
	defer a.offlineMu.Unlock()
	if last, ok := a.offlineSyncedAt[chatID]; ok && now.Sub(last) < offlineSyncEvery {
		return false
	}
	a.offlineSyncedAt[chatID] = now
	return true
}

func (a *App) offlineSent(ctx context.Context, chatID int64) map[string]string {
	sent := map[string]string{}
	var note models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key = ?", offlineSyncKey(chatID)).First(&note).Error; err != nil {
		return sent
	}
	_ = json.Unmarshal(note.Value, &sent)
	return sent
}

func (a *App) sendOfflineDay(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time, sent string) (string, error) {
	span, err := a.daySpan(ctx, p.ChatID, loc, date, now)
	if err != nil {
		return "", err
	}
	from, to := span.From.UTC(), span.To.UTC()
	occs, err := a.Tasks.Occurrences(ctx, date, date, "")
	if err != nil {
		return "", fmt.Errorf("задачи дня: %w", err)
	}
	byID, planOccs := occurrencePlan(occs)
	day := a.eventDay(ctx, p, loc, now, date, byID, planOccs)
	if day.Incomplete {
		return "", fmt.Errorf("факты дня прочитаны не полностью")
	}
	segments := day.OfflineSegments(to)
	if segments == nil {
		segments = []logic.OfflineSegment{}
	}
	body, err := json.Marshal(segments)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(from.Format(time.RFC3339) + to.Format(time.RFC3339) + string(body)))
	hash := hex.EncodeToString(sum[:8])
	if hash == sent || (sent == "" && len(segments) == 0) {
		return sent, nil
	}
	batch := pomoclient.OfflineBatch{Source: fmt.Sprintf("bot:%d", p.ChatID), From: from, To: to, Segments: segments}
	if err := a.PomoReport.ReplaceOffline(ctx, batch); err != nil {
		return "", err
	}
	a.Log.Info("активность вне ноутбука отправлена в помидор", zap.String("date", date), zap.Int("отрезков", len(segments)))
	return hash, nil
}
