package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/cloudevents"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func phoneAppKey(chatID int64) string       { return fmt.Sprintf("phone_app:%d", chatID) }
func phoneAppAlertsKey(chatID int64) string { return fmt.Sprintf("phone_app_alerts:%d", chatID) }
func phoneChatKey(chatID int64) string      { return fmt.Sprintf("phone_chat:%d", chatID) }

func (a *App) storePhoneChatSync(ctx context.Context, env cloudevents.Envelope) (models.IngestResult, error) {
	sync, err := logic.ParsePhoneChatSync(env.Data)
	if err != nil {
		return models.IngestResult{}, fmt.Errorf("%w: %v", models.ErrInvalid, err)
	}
	if sync.DeviceID == "" {
		sync.DeviceID = env.Subject
	}
	value, err := json.Marshal(logic.PhoneChatState{Sync: sync, ReceivedAt: time.Now().UTC()})
	if err != nil {
		return models.IngestResult{}, fmt.Errorf("%w: отчёт чата: %v", models.ErrUnavailable, err)
	}
	if err := a.UpsertNote(ctx, phoneChatKey(sync.ChatID), value, nil); err != nil {
		return models.IngestResult{}, fmt.Errorf("%w: сохранение отчёта чата: %v", models.ErrUnavailable, err)
	}
	a.Log.Info("отчёт чата на телефоне",
		zap.Int64("chat_id", sync.ChatID), zap.String("device_id", sync.DeviceID), zap.String("version", sync.AppVersion),
		zap.String("health", sync.Health), zap.String("usage", sync.Usage), zap.String("error", sync.Error))
	return models.IngestResult{Status: models.IngestStored, Received: 1, Stored: 1}, nil
}

func (a *App) phoneChat(ctx context.Context, chatID int64) *logic.PhoneChatState {
	var note models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key = ?", phoneChatKey(chatID)).First(&note).Error; err != nil {
		return nil
	}
	var st logic.PhoneChatState
	if json.Unmarshal(note.Value, &st) != nil || st.ReceivedAt.IsZero() {
		return nil
	}
	return &st
}

func (a *App) storePhoneAppHeartbeat(ctx context.Context, env cloudevents.Envelope) (models.IngestResult, error) {
	hb, err := logic.ParsePhoneAppHeartbeat(env.Data)
	if err != nil {
		return models.IngestResult{}, fmt.Errorf("%w: %v", models.ErrInvalid, err)
	}
	if hb.DeviceID == "" {
		hb.DeviceID = env.Subject
	}
	st := logic.PhoneAppState{Heartbeat: hb, ReceivedAt: time.Now().UTC()}
	a.recordSilence(ctx, hb.ChatID, a.phoneHeartbeat(ctx, hb.ChatID), st.ReceivedAt)
	value, err := json.Marshal(st)
	if err != nil {
		return models.IngestResult{}, fmt.Errorf("%w: сигнал приложения: %v", models.ErrUnavailable, err)
	}
	if err := a.UpsertNote(ctx, phoneAppKey(hb.ChatID), value, nil); err != nil {
		return models.IngestResult{}, fmt.Errorf("%w: сохранение сигнала приложения: %v", models.ErrUnavailable, err)
	}
	if err := a.finishNight(ctx, hb, st.ReceivedAt); err != nil {
		a.Log.Warn("конец ночи по сигналу телефона не записан", zap.Int64("chat_id", hb.ChatID), zap.Error(err))
	}
	missing := hb.MissingRequired()
	ids := make([]string, 0, len(missing))
	for _, c := range missing {
		ids = append(ids, c.ID)
	}
	a.decide(ctx, decision{
		ChatID: hb.ChatID, Thread: models.ThreadData, Kind: kindPhoneBeat, Title: "Приложение телефона отозвалось", Status: models.RunDone,
		Tally: []tally{{Label: "сигналов", Count: 1}},
	})
	a.Log.Info("сигнал приложения телефона",
		zap.Int64("chat_id", hb.ChatID), zap.String("device_id", hb.DeviceID), zap.String("version", hb.AppVersion),
		zap.String("trigger", hb.Trigger), zap.Bool("enabled", hb.Enabled), zap.Strings("missing", ids),
		zap.Int("pending", hb.Pending), zap.String("last_error", hb.LastError), zap.String("last_exit", hb.LastExit()))
	return models.IngestResult{Status: models.IngestStored, Received: 1, Stored: 1}, nil
}

func (a *App) finishNight(ctx context.Context, hb logic.PhoneAppHeartbeat, now time.Time) error {
	p, err := a.ProfileByChatID(ctx, hb.ChatID)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	night, said := hb.LastNight(loc)
	if !said {
		return nil
	}
	var stored []models.DeviceEvent
	if err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND kind = ? AND occurred_at > ? AND occurred_at < ?", hb.ChatID, logic.PhoneSleep, night.From.Add(-logic.HealthLookback), night.To).
		Order("occurred_at DESC").Find(&stored).Error; err != nil {
		return fmt.Errorf("записанная ночь: %w", err)
	}
	if slices.ContainsFunc(logic.HealthSessions(stored), func(s logic.HealthSession) bool { return !s.End.Before(night.To) }) {
		return nil
	}
	for _, ev := range stored {
		if longer, grown := logic.Prolonged(ev, night, hb.BandWrittenAt(), now); grown {
			a.Log.Info("ночь продлена по сигналу телефона", zap.Int64("chat_id", hb.ChatID), zap.Time("до", night.To))
			return a.DB.WithContext(ctx).Save(&longer).Error
		}
	}
	return nil
}

func (a *App) PhoneAppStatus(ctx context.Context, chatID int64) *logic.PhoneAppState {
	st, chat := a.phoneHeartbeat(ctx, chatID), a.phoneChat(ctx, chatID)
	switch {
	case st != nil:
		st.Chat = chat
	case chat != nil:
		st = &logic.PhoneAppState{Heartbeat: logic.PhoneAppHeartbeat{ChatID: chatID}, Chat: chat}
	}
	return st
}

func (a *App) phoneAppState(ctx context.Context, chatID int64) *logic.PhoneAppState {
	chat, served := a.phoneChat(ctx, chatID), a.servedSince(ctx)
	if st := a.phoneHeartbeat(ctx, chatID); st != nil {
		st.Chat, st.ServedSince = chat, served
		return st
	}
	contact := a.phoneCoveredUntil(ctx, chatID)
	if at := a.lastDeviceEvent(ctx, chatID, nil); at != nil && at.After(contact) {
		contact = *at
	}
	if contact.IsZero() && chat == nil {
		return nil
	}
	return &logic.PhoneAppState{Heartbeat: logic.PhoneAppHeartbeat{ChatID: chatID, Enabled: true}, ReceivedAt: contact, Chat: chat, ServedSince: served}
}

func (a *App) phoneHeartbeat(ctx context.Context, chatID int64) *logic.PhoneAppState {
	var note models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key = ?", phoneAppKey(chatID)).First(&note).Error; err != nil {
		return nil
	}
	var st logic.PhoneAppState
	if json.Unmarshal(note.Value, &st) != nil || st.ReceivedAt.IsZero() {
		return nil
	}
	return &st
}

func (a *App) phoneAppAlerts(ctx context.Context, chatID int64) logic.PhoneAppAlerts {
	var note models.AgentNote
	var alerts logic.PhoneAppAlerts
	if err := a.DB.WithContext(ctx).Where("key = ?", phoneAppAlertsKey(chatID)).First(&note).Error; err != nil {
		return alerts
	}
	_ = json.Unmarshal(note.Value, &alerts)
	return alerts
}

func (a *App) phoneAppSilent() time.Duration {
	return time.Duration(a.Cfg.PhoneAppSilentMin) * time.Minute
}

func (a *App) checkPhoneApps(ctx context.Context, profiles []models.ChatProfile) {
	now := time.Now().UTC()
	for _, p := range profiles {
		st := a.phoneAppState(ctx, p.ChatID)
		if st == nil {
			continue
		}
		loc, err := time.LoadLocation(p.Timezone)
		if err != nil {
			continue
		}
		alerts := a.phoneAppAlerts(ctx, p.ChatID)
		if alerts.SilentSince != nil {
			st.Arrived = a.healthArrived(ctx, p.ChatID, *alerts.SilentSince)
		}
		notices := logic.PhoneAppNotices(st, alerts, now, a.phoneAppSilent(), loc)
		var keep *logic.PhoneAppAlerts
		for _, n := range notices {
			if n.Text != "" {
				if quiet := a.writeHold(ctx, p, loc, now, logic.TopicPhoneApp); quiet != "" {
					a.holdBack(ctx, p, loc, kindPhoneApp, "Не предупредил о приложении телефона", quiet)
					break
				}
				runID := uuid.New()
				if err := a.deliverBotMessage(ctx, p, "phone_app:"+uuid.NewString(), n.Text, nil, nil, nil, &runID); err != nil {
					a.Log.Warn("предупреждение о приложении телефона не отправлено", zap.Int64("chat_id", p.ChatID), zap.Error(err))
					a.broke(ctx, p.ChatID, loc, models.ThreadWatch, kindPhoneApp, "Не смог предупредить о приложении телефона", err.Error())
					break
				}
				a.recordRun(ctx, models.AgentRun{ID: runID, ChatID: p.ChatID, Thread: models.ThreadWatch, Kind: kindPhoneApp, Title: "Предупредил о приложении телефона"},
					models.RunFinish{Status: models.RunDone, Result: n.Text})
				a.Log.Info("предупреждение о приложении телефона", zap.Int64("chat_id", p.ChatID), zap.String("text", n.Text))
			}
			next := n.Next
			keep = &next
		}
		if keep == nil {
			continue
		}
		value, err := json.Marshal(keep)
		if err != nil {
			continue
		}
		if err := a.UpsertNote(ctx, phoneAppAlertsKey(p.ChatID), value, nil); err != nil {
			a.Log.Warn("состояние предупреждений о приложении телефона", zap.Error(err))
		}
	}
}
