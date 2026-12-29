package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const notSaved = "Не записалось: раздел спорта и питания сейчас недоступен. Нажми ещё раз чуть позже."

type formRequest struct {
	Kind    string
	Subject string
	Form    forms.Form
	RunID   *uuid.UUID
	Origin  string
	Channel string
}

func (a *App) openForm(ctx context.Context, p models.ChatProfile, in formRequest) (models.FormCard, error) {
	view := in.Form.View()
	state, err := json.Marshal(in.Form)
	if err != nil {
		return models.FormCard{}, fmt.Errorf("состояние формы: %w", err)
	}
	var row models.Form
	var known bool
	shown := ""
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if row, known, err = a.lockedFormBySubject(tx, p.ChatID, in.Kind, in.Subject); err != nil {
			return err
		}
		shown = ""
		if row.DialogMessageID != nil {
			shown = row.DialogMessageID.String()
		}
		row.ChatID, row.Kind, row.Subject = p.ChatID, in.Kind, in.Subject
		row.Title, row.State, row.Status = view.Title, datatypes.JSON(state), statusOf(in.Form)
		if err := tx.Save(&row).Error; err != nil {
			return fmt.Errorf("форма: %w", err)
		}
		return nil
	})
	if err != nil {
		return models.FormCard{}, err
	}
	if known && a.cardOnScreen(ctx, row) && (in.Origin != models.OriginDialog || a.cardIsLast(ctx, row)) {
		a.showForm(ctx, p, row, view)
		return cardOf(row, view), nil
	}
	msg, err := a.post(ctx, p, post{
		Text: view.Plain(), HTML: view.HTML(), Keyboard: view.Keyboard(row.ID.String()), FormID: &row.ID,
		RunID: in.RunID, Origin: in.Origin,
	})
	if err != nil {
		if !known {
			a.DB.WithContext(ctx).Delete(&row)
		}
		return models.FormCard{}, err
	}
	if err := a.DB.WithContext(ctx).Model(&row).Update("dialog_message_id", msg.ID).Error; err != nil {
		return models.FormCard{}, fmt.Errorf("сообщение формы: %w", err)
	}
	if shown != "" {
		if _, err := a.DeleteMessage(ctx, p.ChatID, shown); err != nil && !errors.Is(err, models.ErrInvalid) && !errors.Is(err, ErrNotFound) {
			a.Log.Warn("прежнее сообщение формы", zap.Error(err))
		}
	}
	card := cardOf(row, view)
	a.publish(models.ChatEvent{Type: models.ChatEventForm, ChatID: p.ChatID, Form: &card})
	return card, nil
}

func (a *App) cardOnScreen(ctx context.Context, row models.Form) bool {
	if row.DialogMessageID == nil {
		return false
	}
	var shown int64
	err := a.DB.WithContext(ctx).Model(&models.DialogMessage{}).Where("id = ? AND deleted_at IS NULL", *row.DialogMessageID).Count(&shown).Error
	return err == nil && shown > 0
}

func (a *App) cardIsLast(ctx context.Context, row models.Form) bool {
	var shown models.DialogMessage
	if err := a.DB.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", *row.DialogMessageID).First(&shown).Error; err != nil {
		return false
	}
	var later int64
	err := a.DB.WithContext(ctx).Model(&models.DialogMessage{}).
		Where("chat_profile_id = ? AND created_at > ? AND deleted_at IS NULL", shown.ChatProfileID, shown.CreatedAt).
		Count(&later).Error
	return err == nil && later == 0
}

func (a *App) formBySubject(ctx context.Context, chatID int64, kind, subject string) (models.Form, bool, error) {
	return formWhere(a.DB.WithContext(ctx), chatID, kind, subject)
}

func (a *App) lockedFormBySubject(tx *gorm.DB, chatID int64, kind, subject string) (models.Form, bool, error) {
	return formWhere(lockingRows(tx), chatID, kind, subject)
}

func lockingRows(tx *gorm.DB) *gorm.DB { return tx.Clauses(clause.Locking{Strength: "UPDATE"}) }

func formQuery(db *gorm.DB, chatID int64, kind, subject string) *gorm.DB {
	return db.Where("chat_id = ? AND kind = ? AND subject = ?", chatID, kind, subject).Limit(1)
}

func formWhere(db *gorm.DB, chatID int64, kind, subject string) (models.Form, bool, error) {
	fresh := models.Form{ID: uuid.New()}
	if subject == "" {
		return fresh, false, nil
	}
	var rows []models.Form
	if err := formQuery(db, chatID, kind, subject).Find(&rows).Error; err != nil {
		return fresh, false, fmt.Errorf("форма %s: %w", subject, err)
	}
	if len(rows) == 0 {
		return fresh, false, nil
	}
	return rows[0], true, nil
}

func cardOf(row models.Form, view forms.View) models.FormCard {
	return models.FormCard{ID: row.ID, Kind: row.Kind, Status: row.Status, View: view, Text: view.Plain()}
}

func statusOf(f forms.Form) string {
	switch f := f.(type) {
	case *forms.Choice:
		if f.Closed {
			return models.FormDone
		}
		if f.Dropped {
			return models.FormCancelled
		}
	case *forms.Workout:
		if f.Saved() || f.Skipped() {
			return models.FormDone
		}
	case *forms.Meal:
		if f.Gone() {
			return models.FormCancelled
		}
		if f.Shown() {
			return models.FormDone
		}
	}
	return models.FormOpen
}

func (a *App) PressForm(ctx context.Context, chatID int64, id uuid.UUID, act, channel string) (models.FormCard, error) {
	ctx, cancel := detached(ctx)
	defer cancel()
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.FormCard{}, err
	}
	var row models.Form
	var form forms.Form
	var event forms.Event
	var failed error
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND chat_id = ?", id, chatID).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return fmt.Errorf("форма: %w", err)
		}
		var err error
		if form, err = forms.Load(row.Kind, row.State); err != nil {
			return err
		}
		event, err = form.Press(act)
		if errors.Is(err, forms.ErrUnknownAct) {
			return nil
		}
		if err != nil {
			return err
		}
		switch event {
		case forms.EventSave:
			if failed = a.saveForm(ctx, tx, p, form); failed != nil {
				form, err = forms.Load(row.Kind, row.State)
				return err
			}
		case forms.EventRevise:
			if failed = a.reviseFromButton(ctx, tx, p, form.(*forms.Meal)); failed != nil {
				form, err = forms.Load(row.Kind, row.State)
				return err
			}
		}
		state, err := json.Marshal(form)
		if err != nil {
			return fmt.Errorf("состояние формы: %w", err)
		}
		row.State, row.Status, row.UpdatedAt = datatypes.JSON(state), statusOf(form), time.Now().UTC()
		return tx.Model(&models.Form{}).Where("id = ?", row.ID).
			Updates(map[string]any{"state": row.State, "status": row.Status, "updated_at": row.UpdatedAt}).Error
	})
	if err != nil {
		return models.FormCard{}, err
	}
	if event == forms.EventSave || event == forms.EventRevise {
		a.noteFormSave(ctx, p, form, failed)
	}
	view := form.View()
	if failed != nil {
		a.Log.Warn("форма не записана", zap.String("kind", row.Kind), zap.Error(failed))
		view.Note = notSaved
	}
	a.showForm(ctx, p, row, view)
	if choice, ok := form.(*forms.Choice); ok && event == forms.EventDone {
		if err := a.answerChoice(ctx, p, row, choice.Answer(), channel); err != nil {
			return cardOf(row, view), err
		}
	}
	return cardOf(row, view), nil
}

func (a *App) noteFormSave(ctx context.Context, p models.ChatProfile, form forms.Form, failure error) {
	var kind, saved, failed string
	switch f := form.(type) {
	case *forms.Meal:
		kind, saved, failed = kindMeal, "Записана еда", "Не записал еду"
		if f.Verdict != "" {
			saved, failed = "Пересчитана еда", "Не пересчитал еду"
		}
		if f.Gone() {
			saved = "Удалена запись о еде"
		}
		if f.Title != "" {
			saved, failed = saved+": "+f.Title, failed+": "+f.Title
		}
	case *forms.Workout:
		kind, saved, failed = kindWorkoutSave, "Записана тренировка "+f.When, "Не записал тренировку "+f.When
		if f.Skipped() {
			saved = "Тренировка " + f.When + " отмечена пропущенной"
		}
	default:
		return
	}
	if failure != nil {
		a.record(ctx, p.ChatID, models.ThreadBody, kind, failed, models.RunFailed, failure.Error())
		return
	}
	a.record(ctx, p.ChatID, models.ThreadBody, kind, saved, models.RunDone, "Запись сохранена в приложении задач")
}

func (a *App) saveForm(ctx context.Context, db *gorm.DB, p models.ChatProfile, form forms.Form) error {
	switch f := form.(type) {
	case *forms.Workout:
		return a.saveWorkout(ctx, f)
	case *forms.Meal:
		return a.saveMealForm(ctx, db, p, f)
	}
	return nil
}

func (a *App) showForm(ctx context.Context, p models.ChatProfile, row models.Form, view forms.View) {
	card := cardOf(row, view)
	a.publish(models.ChatEvent{Type: models.ChatEventForm, ChatID: p.ChatID, Form: &card})
	if row.DialogMessageID == nil {
		return
	}
	var m models.DialogMessage
	if err := a.DB.WithContext(ctx).Where("id = ?", *row.DialogMessageID).First(&m).Error; err != nil {
		a.Log.Warn("сообщение формы", zap.Error(err))
		return
	}
	if text := view.Plain(); m.Text() != text {
		if err := a.DB.WithContext(ctx).Model(&models.DialogMessage{}).Where("id = ?", m.ID).Update("content", text).Error; err != nil {
			a.Log.Warn("текст формы в переписке", zap.Error(err))
		}
	}
	if m.TelegramMessageID == nil || a.Prod == nil {
		return
	}
	if err := a.sendTelegram(contracts.TgOutgoing{
		CorrelationID: correlationMessage + m.ID.String(), ChatID: p.ChatID, EditMessageID: *m.TelegramMessageID,
		Text: view.HTML(), HTML: true, Keyboard: view.Keyboard(row.ID.String()),
	}); err != nil {
		a.Log.Warn("обновление формы в Telegram", zap.Error(err))
	}
}

func (a *App) answerChoice(ctx context.Context, p models.ChatProfile, row models.Form, answer, channel string) error {
	msg, err := a.AppendDialogMessage(ctx, p.ChatID, models.DialogAppend{
		Role: models.RoleUser, Content: &answer, Origin: models.OriginForm, FormID: &row.ID, FromApp: channel == contracts.ChannelApp,
	})
	if err != nil {
		return fmt.Errorf("ответ формы в диалог: %w", err)
	}
	b, err := json.Marshal(contracts.TgUpdate{ChatID: p.ChatID, Text: answer, Channel: channel, DialogID: msg.ID.String(), Date: msg.CreatedAt})
	if err != nil {
		return fmt.Errorf("marshal tg update: %w", err)
	}
	if a.Prod == nil {
		return nil
	}
	return a.Prod.Send(kafkax.TopicTgUpdates, fmt.Sprint(p.ChatID), b)
}

func (a *App) dropChoices(ctx context.Context, p models.ChatProfile) {
	var rows []models.Form
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND kind = ? AND status = ?", p.ChatID, forms.KindChoice, models.FormOpen).Find(&rows).Error; err != nil {
		a.Log.Warn("открытые вопросы с кнопками", zap.Error(err))
		return
	}
	for _, row := range rows {
		form, err := forms.Load(row.Kind, row.State)
		if err != nil {
			continue
		}
		form.(*forms.Choice).Drop()
		state, err := json.Marshal(form)
		if err != nil {
			continue
		}
		row.State, row.Status = datatypes.JSON(state), models.FormCancelled
		if err := a.DB.WithContext(ctx).Model(&models.Form{}).Where("id = ?", row.ID).
			Updates(map[string]any{"state": row.State, "status": row.Status, "updated_at": time.Now().UTC()}).Error; err != nil {
			a.Log.Warn("закрытие вопроса с кнопками", zap.Error(err))
			continue
		}
		a.showForm(ctx, p, row, form.View())
	}
}

func (a *App) pressFromTelegram(ctx context.Context, upd contracts.TgUpdate) (bool, error) {
	raw, act, ok := forms.ParseCallback(upd.CallbackData)
	if !ok {
		return false, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return true, nil
	}
	_, err = a.PressForm(ctx, upd.ChatID, id, act, contracts.ChannelTelegram)
	if errors.Is(err, ErrNotFound) || errors.Is(err, models.ErrInvalid) {
		return true, nil
	}
	return true, err
}

const formOpeningTime = 2 * time.Minute

func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), formOpeningTime)
}

func (a *App) OpenForm(ctx context.Context, chatID int64, channel string, in models.FormOpening) (models.FormCard, error) {
	a.openingMu.Lock()
	defer a.openingMu.Unlock()
	ctx, cancel := detached(ctx)
	defer cancel()
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.FormCard{}, err
	}
	req := formRequest{Kind: in.Kind, RunID: in.RunID, Origin: models.OriginDialog, Channel: channel}
	switch {
	case in.Kind == forms.KindChoice && in.Choice != nil:
		choice, err := forms.NewChoice(in.Choice.Question, in.Choice.Options, in.Choice.Multiple)
		if err != nil {
			return models.FormCard{}, fmt.Errorf("%w: %v", models.ErrInvalid, err)
		}
		a.dropChoices(ctx, p)
		req.Form = choice
	case in.Kind == forms.KindWorkout && in.Workout != nil:
		form, err := a.reportedWorkout(ctx, p, *in.Workout)
		if err != nil {
			return models.FormCard{}, invalidFrom(err)
		}
		req.Form, req.Subject = form, workoutSubject(form.Record)
	case in.Kind == forms.KindMeal && in.Meal != nil:
		if card, opened, err := a.openedMeal(ctx, chatID, in.Meal.Token); err != nil || opened {
			return card, err
		}
		form, err := a.reportedMeal(ctx, p, *in.Meal, in.RunID)
		if err != nil {
			return models.FormCard{}, invalidFrom(err)
		}
		req.Form, req.Subject = form, mealSubject(form.Record)
	default:
		return models.FormCard{}, fmt.Errorf("%w: неизвестная форма %q", models.ErrInvalid, in.Kind)
	}
	card, err := a.openForm(ctx, p, req)
	meal, isMeal := req.Form.(*forms.Meal)
	if isMeal && err != nil && in.Meal != nil {
		if opened, found, lookup := a.openedMeal(ctx, chatID, in.Meal.Token); lookup == nil && found {
			return opened, nil
		}
	}
	if isMeal && err == nil {
		card.Answer, card.Record = meal.Answer(), meal.Record
	}
	return card, err
}

func invalidFrom(err error) error {
	if errors.Is(err, tasksclient.ErrRejected) {
		return fmt.Errorf("%w: %v", models.ErrInvalid, err)
	}
	return err
}

func (a *App) FormByID(ctx context.Context, chatID int64, id uuid.UUID) (models.FormCard, error) {
	cards, err := a.formCards(ctx, chatID, []uuid.UUID{id})
	if err != nil {
		return models.FormCard{}, err
	}
	card, ok := cards[id]
	if !ok {
		return models.FormCard{}, ErrNotFound
	}
	return *card, nil
}

func (a *App) formCards(ctx context.Context, chatID int64, ids []uuid.UUID) (map[uuid.UUID]*models.FormCard, error) {
	out := map[uuid.UUID]*models.FormCard{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []models.Form
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND id IN ?", chatID, ids).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("формы: %w", err)
	}
	for _, row := range rows {
		form, err := forms.Load(row.Kind, row.State)
		if err != nil {
			a.Log.Warn("форма не читается", zap.String("id", row.ID.String()), zap.Error(err))
			continue
		}
		card := cardOf(row, form.View())
		if meal, ok := form.(*forms.Meal); ok {
			card.Answer, card.Record = meal.Answer(), meal.Record
		}
		out[row.ID] = &card
	}
	return out, nil
}

func (a *App) attachForms(ctx context.Context, chatID int64, msgs []models.DialogMessage) {
	var ids []uuid.UUID
	for _, m := range msgs {
		if m.FormID != nil && m.Role == models.RoleAssistant {
			ids = append(ids, *m.FormID)
		}
	}
	cards, err := a.formCards(ctx, chatID, ids)
	if err != nil {
		a.Log.Warn("формы переписки", zap.Error(err))
		return
	}
	for i := range msgs {
		if msgs[i].FormID != nil && msgs[i].Role == models.RoleAssistant {
			msgs[i].Form = cards[*msgs[i].FormID]
		}
	}
}
