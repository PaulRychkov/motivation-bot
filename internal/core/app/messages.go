package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/datatypes"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const (
	correlationMessage = "msg:"
	correlationMirror  = "mirror:"
	fromAppPrefix      = "Из приложения: "
	editableFor        = 47 * time.Hour
)

type post struct {
	Correlation    string
	Text           string
	HTML           string
	ReplyTo        *int64
	Buttons        []contracts.TgButton
	Keyboard       [][]contracts.TgButton
	InterventionID *uuid.UUID
	RunID          *uuid.UUID
	FormID         *uuid.UUID
	Origin         string
	Attachments    []uuid.UUID
}

func (a *App) post(ctx context.Context, p models.ChatProfile, in post) (models.DialogMessage, error) {
	if a.Prod == nil {
		return models.DialogMessage{}, fmt.Errorf("нет продюсера сообщений")
	}
	if in.Origin == "" {
		in.Origin = models.OriginBackground
	}
	body := in.Text
	msg, err := a.AppendDialogMessage(ctx, p.ChatID, models.DialogAppend{
		Role: models.RoleAssistant, Content: &body, InterventionID: in.InterventionID,
		Origin: in.Origin, RunID: in.RunID, FormID: in.FormID, Attachments: in.Attachments, Buttons: messageButtons(in.Buttons),
	})
	if err != nil {
		return msg, fmt.Errorf("сообщение бота в диалог: %w", err)
	}
	if in.Correlation == "" {
		in.Correlation = correlationMessage + msg.ID.String()
	}
	out := contracts.TgOutgoing{
		CorrelationID: in.Correlation, ChatID: p.ChatID, Text: in.Text, ReplyToMessageID: in.ReplyTo,
		Buttons: in.Buttons, Keyboard: in.Keyboard, DialogID: msg.ID.String(),
	}
	if in.HTML != "" {
		out.Text, out.HTML = in.HTML, true
	}
	a.copyToTelegram(out)
	return msg, nil
}

func messageButtons(buttons []contracts.TgButton) []models.MessageButton {
	out := make([]models.MessageButton, 0, len(buttons))
	for _, b := range buttons {
		out = append(out, models.MessageButton{Text: b.Text, Data: b.Data})
	}
	return out
}

func (a *App) dropButtons(ctx context.Context, p models.ChatProfile, data string, inTelegram bool) {
	var shown []models.DialogMessage
	db := a.DB.WithContext(ctx)
	if err := db.Where("chat_profile_id = ? AND buttons IS NOT NULL AND CAST(buttons AS TEXT) LIKE ?", p.ID, "%"+data+"%").Find(&shown).Error; err != nil {
		a.Log.Warn("кнопки отвеченного вопроса", zap.Error(err))
		return
	}
	for i := range shown {
		if err := db.Model(&models.DialogMessage{}).Where("id = ?", shown[i].ID).Update("buttons", nil).Error; err != nil {
			a.Log.Warn("кнопки отвеченного вопроса", zap.Error(err))
			continue
		}
		shown[i].Buttons = nil
		a.publish(models.ChatEvent{Type: models.ChatEventMessage, ChatID: p.ChatID, Message: &shown[i]})
		if !inTelegram || shown[i].TelegramMessageID == nil {
			continue
		}
		if err := a.sendTelegram(contracts.TgOutgoing{
			CorrelationID: correlationMessage + shown[i].ID.String(), ChatID: p.ChatID, EditMessageID: *shown[i].TelegramMessageID, Text: shown[i].Text(),
		}); err != nil {
			a.Log.Warn("кнопки отвеченного вопроса в Telegram", zap.Error(err))
		}
	}
}

func (a *App) copyToTelegram(out contracts.TgOutgoing) {
	if err := a.sendTelegram(out); err != nil {
		a.Log.Warn("копия в Telegram не отправлена", zap.String("correlation_id", out.CorrelationID), zap.Error(err))
	}
}

func editableInTelegram(m models.DialogMessage, now time.Time) bool {
	return m.TelegramMessageID != nil && now.Sub(m.CreatedAt) <= editableFor
}

func (a *App) sendTelegram(out contracts.TgOutgoing) error {
	if a.telegramBlocked(out.ChatID) {
		return nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("marshal tg outgoing: %w", err)
	}
	return a.Prod.Send(kafkax.TopicTgOutgoing, fmt.Sprint(out.ChatID), b)
}

func (a *App) SendMessage(ctx context.Context, chatID int64, channel string, in models.OutgoingMessage) (models.DialogMessage, error) {
	if strings.TrimSpace(in.Text) == "" {
		return models.DialogMessage{}, fmt.Errorf("%w: пустое сообщение", models.ErrInvalid)
	}
	if !models.KnownOrigin(in.Origin) {
		return models.DialogMessage{}, fmt.Errorf("%w: неизвестное происхождение сообщения %q", models.ErrInvalid, in.Origin)
	}
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.DialogMessage{}, err
	}
	if in.Origin == models.OriginDialog {
		if err := a.checkPermit(ctx, p, in); err != nil {
			return models.DialogMessage{}, err
		}
	}
	return a.post(ctx, p, post{Text: in.Text, ReplyTo: in.ReplyTo, RunID: in.RunID, Origin: in.Origin, Attachments: in.Attachments})
}

func (a *App) MessageByRef(ctx context.Context, p models.ChatProfile, ref string) (models.DialogMessage, error) {
	ref = strings.ToLower(strings.Trim(ref, "#№ "))
	if len(ref) < 4 {
		return models.DialogMessage{}, fmt.Errorf("%w: номер сообщения слишком короткий", models.ErrInvalid)
	}
	column := "CAST(id AS text)"
	var found []models.DialogMessage
	if err := a.DB.WithContext(ctx).Where("chat_profile_id = ? AND "+column+" LIKE ?", p.ID, strings.NewReplacer("%", "", "_", "").Replace(ref)+"%").
		Order("created_at DESC").Limit(2).Find(&found).Error; err != nil {
		return models.DialogMessage{}, fmt.Errorf("поиск сообщения: %w", err)
	}
	switch len(found) {
	case 0:
		return models.DialogMessage{}, ErrNotFound
	case 1:
		return found[0], nil
	}
	return models.DialogMessage{}, fmt.Errorf("%w: сообщений с номером %s несколько, назови длиннее", models.ErrInvalid, ref)
}

func (a *App) own(ctx context.Context, chatID int64, ref string) (models.ChatProfile, models.DialogMessage, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return p, models.DialogMessage{}, err
	}
	m, err := a.MessageByRef(ctx, p, ref)
	if err != nil {
		return p, m, err
	}
	switch {
	case m.Role != models.RoleAssistant:
		return p, m, fmt.Errorf("%w: править можно только свои сообщения", models.ErrInvalid)
	case m.DeletedAt != nil:
		return p, m, fmt.Errorf("%w: сообщение уже удалено", models.ErrInvalid)
	}
	return p, m, nil
}

func (a *App) EditMessage(ctx context.Context, chatID int64, ref, text string) (models.DialogMessage, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return models.DialogMessage{}, fmt.Errorf("%w: новый текст пустой", models.ErrInvalid)
	}
	_, m, err := a.own(ctx, chatID, ref)
	if err != nil {
		return m, err
	}
	if m.Text() == text {
		return m, nil
	}
	err = a.applyEdit(ctx, chatID, &m, text, editableInTelegram(m, time.Now().UTC()))
	return m, err
}

func (a *App) applyEdit(ctx context.Context, chatID int64, m *models.DialogMessage, text string, inTelegram bool) error {
	if m.OriginalContent == nil {
		old := m.Text()
		m.OriginalContent = &old
	}
	now := time.Now().UTC()
	m.Content, m.EditedAt = &text, &now
	if err := a.DB.WithContext(ctx).Model(&models.DialogMessage{}).Where("id = ?", m.ID).
		Updates(map[string]any{"content": text, "original_content": m.OriginalContent, "edited_at": now}).Error; err != nil {
		return fmt.Errorf("правка сообщения: %w", err)
	}
	if inTelegram {
		a.copyToTelegram(contracts.TgOutgoing{CorrelationID: correlationMessage + m.ID.String(), ChatID: chatID, Text: text, EditMessageID: *m.TelegramMessageID})
	}
	edited := *m
	a.publish(models.ChatEvent{Type: models.ChatEventMessage, ChatID: chatID, Message: &edited})
	return nil
}

func (a *App) DeleteMessage(ctx context.Context, chatID int64, ref string) (models.DialogMessage, error) {
	_, m, err := a.own(ctx, chatID, ref)
	if err != nil {
		return m, err
	}
	if editableInTelegram(m, time.Now().UTC()) {
		a.copyToTelegram(contracts.TgOutgoing{CorrelationID: correlationMessage + m.ID.String(), ChatID: chatID, DeleteMessageID: *m.TelegramMessageID})
	}
	a.markDeleted(ctx, &m)
	a.publish(models.ChatEvent{Type: models.ChatEventMessage, ChatID: chatID, Message: &m})
	return m, nil
}

func (a *App) markDeleted(ctx context.Context, m *models.DialogMessage) {
	now := time.Now().UTC()
	m.DeletedAt = &now
	if err := a.DB.WithContext(ctx).Model(&models.DialogMessage{}).Where("id = ?", m.ID).Update("deleted_at", now).Error; err != nil {
		a.Log.Warn("отметка удаления сообщения", zap.Error(err))
	}
}

func (a *App) delivered(ctx context.Context, sent contracts.TgSent) {
	id, err := uuid.Parse(sent.DialogID)
	if err != nil {
		return
	}
	if err := a.DB.WithContext(ctx).Model(&models.DialogMessage{}).
		Where("id = ? AND telegram_message_id IS NULL", id).
		Update("telegram_message_id", sent.MessageID).Error; err != nil {
		a.Log.Warn("номер сообщения telegram", zap.Error(err))
		return
	}
	var m models.DialogMessage
	if a.DB.WithContext(ctx).Where("id = ?", id).First(&m).Error == nil {
		a.publish(models.ChatEvent{Type: models.ChatEventMessage, ChatID: sent.ChatID, Message: &m})
	}
}

func (a *App) SearchDialog(ctx context.Context, chatID int64, q models.DialogQuery) ([]models.DialogMessage, error) {
	if q.Limit <= 0 || q.Limit > 300 {
		q.Limit = 40
	}
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return nil, err
	}
	db := a.DB.WithContext(ctx).Where("chat_profile_id = ? AND role IN ? AND content IS NOT NULL", p.ID, []string{models.RoleUser, models.RoleAssistant})
	if !q.From.IsZero() {
		db = db.Where("created_at >= ?", q.From.UTC())
	}
	if !q.To.IsZero() {
		db = db.Where("created_at < ?", q.To.UTC())
	}
	if !q.Before.IsZero() {
		db = db.Where("created_at < ?", q.Before.UTC())
	}
	if text := strings.TrimSpace(q.Text); text != "" {
		db = db.Where("LOWER(content) LIKE ?", "%"+strings.ToLower(strings.NewReplacer("%", `\%`, "_", `\_`).Replace(text))+"%")
	}
	var msgs []models.DialogMessage
	if err := db.Order("created_at DESC").Limit(q.Limit).Find(&msgs).Error; err != nil {
		return nil, fmt.Errorf("load dialog: %w", err)
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	a.attachForms(ctx, chatID, msgs)
	return msgs, nil
}

func attachmentsJSON(ids []uuid.UUID) datatypes.JSON {
	if len(ids) == 0 {
		return nil
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return nil
	}
	return datatypes.JSON(b)
}

func (a *App) SaveAttachment(ctx context.Context, in models.Attachment) (models.Attachment, error) {
	if in.ChatID == 0 || len(in.Body) == 0 || strings.TrimSpace(in.Mime) == "" {
		return in, fmt.Errorf("%w: нужен файл и его тип", models.ErrInvalid)
	}
	if strings.HasPrefix(in.Mime, "image/") {
		if thumb, err := logic.Thumbnail(in.Body); err == nil {
			in.Thumb = thumb
		} else {
			a.Log.Warn("превью картинки не сделано", zap.Error(err))
		}
	}
	if err := a.DB.WithContext(ctx).Create(&in).Error; err != nil {
		return in, fmt.Errorf("save attachment: %w", err)
	}
	return in, nil
}

func (a *App) AttachmentThumb(ctx context.Context, id uuid.UUID) (models.Attachment, error) {
	file, err := a.Attachment(ctx, id)
	if err != nil {
		return file, err
	}
	if len(file.Thumb) == 0 {
		thumb, err := logic.Thumbnail(file.Body)
		if err != nil {
			return file, nil
		}
		file.Thumb = thumb
		if err := a.DB.WithContext(ctx).Model(&models.Attachment{}).Where("id = ?", id).Update("thumb", thumb).Error; err != nil {
			a.Log.Warn("превью картинки не сохранено", zap.Error(err))
		}
	}
	return models.Attachment{ID: file.ID, ChatID: file.ChatID, Mime: "image/jpeg", Body: file.Thumb, CreatedAt: file.CreatedAt}, nil
}

func (a *App) Attachment(ctx context.Context, id uuid.UUID) (models.Attachment, error) {
	var out models.Attachment
	err := a.DB.WithContext(ctx).Where("id = ?", id).First(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, ErrNotFound
	}
	return out, err
}
