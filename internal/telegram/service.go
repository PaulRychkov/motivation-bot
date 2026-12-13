package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	tgbot "github.com/go-telegram/bot"
	tgmodels "github.com/go-telegram/bot/models"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

type Service struct {
	Bot  *tgbot.Bot
	Prod kafkax.Sender
	Log  *zap.Logger
}

func New(token string, prod kafkax.Sender, log *zap.Logger) (*Service, error) {
	s := &Service{Prod: prod, Log: log}
	b, err := tgbot.New(token, tgbot.WithDefaultHandler(s.onUpdate))
	if err != nil {
		return nil, fmt.Errorf("telegram bot: %w", err)
	}
	s.Bot = b
	return s, nil
}

func (s *Service) onUpdate(ctx context.Context, _ *tgbot.Bot, update *tgmodels.Update) {
	if update != nil && update.CallbackQuery != nil {
		s.onCallback(ctx, update)
		return
	}
	if update == nil || update.Message == nil || update.Message.Text == "" {
		return
	}
	m := update.Message
	msg := contracts.TgUpdate{
		UpdateID:  update.ID,
		ChatID:    m.Chat.ID,
		MessageID: int64(m.ID),
		Text:      m.Text,
		Date:      time.Unix(int64(m.Date), 0).UTC(),
	}
	if m.From != nil {
		msg.Username = m.From.Username
	}
	if m.ReplyToMessage != nil {
		replyTo := int64(m.ReplyToMessage.ID)
		msg.ReplyToMessageID = &replyTo
	}
	b, err := json.Marshal(msg)
	if err != nil {
		s.Log.Error("marshal tg update", zap.Error(err))
		return
	}
	if err := s.Prod.Send(kafkax.TopicTgUpdates, fmt.Sprint(m.Chat.ID), b); err != nil {
		s.Log.Error("публикация tg update", zap.Error(err))
		return
	}
	s.Log.Info("update опубликован", zap.Int64("chat_id", m.Chat.ID))
}

func (s *Service) HandleOutgoing(ctx context.Context, topic string, _, value []byte) error {
	if topic != kafkax.TopicTgOutgoing {
		return nil
	}
	var msg contracts.TgOutgoing
	if err := json.Unmarshal(value, &msg); err != nil {
		s.Log.Warn("невалидное исходящее сообщение", zap.Error(err))
		return nil
	}
	if msg.ChatID == 0 {
		return nil
	}
	if msg.Action != "" {
		if _, err := s.Bot.SendChatAction(ctx, &tgbot.SendChatActionParams{ChatID: msg.ChatID, Action: tgmodels.ChatAction(msg.Action)}); err != nil {
			s.Log.Debug("chat action", zap.Error(err))
		}
		return nil
	}
	if msg.Text == "" {
		return nil
	}
	params := &tgbot.SendMessageParams{ChatID: msg.ChatID, Text: msg.Text}
	if markup := inlineKeyboard(msg.Buttons); markup != nil {
		params.ReplyMarkup = markup
	}
	if msg.ReplyToMessageID != nil {
		params.ReplyParameters = &tgmodels.ReplyParameters{MessageID: int(*msg.ReplyToMessageID)}
	}
	sent, err := deliver(ctx, s.Bot.SendMessage, params, deliverDelays, deliverFor, s.Log)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("send telegram message: %w", err)
		}
		s.Log.Error("сообщение не доставлено", zap.String("correlation_id", msg.CorrelationID), zap.Error(err))
		return nil
	}
	confirmation := contracts.TgSent{
		CorrelationID: msg.CorrelationID,
		ChatID:        msg.ChatID,
		MessageID:     int64(sent.ID),
	}
	b, err := json.Marshal(confirmation)
	if err != nil {
		return fmt.Errorf("marshal tg sent: %w", err)
	}
	if err := s.Prod.Send(kafkax.TopicTgSent, fmt.Sprint(msg.ChatID), b); err != nil {
		s.Log.Error("подтверждение отправки не опубликовано", zap.String("correlation_id", msg.CorrelationID), zap.Error(err))
	}
	return nil
}

func (s *Service) onCallback(ctx context.Context, update *tgmodels.Update) {
	msg, ok := callbackUpdate(update)
	if _, err := s.Bot.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: update.CallbackQuery.ID}); err != nil {
		s.Log.Warn("ответ на нажатие кнопки", zap.Error(err))
	}
	if !ok {
		return
	}
	if _, err := s.Bot.EditMessageReplyMarkup(ctx, &tgbot.EditMessageReplyMarkupParams{
		ChatID:      msg.ChatID,
		MessageID:   int(msg.MessageID),
		ReplyMarkup: &tgmodels.InlineKeyboardMarkup{InlineKeyboard: [][]tgmodels.InlineKeyboardButton{}},
	}); err != nil {
		s.Log.Warn("снятие кнопок", zap.Error(err))
	}
	b, err := json.Marshal(msg)
	if err != nil {
		s.Log.Error("marshal tg callback", zap.Error(err))
		return
	}
	if err := s.Prod.Send(kafkax.TopicTgUpdates, fmt.Sprint(msg.ChatID), b); err != nil {
		s.Log.Error("публикация нажатия кнопки", zap.Error(err))
		return
	}
	s.Log.Info("нажатие кнопки опубликовано", zap.Int64("chat_id", msg.ChatID))
}

func callbackUpdate(update *tgmodels.Update) (contracts.TgUpdate, bool) {
	q := update.CallbackQuery
	if q == nil || q.Data == "" {
		return contracts.TgUpdate{}, false
	}
	msg := contracts.TgUpdate{
		UpdateID:     update.ID,
		CallbackID:   q.ID,
		CallbackData: q.Data,
		Username:     q.From.Username,
		Date:         time.Now().UTC(),
	}
	switch {
	case q.Message.Message != nil:
		msg.ChatID = q.Message.Message.Chat.ID
		msg.MessageID = int64(q.Message.Message.ID)
	case q.Message.InaccessibleMessage != nil:
		msg.ChatID = q.Message.InaccessibleMessage.Chat.ID
		msg.MessageID = int64(q.Message.InaccessibleMessage.MessageID)
	default:
		return contracts.TgUpdate{}, false
	}
	return msg, msg.ChatID != 0
}

func inlineKeyboard(buttons []contracts.TgButton) *tgmodels.InlineKeyboardMarkup {
	row := make([]tgmodels.InlineKeyboardButton, 0, len(buttons))
	for _, b := range buttons {
		if b.Text == "" || b.Data == "" || len(b.Data) > 64 {
			continue
		}
		row = append(row, tgmodels.InlineKeyboardButton{Text: b.Text, CallbackData: b.Data})
	}
	if len(row) == 0 {
		return nil
	}
	return &tgmodels.InlineKeyboardMarkup{InlineKeyboard: [][]tgmodels.InlineKeyboardButton{row}}
}
