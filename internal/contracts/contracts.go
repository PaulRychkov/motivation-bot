package contracts

import "time"

type TgUpdate struct {
	UpdateID         int64     `json:"update_id"`
	ChatID           int64     `json:"chat_id"`
	MessageID        int64     `json:"message_id"`
	Text             string    `json:"text"`
	Username         string    `json:"username,omitempty"`
	ReplyToMessageID *int64    `json:"reply_to_message_id,omitempty"`
	ReplyTo          string    `json:"reply_to,omitempty"`
	CallbackID       string    `json:"callback_id,omitempty"`
	CallbackData     string    `json:"callback_data,omitempty"`
	Channel          string    `json:"channel,omitempty"`
	Attachments      []string  `json:"attachments,omitempty"`
	DialogID         string    `json:"dialog_id,omitempty"`
	Date             time.Time `json:"date"`
}

const (
	ChannelTelegram = "telegram"
	ChannelApp      = "app"
)

func (u TgUpdate) IsCallback() bool {
	return u.CallbackData != ""
}

type TgButton struct {
	Text string `json:"text"`
	Data string `json:"data"`
}

type TgOutgoing struct {
	CorrelationID    string     `json:"correlation_id"`
	ChatID           int64      `json:"chat_id"`
	Text             string     `json:"text"`
	ReplyToMessageID *int64     `json:"reply_to_message_id,omitempty"`
	Buttons          []TgButton `json:"buttons,omitempty"`

	DialogID        string       `json:"dialog_id,omitempty"`
	Keyboard        [][]TgButton `json:"keyboard,omitempty"`
	HTML            bool         `json:"html,omitempty"`
	EditMessageID   int64        `json:"edit_message_id,omitempty"`
	DeleteMessageID int64        `json:"delete_message_id,omitempty"`
	ReactTo         int64        `json:"react_to,omitempty"`
	Reaction        string       `json:"reaction,omitempty"`

	// Action, when set, is a chat action instead of a message: "typing" shows "печатает…" while the agent works.
	// Such an outgoing has no text and gets no TgSent.
	Action string `json:"action,omitempty"`
}

// ActionTyping is TgOutgoing.Action for the "typing" indicator.
const ActionTyping = "typing"

type TgSent struct {
	CorrelationID string `json:"correlation_id"`
	ChatID        int64  `json:"chat_id"`
	MessageID     int64  `json:"message_id"`
	DialogID      string `json:"dialog_id,omitempty"`
	Blocked       bool   `json:"blocked,omitempty"`
}

type AgentRequest struct {
	CorrelationID string         `json:"correlation_id"`
	Kind          string         `json:"kind"`
	Context       map[string]any `json:"context"`
}

type AgentResponse struct {
	CorrelationID string `json:"correlation_id"`
	Text          string `json:"text"`
	Tone          string `json:"tone"`
	RunID         string `json:"run_id,omitempty"`
	Withheld      string `json:"withheld,omitempty"`
}
