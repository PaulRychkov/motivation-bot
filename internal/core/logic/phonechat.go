package logic

import (
	"encoding/json"
	"fmt"
	"time"
)

const (
	PhoneAccessOK = "ok"

	focusOutdatedAfter = time.Hour

	chatAllowRemedy = "в чате на телефоне нажми «Разрешить»"
	chatOpenRemedy  = "открой чат на телефоне, пропущенное догрузится"
)

type PhoneChatSync struct {
	DeviceID   string    `json:"device_id"`
	ChatID     int64     `json:"chat_id"`
	SentAt     time.Time `json:"sent_at"`
	AppVersion string    `json:"app_version"`
	Health     string    `json:"health"`
	Usage      string    `json:"usage"`
	Error      string    `json:"error,omitempty"`
}

type PhoneChatState struct {
	Sync       PhoneChatSync `json:"sync"`
	ReceivedAt time.Time     `json:"received_at"`
}

func ParsePhoneChatSync(data json.RawMessage) (PhoneChatSync, error) {
	var sync PhoneChatSync
	if len(data) == 0 {
		return sync, fmt.Errorf("пустой отчёт чата")
	}
	if err := json.Unmarshal(data, &sync); err != nil {
		return sync, fmt.Errorf("невалидный отчёт чата: %w", err)
	}
	if sync.ChatID == 0 {
		return sync, fmt.Errorf("в отчёте чата нет chat_id")
	}
	return sync, nil
}

func (c *PhoneChatState) readsHealth() bool { return c != nil && c.Sync.Health == PhoneAccessOK }

func (c *PhoneChatState) readsScreen() bool { return c != nil && c.Sync.Usage == PhoneAccessOK }

func (c *PhoneChatState) whileFocusIsSilent() string {
	switch {
	case c.readsHealth() && c.readsScreen():
		return "Пока он молчит, сон, тренировки и экран доходят, только когда открыт чат."
	case c.readsHealth():
		return "Пока он молчит, чат при открытии передаёт только сон и тренировки; чтобы доходил и экран, нажми в чате «Разрешить»."
	case c.readsScreen():
		return "Пока он молчит, чат при открытии передаёт только экран; чтобы доходили сон и тренировки, нажми в чате «Разрешить»."
	}
	return "Пока он молчит, бот не видит экран, сон и тренировки. Открой чат и нажми в нём «Разрешить»: тогда он будет передавать их при открытии."
}

func (st *PhoneAppState) Contact() time.Time {
	if st == nil {
		return time.Time{}
	}
	if st.Chat.readsScreen() && st.Chat.ReceivedAt.After(st.ReceivedAt) {
		return st.Chat.ReceivedAt
	}
	return st.ReceivedAt
}

func (st *PhoneAppState) takenOverByChat() bool {
	return st != nil && st.Chat.readsHealth() && st.Chat.readsScreen() && st.Chat.ReceivedAt.Sub(st.ReceivedAt) > focusOutdatedAfter
}

func (st *PhoneAppState) focusOutdated(at time.Time, silentAfter time.Duration) bool {
	if !st.Heartbeat.Enabled || st.ReceivedAt.IsZero() {
		return true
	}
	return silentAfter > 0 && at.Sub(st.ReceivedAt) > silentAfter
}
