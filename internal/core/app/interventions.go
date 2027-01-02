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
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

var errWriteHeld = errors.New("сообщение придержано")

type createParams struct {
	LocalDate      string
	Kind           string
	TriggeredBy    string
	TaskSource     *string
	TaskExternalID *string
	TargetDate     *string
	Stage          *string
	Body           string
	Context        map[string]any
}

func (p createParams) topic() string {
	reason, _ := p.Context["reason"].(string)
	return logic.MessageTopic(p.Kind, reason, p.Stage != nil)
}

func interventionTopic(iv models.Intervention) string {
	if iv.Topic != "" {
		return iv.Topic
	}
	return logic.MessageTopic(iv.Kind, "", iv.Stage != nil)
}

func (a *App) createIntervention(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, params createParams) (*models.Intervention, error) {
	localDate := logic.LocalDate(now, loc)
	if params.LocalDate != "" {
		localDate = params.LocalDate
	}
	topic := params.topic()
	if reason := a.writeHold(ctx, heedingHisRequest(p, askedByHim(params.Stage)), loc, now, topic); reason != "" {
		a.heldBack(ctx, p, loc, params, reason)
		return nil, nil
	}
	if params.Kind == models.KindFreePing {
		used, err := a.freePingsUsedToday(a.DB.WithContext(ctx), p, loc, now)
		if err != nil {
			return nil, err
		}
		if !logic.FreePingAllowed(used, p.FreePingDailyBudget) {
			a.Log.Info("бюджет free_ping исчерпан", zap.Int64("chat_id", p.ChatID))
			a.heldBack(ctx, p, loc, params, "дневной лимит пингов исчерпан")
			return nil, nil
		}
	}
	if params.TaskSource != nil && *params.TaskSource == models.SourceTasks &&
		params.TaskExternalID != nil && params.TargetDate != nil &&
		a.isSuppressed(ctx, *params.TaskExternalID, *params.TargetDate) {
		a.Log.Info("пинг подавлен: задача осознанно пропущена на эту дату",
			zap.String("task_id", *params.TaskExternalID), zap.String("date", *params.TargetDate))
		a.heldBack(ctx, p, loc, params, "задача осознанно пропущена на эту дату")
		return nil, nil
	}

	ld, err := models.ParseDate(localDate)
	if err != nil {
		return nil, err
	}
	body := params.Body
	if body == "" {
		body = texts.Fallback(params.Kind, params.Context)
	}
	iv := models.Intervention{
		ChatProfileID:  p.ID,
		Kind:           params.Kind,
		TriggeredBy:    params.TriggeredBy,
		TaskSource:     params.TaskSource,
		TaskExternalID: params.TaskExternalID,
		Body:           body,
		Tone:           p.DefaultTone,
		SentAt:         now,
		WindowEndsAt:   logic.WindowEnd(params.Kind, now, loc, localDate, p.EveningReviewMin, params.TargetDate),
		Stage:          params.Stage,
		Topic:          topic,
		Outcome:        models.OutcomePending,
		Evidence:       datatypes.JSON("[]"),
		LocalDate:      ld,
	}
	if params.TargetDate != nil {
		td, err := models.ParseDate(*params.TargetDate)
		if err != nil {
			return nil, err
		}
		iv.TargetDate = &td
	}
	if err := a.DB.WithContext(ctx).Create(&iv).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			a.heldBack(ctx, p, loc, params, "уже отправлял")
			return nil, nil
		}
		return nil, fmt.Errorf("create intervention: %w", err)
	}

	reqCtx := params.Context
	if reqCtx == nil {
		reqCtx = map[string]any{}
	}
	reqCtx["chat_id"] = p.ChatID
	reqCtx["tone"] = p.DefaultTone
	reqCtx["local_date"] = localDate
	if p.Persona != nil {
		reqCtx["persona"] = *p.Persona
	}
	a.requestAgentText(iv, reqCtx)
	return &iv, nil
}

func (a *App) heldBack(ctx context.Context, p models.ChatProfile, loc *time.Location, params createParams, reason string) {
	why, _ := params.Context["reason"].(string)
	task, _ := params.Context["task_title"].(string)
	title := "Не отправил «" + texts.MessageTitle(params.Kind, why, task) + "»: " + reason
	a.skipped(ctx, p.ChatID, loc, models.KindThread(params.Kind), kindHeld, title)
}

func (a *App) CreateAgentIntervention(ctx context.Context, in models.AgentInterventionRequest) (*models.Intervention, error) {
	if in.Kind != models.KindFreePing && in.Kind != models.KindQuestion {
		return nil, fmt.Errorf("kind должен быть free_ping или question, получено %q", in.Kind)
	}
	if (in.TaskSource == nil) != (in.TaskExternalID == nil) {
		return nil, fmt.Errorf("task_source и task_external_id задаются только парой")
	}
	if in.TargetDate != nil {
		if _, err := models.ParseDate(*in.TargetDate); err != nil {
			return nil, err
		}
	}
	p, err := a.ProfileByChatID(ctx, in.ChatID)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return nil, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	return a.createIntervention(ctx, p, loc, time.Now().UTC(), createParams{
		Kind:           in.Kind,
		TriggeredBy:    models.TriggerAgent,
		TaskSource:     in.TaskSource,
		TaskExternalID: in.TaskExternalID,
		TargetDate:     in.TargetDate,
		Context:        in.Context,
	})
}

func (a *App) requestAgentText(iv models.Intervention, reqCtx map[string]any) {
	req := contracts.AgentRequest{CorrelationID: iv.ID.String(), Kind: iv.Kind, Context: reqCtx}
	b, err := json.Marshal(req)
	if err != nil {
		a.Log.Error("marshal agent request", zap.Error(err))
		return
	}
	if err := a.Prod.Send(kafkax.TopicAgentRequests, iv.ID.String(), b); err != nil {
		a.Log.Warn("не удалось запросить текст у агента, останется фолбэк", zap.Error(err))
	}
}

func (a *App) HandleAgentResponse(ctx context.Context, value []byte) error {
	var resp contracts.AgentResponse
	if err := json.Unmarshal(value, &resp); err != nil {
		return fmt.Errorf("parse agent response: %w", err)
	}
	id, err := uuid.Parse(resp.CorrelationID)
	if err != nil {
		return nil
	}
	var iv models.Intervention
	if err := a.DB.WithContext(ctx).Where("id = ?", id).First(&iv).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return fmt.Errorf("load intervention: %w", err)
	}
	if iv.TelegramMessageID != nil {
		return nil
	}
	if reason := strings.TrimSpace(resp.Withheld); reason != "" {
		return a.withhold(ctx, iv, reason, resp.RunID)
	}
	updates := map[string]any{"updated_at": time.Now().UTC()}
	if text := strings.TrimSpace(resp.Text); text != "" {
		updates["body"] = text
		iv.Body = text
	}
	if resp.Tone != "" && logic.ValidTone(resp.Tone) {
		updates["tone"] = resp.Tone
		iv.Tone = resp.Tone
	}
	if err := a.DB.WithContext(ctx).Model(&models.Intervention{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return fmt.Errorf("update intervention body: %w", err)
	}
	var runID *uuid.UUID
	if id, err := uuid.Parse(resp.RunID); err == nil {
		runID = &id
	}
	if err := a.sendIntervention(ctx, iv, runID); !errors.Is(err, errWriteHeld) {
		return err
	}
	return nil
}

func (a *App) withhold(ctx context.Context, iv models.Intervention, reason, runID string) error {
	now := time.Now().UTC()
	if _, err := uuid.Parse(runID); err != nil {
		var p models.ChatProfile
		if a.DB.WithContext(ctx).Where("id = ?", iv.ChatProfileID).First(&p).Error == nil {
			a.skipped(ctx, p.ChatID, nil, models.KindThread(iv.Kind), kindWithheld, "Не написал «"+texts.KindTitle(iv.Kind)+"»: "+reason)
		}
	}
	evidence, err := appendEvidence(iv.Evidence, map[string]any{"type": "withheld", "reason": reason, "at": now.Format(time.RFC3339)})
	if err != nil {
		return err
	}
	a.Log.Info("бот решил не писать", zap.String("kind", iv.Kind), zap.String("причина", reason))
	return a.DB.WithContext(ctx).Model(&models.Intervention{}).Where("id = ?", iv.ID).Updates(map[string]any{
		"outcome": models.OutcomeIgnored, "outcome_at": now, "updated_at": now, "evidence": evidence,
	}).Error
}

func (a *App) sendIntervention(ctx context.Context, iv models.Intervention, runID *uuid.UUID) error {
	var p models.ChatProfile
	if err := a.DB.WithContext(ctx).Where("id = ?", iv.ChatProfileID).First(&p).Error; err != nil {
		return fmt.Errorf("load profile: %w", err)
	}
	loc := a.location(p)
	shown, err := a.shownInDialog(ctx, iv.ID)
	if err != nil {
		return err
	}
	if reason := a.writeHold(ctx, heedingHisRequest(p, askedByHim(iv.Stage)), loc, time.Now().UTC(), interventionTopic(iv)); reason != "" {
		if shown == nil {
			a.skipped(ctx, p.ChatID, loc, models.KindThread(iv.Kind), kindHeld, "Не отправил «"+texts.KindTitle(iv.Kind)+"»: "+reason)
		}
		return errWriteHeld
	}
	ivID := iv.ID
	if shown != nil {
		if err := a.sendTelegram(contracts.TgOutgoing{
			CorrelationID: iv.ID.String(), ChatID: p.ChatID, Text: shown.Text(), ReplyToMessageID: a.replyTarget(ctx, iv), DialogID: shown.ID.String(),
		}); err != nil {
			return fmt.Errorf("resend intervention: %w", err)
		}
		return nil
	}
	if _, err := a.post(ctx, p, post{
		Correlation: iv.ID.String(), Text: iv.Body, ReplyTo: a.replyTarget(ctx, iv), InterventionID: &ivID, RunID: runID,
	}); err != nil {
		return fmt.Errorf("send intervention: %w", err)
	}
	return nil
}

func (a *App) shownInDialog(ctx context.Context, intervention uuid.UUID) (*models.DialogMessage, error) {
	var shown []models.DialogMessage
	if err := a.DB.WithContext(ctx).Where("intervention_id = ? AND role = ? AND deleted_at IS NULL", intervention, models.RoleAssistant).
		Order("created_at").Limit(1).Find(&shown).Error; err != nil {
		return nil, fmt.Errorf("сообщение интервенции: %w", err)
	}
	if len(shown) == 0 {
		return nil, nil
	}
	return &shown[0], nil
}

func (a *App) replyTarget(ctx context.Context, iv models.Intervention) *int64 {
	switch iv.Kind {
	case models.KindEveningReview:
		var morning models.Intervention
		err := a.DB.WithContext(ctx).
			Where("chat_profile_id = ? AND kind = ? AND local_date = ?", iv.ChatProfileID, models.KindMorningPlan, iv.LocalDate).
			First(&morning).Error
		if err == nil && morning.TelegramMessageID != nil {
			return morning.TelegramMessageID
		}
	case models.KindPraise:
		if iv.TaskSource == nil {
			return nil
		}
		var reminder models.Intervention
		err := a.DB.WithContext(ctx).
			Where("chat_profile_id = ? AND kind = ? AND task_source = ? AND task_external_id = ?",
				iv.ChatProfileID, models.KindDeadlineReminder, *iv.TaskSource, *iv.TaskExternalID).
			Order("sent_at DESC").First(&reminder).Error
		if err == nil && reminder.TelegramMessageID != nil {
			return reminder.TelegramMessageID
		}
	}
	return nil
}

func (a *App) HandleTgSent(ctx context.Context, value []byte) error {
	var sent contracts.TgSent
	if err := json.Unmarshal(value, &sent); err != nil {
		return fmt.Errorf("parse tg sent: %w", err)
	}
	if sent.Blocked {
		return a.noteTelegramBlocked(ctx, sent.ChatID)
	}
	a.delivered(ctx, sent)
	if strings.HasPrefix(sent.CorrelationID, correlationQuestion) {
		return a.setQuestionMessage(ctx, sent.CorrelationID, sent.MessageID)
	}
	id, err := uuid.Parse(sent.CorrelationID)
	if err != nil {
		return nil
	}
	return a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var iv models.Intervention
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", id).First(&iv).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("load intervention: %w", err)
		}
		if iv.TelegramMessageID != nil {
			return nil
		}
		if err := tx.Model(&models.Intervention{}).Where("id = ?", id).
			Updates(map[string]any{"telegram_message_id": sent.MessageID, "updated_at": time.Now().UTC()}).Error; err != nil {
			return fmt.Errorf("set telegram message id: %w", err)
		}
		var p models.ChatProfile
		if err := tx.Where("id = ?", iv.ChatProfileID).First(&p).Error; err != nil {
			return fmt.Errorf("load profile: %w", err)
		}
		payload := map[string]any{
			"intervention_id": iv.ID.String(),
			"chat_id":         p.ChatID,
			"kind":            iv.Kind,
			"triggered_by":    iv.TriggeredBy,
			"tone":            iv.Tone,
			"task":            taskPayload(iv),
			"target_date":     datePayload(iv.TargetDate),
			"sent_at":         iv.SentAt.Format(time.RFC3339),
			"window_ends_at":  iv.WindowEndsAt.Format(time.RFC3339),
		}
		return a.emitOutbox(tx, "intervention.sent", iv.ID, payload)
	})
}

func (a *App) emitActivationDetected(tx *gorm.DB, iv models.Intervention, outcome string, now time.Time) error {
	var evidence []any
	if len(iv.Evidence) > 0 {
		_ = json.Unmarshal(iv.Evidence, &evidence)
	}
	payload := map[string]any{
		"intervention_id": iv.ID.String(),
		"kind":            iv.Kind,
		"outcome":         outcome,
		"task":            taskPayload(iv),
		"evidence":        evidence,
		"detected_at":     now.Format(time.RFC3339),
	}
	return a.emitOutbox(tx, "activation.detected", iv.ID, payload)
}

func (a *App) emitOutbox(tx *gorm.DB, eventType string, aggregateID uuid.UUID, payload map[string]any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal outbox payload: %w", err)
	}
	ev := models.OutboxEvent{
		EventType:     eventType,
		AggregateType: "intervention",
		AggregateID:   aggregateID,
		Payload:       datatypes.JSON(b),
	}
	if err := tx.Create(&ev).Error; err != nil {
		return fmt.Errorf("create outbox event: %w", err)
	}
	return nil
}

func taskPayload(iv models.Intervention) any {
	if iv.TaskSource == nil || iv.TaskExternalID == nil {
		return nil
	}
	return map[string]any{"source": *iv.TaskSource, "external_id": *iv.TaskExternalID}
}

func datePayload(d *models.Date) any {
	if d == nil {
		return nil
	}
	return d.String()
}
