package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	tgbot "github.com/go-telegram/bot"
	tgmodels "github.com/go-telegram/bot/models"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const formCallback = "f:"

type Service struct {
	Bot   *tgbot.Bot
	Prod  kafkax.Sender
	Files Storage
	Log   *zap.Logger

	albums albums
}

func New(token string, prod kafkax.Sender, files Storage, log *zap.Logger) (*Service, error) {
	s := &Service{Prod: prod, Files: files, Log: log}
	b, err := tgbot.New(token, tgbot.WithDefaultHandler(s.onUpdate))
	if err != nil {
		return nil, fmt.Errorf("telegram bot: %w", err)
	}
	s.Bot = b
	return s, nil
}

func (s *Service) retry() retrier {
	return retrier{delays: deliverDelays, limit: deliverFor, log: s.Log}
}

func (s *Service) onUpdate(ctx context.Context, _ *tgbot.Bot, update *tgmodels.Update) {
	if update == nil {
		return
	}
	if update.CallbackQuery != nil {
		s.onCallback(ctx, update)
		return
	}
	if update.Message == nil {
		return
	}
	m := update.Message
	msg := contracts.TgUpdate{
		UpdateID:  update.ID,
		ChatID:    m.Chat.ID,
		MessageID: int64(m.ID),
		Text:      firstText(m.Text, m.Caption),
		Channel:   contracts.ChannelTelegram,
		Date:      time.Unix(int64(m.Date), 0).UTC(),
	}
	if m.From != nil {
		msg.Username = m.From.Username
	}
	if m.ReplyToMessage != nil {
		replyTo := int64(m.ReplyToMessage.ID)
		msg.ReplyToMessageID = &replyTo
	}
	attached := s.attach(ctx, m, &msg)
	if msg.Text == "" && !attached {
		return
	}
	if attached && m.MediaGroupID != "" {
		s.albums.add(m.MediaGroupID, msg, albumPause, s.publish)
		return
	}
	s.publish(msg)
}

func firstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (s *Service) publish(msg contracts.TgUpdate) {
	b, err := json.Marshal(msg)
	if err != nil {
		s.Log.Error("marshal tg update", zap.Error(err))
		return
	}
	if err := s.Prod.Send(kafkax.TopicTgUpdates, fmt.Sprint(msg.ChatID), b); err != nil {
		s.Log.Error("публикация tg update", zap.Error(err))
		return
	}
	s.Log.Info("update опубликован", zap.Int64("chat_id", msg.ChatID), zap.Bool("кнопка", msg.IsCallback()), zap.Int("фото", len(msg.Attachments)))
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
	var err error
	switch {
	case msg.Action != "":
		if _, err := s.Bot.SendChatAction(ctx, &tgbot.SendChatActionParams{ChatID: msg.ChatID, Action: tgmodels.ChatAction(msg.Action)}); err != nil {
			s.Log.Debug("chat action", zap.Error(err))
		}
		return nil
	case msg.ReactTo != 0:
		s.react(ctx, msg)
		return nil
	case msg.DeleteMessageID != 0:
		err = s.remove(ctx, msg)
	case msg.EditMessageID != 0:
		err = s.edit(ctx, msg)
	case msg.Text != "":
		err = s.deliver(ctx, msg)
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("telegram: %w", err)
	}
	s.Log.Error("сообщение не доставлено", zap.String("correlation_id", msg.CorrelationID), zap.Error(err))
	if errors.Is(err, tgbot.ErrorForbidden) {
		s.confirm(contracts.TgSent{CorrelationID: msg.CorrelationID, ChatID: msg.ChatID, DialogID: msg.DialogID, Blocked: true})
	}
	return nil
}

func (s *Service) confirm(sent contracts.TgSent) {
	b, err := json.Marshal(sent)
	if err != nil {
		s.Log.Error("marshal tg sent", zap.Error(err))
		return
	}
	if err := s.Prod.Send(kafkax.TopicTgSent, fmt.Sprint(sent.ChatID), b); err != nil {
		s.Log.Error("подтверждение отправки не опубликовано", zap.String("correlation_id", sent.CorrelationID), zap.Error(err))
	}
}

func parseMode(msg contracts.TgOutgoing) tgmodels.ParseMode {
	if msg.HTML {
		return tgmodels.ParseModeHTML
	}
	return ""
}

func (s *Service) deliver(ctx context.Context, msg contracts.TgOutgoing) error {
	params := &tgbot.SendMessageParams{ChatID: msg.ChatID, Text: msg.Text, ParseMode: parseMode(msg)}
	if markup := inlineKeyboard(msg); markup != nil {
		params.ReplyMarkup = markup
	}
	if msg.ReplyToMessageID != nil {
		params.ReplyParameters = &tgmodels.ReplyParameters{MessageID: int(*msg.ReplyToMessageID)}
	}
	sent, err := deliver(ctx, s.Bot.SendMessage, params, s.retry())
	if err != nil {
		return err
	}
	s.confirm(contracts.TgSent{CorrelationID: msg.CorrelationID, ChatID: msg.ChatID, MessageID: int64(sent.ID), DialogID: msg.DialogID})
	return nil
}

func (s *Service) edit(ctx context.Context, msg contracts.TgOutgoing) error {
	params := &tgbot.EditMessageTextParams{
		ChatID: msg.ChatID, MessageID: int(msg.EditMessageID), Text: msg.Text, ParseMode: parseMode(msg),
	}
	if markup := inlineKeyboard(msg); markup != nil {
		params.ReplyMarkup = markup
	}
	return s.retry().do(ctx, func(ctx context.Context) error {
		_, err := s.Bot.EditMessageText(ctx, params)
		if err != nil && strings.Contains(err.Error(), "message is not modified") {
			return nil
		}
		return err
	}, nil)
}

func (s *Service) react(ctx context.Context, msg contracts.TgOutgoing) {
	params := &tgbot.SetMessageReactionParams{ChatID: msg.ChatID, MessageID: int(msg.ReactTo)}
	if msg.Reaction != "" {
		params.Reaction = []tgmodels.ReactionType{{
			Type:              tgmodels.ReactionTypeTypeEmoji,
			ReactionTypeEmoji: &tgmodels.ReactionTypeEmoji{Emoji: msg.Reaction},
		}}
	}
	if _, err := s.Bot.SetMessageReaction(ctx, params); err != nil {
		s.Log.Debug("реакция на сообщение", zap.Int64("chat_id", msg.ChatID), zap.Int64("message_id", msg.ReactTo), zap.Error(err))
	}
}

func (s *Service) remove(ctx context.Context, msg contracts.TgOutgoing) error {
	return s.retry().do(ctx, func(ctx context.Context) error {
		_, err := s.Bot.DeleteMessage(ctx, &tgbot.DeleteMessageParams{ChatID: msg.ChatID, MessageID: int(msg.DeleteMessageID)})
		if errors.Is(err, tgbot.ErrorBadRequest) && strings.Contains(err.Error(), "not found") {
			return nil
		}
		return err
	}, nil)
}

func keepsKeyboard(data string) bool {
	return strings.HasPrefix(data, formCallback)
}

func (s *Service) onCallback(ctx context.Context, update *tgmodels.Update) {
	msg, ok := callbackUpdate(update)
	if _, err := s.Bot.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: update.CallbackQuery.ID}); err != nil {
		s.Log.Warn("ответ на нажатие кнопки", zap.Error(err))
	}
	if !ok {
		return
	}
	if !keepsKeyboard(msg.CallbackData) {
		if _, err := s.Bot.EditMessageReplyMarkup(ctx, &tgbot.EditMessageReplyMarkupParams{
			ChatID:      msg.ChatID,
			MessageID:   int(msg.MessageID),
			ReplyMarkup: &tgmodels.InlineKeyboardMarkup{InlineKeyboard: [][]tgmodels.InlineKeyboardButton{}},
		}); err != nil {
			s.Log.Warn("снятие кнопок", zap.Error(err))
		}
	}
	s.publish(msg)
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
		Channel:      contracts.ChannelTelegram,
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

func inlineKeyboard(msg contracts.TgOutgoing) *tgmodels.InlineKeyboardMarkup {
	rows := msg.Keyboard
	if len(msg.Buttons) > 0 {
		rows = append([][]contracts.TgButton{msg.Buttons}, rows...)
	}
	out := make([][]tgmodels.InlineKeyboardButton, 0, len(rows))
	for _, buttons := range rows {
		row := make([]tgmodels.InlineKeyboardButton, 0, len(buttons))
		for _, b := range buttons {
			if b.Text == "" || b.Data == "" || len(b.Data) > 64 {
				continue
			}
			row = append(row, tgmodels.InlineKeyboardButton{Text: b.Text, CallbackData: b.Data})
		}
		if len(row) > 0 {
			out = append(out, row)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return &tgmodels.InlineKeyboardMarkup{InlineKeyboard: out}
}
