package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	aliveKey         = "core_alive"
	outagesKey       = "core_outages"
	outagesKept      = 50
	outageWaitsPhone = 40 * time.Minute
)

func (a *App) loadNote(ctx context.Context, key string, out any) bool {
	var note models.AgentNote
	found := a.DB.WithContext(ctx).Where("key = ?", key).Limit(1).Find(&note)
	return found.Error == nil && found.RowsAffected > 0 && json.Unmarshal(note.Value, out) == nil
}

func (a *App) outages(ctx context.Context) []logic.Outage {
	var out []logic.Outage
	a.loadNote(ctx, outagesKey, &out)
	return out
}

func (a *App) servedSince(ctx context.Context) time.Time {
	known := a.outages(ctx)
	if len(known) == 0 {
		return time.Time{}
	}
	return known[len(known)-1].To
}

func (a *App) markAlive(ctx context.Context, now time.Time) {
	var last time.Time
	if a.loadNote(ctx, aliveKey, &last) && now.Sub(last) > logic.OutageLeast {
		kept := append(a.outages(ctx), logic.Outage{Silence: logic.Silence{From: last, To: now}})
		if err := upsertNote(a.DB.WithContext(ctx), outagesKey, kept[max(0, len(kept)-outagesKept):], nil); err != nil {
			a.Log.Warn("простой бота не записан", zap.Error(err))
			return
		}
		a.Log.Warn("бот не работал", zap.Time("с", last), zap.Time("до", now))
	}
	if err := upsertNote(a.DB.WithContext(ctx), aliveKey, now, nil); err != nil {
		a.Log.Warn("отметка о работе не записана", zap.Error(err))
	}
}

func (a *App) tellOutage(ctx context.Context, profiles []models.ChatProfile, now time.Time) {
	known := a.outages(ctx)
	if len(known) == 0 || !known[len(known)-1].WorthTelling(now) {
		return
	}
	last := &known[len(known)-1]
	for _, p := range profiles {
		loc, err := time.LoadLocation(p.Timezone)
		if err != nil {
			continue
		}
		st := a.phoneHeartbeat(ctx, p.ChatID)
		phoneBack := st != nil && st.ReceivedAt.After(last.To) && st.Heartbeat.Pending == 0
		if !phoneBack && now.Sub(last.To) < outageWaitsPhone {
			continue
		}
		if quiet := a.writeHold(ctx, p, loc, now, ""); quiet != "" {
			a.holdBack(ctx, p, loc, kindOutage, "Не сказал, что бот не работал", quiet)
			continue
		}
		text, runID := last.Text(now, loc, a.phoneKeptData(ctx, p.ChatID, last.Silence)), uuid.New()
		if err := a.deliverBotMessage(ctx, p, "own_outage:"+uuid.NewString(), text, nil, nil, nil, &runID); err != nil {
			a.Log.Warn("сообщение о простое бота не отправлено", zap.Int64("chat_id", p.ChatID), zap.Error(err))
			continue
		}
		a.recordRun(ctx, models.AgentRun{ID: runID, ChatID: p.ChatID, Thread: models.ThreadWatch, Kind: kindOutage, Title: "Сказал, что бот не работал"},
			models.RunFinish{Status: models.RunDone, Result: text})
		last.Told = true
	}
	if !last.Told {
		return
	}
	if err := upsertNote(a.DB.WithContext(ctx), outagesKey, known, nil); err != nil {
		a.Log.Warn("отметка о сообщении про простой не записана", zap.Error(err))
	}
}

func (a *App) phoneKeptData(ctx context.Context, chatID int64, during logic.Silence) bool {
	var kept int64
	err := a.DB.WithContext(ctx).Model(&models.DeviceEvent{}).
		Where("chat_id = ? AND occurred_at > ? AND occurred_at < ? AND created_at > ?", chatID, during.From.Add(during.To.Sub(during.From)/2), during.To, during.To).
		Limit(1).Count(&kept).Error
	return err == nil && kept > 0
}
