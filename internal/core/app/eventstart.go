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
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const (
	correlationQuestion   = "q:"
	correlationCorrection = "fix:"
	correlationNotice     = "note:"

	textAnswerWindow = 20 * time.Minute
)

var errQuestionAnswered = errors.New("вопрос уже закрыт")

// skippedOccurrence marks plan occurrences the user dropped for the day: they are not part of the real day.
var skippedOccurrence = map[string]bool{"skipped": true, "missed": true, "rescheduled": true}

func plannedOccurrences(occs []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(occs))
	for _, occ := range occs {
		if status, _ := occ["status"].(string); skippedOccurrence[status] {
			continue
		}
		out = append(out, occ)
	}
	return out
}

// eventDay builds the plan of timed events for the local day and realizes it from confirmed starts
// (event_runs) and band workouts.
func (a *App) eventDay(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localDate string, byID map[string]map[string]any, occs []map[string]any) logic.EventDay {
	dayStart, dayEnd, err := logic.LocalDayBoundsUTC(loc, localDate)
	if err != nil {
		return logic.EventDay{}
	}
	d := logic.EventDay{
		Day:      dayStart,
		Events:   logic.PlanEventsFrom(byID, plannedOccurrences(occs), nil),
		Declined: a.declinedEvents(ctx, p.ChatID, localDate),
	}
	if len(d.Events) == 0 {
		return d
	}
	workouts, err := a.healthSessions(ctx, p.ChatID, dayStart, dayEnd)
	if err != nil {
		a.Log.Warn("тренировки для фактических времён недоступны", zap.Error(err))
	}
	d.Phases = logic.RealizeEvents(logic.RealizeInput{
		Day:      dayStart,
		Events:   d.Events,
		Facts:    a.eventFacts(ctx, p.ChatID, localDate),
		Workouts: workouts,
		Now:      now,
		Grace:    time.Duration(positiveOr(a.Cfg.EventWorkoutGraceMin, 30)) * time.Minute,
	})
	return d
}

func (a *App) eventFacts(ctx context.Context, chatID int64, localDate string) []logic.EventFact {
	var runs []models.EventRun
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND local_date = ?", chatID, localDate).
		Order("started_at").Find(&runs).Error; err != nil {
		a.Log.Warn("фактические старты событий недоступны", zap.Error(err))
		return nil
	}
	out := make([]logic.EventFact, 0, len(runs))
	for _, r := range runs {
		out = append(out, logic.EventFact{TaskID: r.TaskID, Start: r.StartedAt, End: r.EndedAt})
	}
	return out
}

func (a *App) dayQuestions(ctx context.Context, chatID int64, localDate string) []models.BotQuestion {
	var qs []models.BotQuestion
	if err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND kind = ? AND local_date = ?", chatID, models.QuestionEventStart, localDate).
		Order("asked_at").Find(&qs).Error; err != nil {
		a.Log.Warn("вопросы бота недоступны", zap.Error(err))
		return nil
	}
	return qs
}

// declinedEvents are events whose latest answered start question got "no" and none got "yes".
func (a *App) declinedEvents(ctx context.Context, chatID int64, localDate string) map[string]bool {
	out := map[string]bool{}
	yes := map[string]bool{}
	for _, q := range a.dayQuestions(ctx, chatID, localDate) {
		if q.Answer == nil {
			continue
		}
		switch *q.Answer {
		case models.AnswerYes:
			yes[q.TaskID] = true
			delete(out, q.TaskID)
		case models.AnswerNo:
			if !yes[q.TaskID] {
				out[q.TaskID] = true
			}
		}
	}
	return out
}

// askEventStarts asks "начал собираться?" at the planned start of events that need a confirmed start
// and repeats the question while there is no "yes", up to the end of the planned window.
func (a *App) askEventStarts(ctx context.Context, p models.ChatProfile, now time.Time, localDate string, localMin int, d logic.EventDay, pendingOccs []map[string]any) {
	pending := map[string]bool{}
	for _, occ := range pendingOccs {
		if id, _ := occ["task_id"].(string); id != "" {
			pending[id] = true
		}
	}
	repeat := time.Duration(positiveOr(a.Cfg.EventStartRepeatMin, 10)) * time.Minute
	maxAsks := positiveOr(a.Cfg.EventStartMaxAsks, 6)
	var questions []models.BotQuestion
	loaded := false
	for _, e := range d.Events {
		if !e.ConfirmStart || !pending[e.TaskID] || e.DurationMin <= 0 {
			continue
		}
		if localMin < e.StartMin || localMin >= e.EndMin() || d.ChainRealized(e.TaskID) {
			continue
		}
		if !loaded {
			questions, loaded = a.dayQuestions(ctx, p.ChatID, localDate), true
		}
		asked, last, yes := 0, time.Time{}, false
		for _, q := range questions {
			if q.TaskID != e.TaskID {
				continue
			}
			asked++
			last = q.AskedAt
			if q.AnsweredAt != nil && q.AnsweredAt.After(last) {
				last = *q.AnsweredAt
			}
			if q.Answer != nil && *q.Answer == models.AnswerYes {
				yes = true
			}
		}
		if yes || asked >= maxAsks || (asked > 0 && now.Sub(last) < repeat) {
			continue
		}
		a.askEventStart(ctx, p, now, localDate, e, asked)
	}
}

func clockOf(minute int) string {
	return fmt.Sprintf("%02d:%02d", (minute/60)%24, minute%60)
}

func eventStartQuestion(e logic.PlanEvent, asked int) string {
	if asked == 0 {
		return fmt.Sprintf("Начал собираться? По плану с %s — «%s».", clockOf(e.StartMin), e.Title)
	}
	return fmt.Sprintf("Напоминаю про «%s» (по плану с %s). Уже начал собираться?", e.Title, clockOf(e.StartMin))
}

func (a *App) askEventStart(ctx context.Context, p models.ChatProfile, now time.Time, localDate string, e logic.PlanEvent, asked int) {
	q := models.BotQuestion{
		ChatID:    p.ChatID,
		Kind:      models.QuestionEventStart,
		TaskID:    e.TaskID,
		LocalDate: localDate,
		Body:      eventStartQuestion(e, asked),
		AskedAt:   now,
	}
	if err := a.DB.WithContext(ctx).Create(&q).Error; err != nil {
		a.Log.Error("вопрос о старте события", zap.Error(err))
		return
	}
	buttons := []contracts.TgButton{
		{Text: "Да, начал", Data: logic.QuestionCallback(q.ID.String(), models.AnswerYes)},
		{Text: "Ещё нет", Data: logic.QuestionCallback(q.ID.String(), models.AnswerNo)},
	}
	a.sendBotMessage(ctx, p, correlationQuestion+q.ID.String(), q.Body, nil, buttons, nil)
	a.Log.Info("вопрос о старте события", zap.String("task", e.Title), zap.Int("повтор", asked))
}

// sendBotMessage sends a message that core writes itself (no agent text) and keeps it in the dialog.
func (a *App) sendBotMessage(ctx context.Context, p models.ChatProfile, correlationID, text string, replyTo *int64, buttons []contracts.TgButton, interventionID *uuid.UUID) {
	if a.Prod == nil {
		return
	}
	if err := a.deliverBotMessage(ctx, p, correlationID, text, replyTo, buttons, interventionID); err != nil {
		a.Log.Error("отправка сообщения бота", zap.Error(err))
	}
}

// deliverBotMessage is sendBotMessage that tells the caller whether the message went out.
func (a *App) deliverBotMessage(ctx context.Context, p models.ChatProfile, correlationID, text string, replyTo *int64, buttons []contracts.TgButton, interventionID *uuid.UUID) error {
	if a.Prod == nil {
		return fmt.Errorf("нет продюсера сообщений")
	}
	msg := contracts.TgOutgoing{CorrelationID: correlationID, ChatID: p.ChatID, Text: text, ReplyToMessageID: replyTo, Buttons: buttons}
	b, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal tg outgoing: %w", err)
	}
	if err := a.Prod.Send(kafkax.TopicTgOutgoing, fmt.Sprint(p.ChatID), b); err != nil {
		return err
	}
	body := text
	if _, err := a.AppendDialogMessage(ctx, p.ChatID, models.DialogAppend{
		Role: models.RoleAssistant, Content: &body, InterventionID: interventionID,
	}); err != nil {
		a.Log.Warn("сообщение бота в диалог", zap.Error(err))
	}
	return nil
}

// HandleTgUpdate takes inline button presses. Text messages belong to the dialog agent.
func (a *App) HandleTgUpdate(ctx context.Context, value []byte) error {
	var upd contracts.TgUpdate
	if err := json.Unmarshal(value, &upd); err != nil {
		a.Log.Warn("невалидный tg update", zap.Error(err))
		return nil
	}
	if !upd.IsCallback() || upd.ChatID == 0 {
		return nil
	}
	rawID, answer, ok := logic.ParseQuestionCallback(upd.CallbackData)
	if !ok {
		return nil
	}
	id, err := uuid.Parse(rawID)
	if err != nil {
		return nil
	}
	at := upd.Date
	if at.IsZero() {
		at = time.Now().UTC()
	}
	p, err := a.ProfileByChatID(ctx, upd.ChatID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	var reply string
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var q models.BotQuestion
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND chat_id = ?", id, upd.ChatID).First(&q).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errQuestionAnswered
			}
			return fmt.Errorf("load question: %w", err)
		}
		label := "Ещё нет"
		if answer == models.AnswerYes {
			label = "Да, начал"
		}
		if err := tx.Create(&models.DialogMessage{ChatProfileID: p.ID, Role: models.RoleUser, Content: &label}).Error; err != nil {
			return fmt.Errorf("answer to dialog: %w", err)
		}
		var err error
		reply, err = a.answerQuestion(tx, p, q, answer, at, models.EventRunSourceButton)
		return err
	})
	if errors.Is(err, errQuestionAnswered) {
		return nil
	}
	if err != nil {
		return err
	}
	if reply != "" {
		msgID := upd.MessageID
		var replyTo *int64
		if msgID != 0 {
			replyTo = &msgID
		}
		a.sendBotMessage(ctx, p, correlationNotice+uuid.NewString(), reply, replyTo, nil, nil)
	}
	return nil
}

// answerQuestion records the answer and, on "yes", the realized start of the event.
func (a *App) answerQuestion(tx *gorm.DB, p models.ChatProfile, q models.BotQuestion, answer string, at time.Time, source string) (string, error) {
	if q.Answer != nil {
		return "", errQuestionAnswered
	}
	if err := tx.Model(&models.BotQuestion{}).Where("id = ? AND answer IS NULL", q.ID).
		Updates(map[string]any{"answer": answer, "answered_at": at}).Error; err != nil {
		return "", fmt.Errorf("save answer: %w", err)
	}
	title := quotedTitle(q.Body)
	if answer != models.AnswerYes {
		repeat := positiveOr(a.Cfg.EventStartRepeatMin, 10)
		return fmt.Sprintf("Понял, «%s» пока не начат. Спрошу ещё раз через %d мин.", title, repeat), nil
	}
	started, err := a.recordEventStart(tx, q.ChatID, q.TaskID, q.LocalDate, at, source)
	if err != nil {
		return "", err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		loc = time.UTC
	}
	return fmt.Sprintf("Записал: «%s» начат в %s. Напоминания подстрою под фактическое время.", title, started.In(loc).Format("15:04")), nil
}

// recordEventStart keeps one run per event and day: the first confirmed start wins.
func (a *App) recordEventStart(tx *gorm.DB, chatID int64, taskID, localDate string, at time.Time, source string) (time.Time, error) {
	var run models.EventRun
	err := tx.Where("chat_id = ? AND task_id = ? AND local_date = ?", chatID, taskID, localDate).
		Order("started_at").First(&run).Error
	if err == nil {
		return run.StartedAt, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return time.Time{}, fmt.Errorf("load event run: %w", err)
	}
	run = models.EventRun{ChatID: chatID, TaskID: taskID, LocalDate: localDate, StartedAt: at.UTC(), Source: source}
	if err := tx.Create(&run).Error; err != nil {
		return time.Time{}, fmt.Errorf("create event run: %w", err)
	}
	return run.StartedAt, nil
}

func quotedTitle(body string) string {
	_, rest, ok := strings.Cut(body, "«")
	if !ok {
		return "событие"
	}
	title, _, ok := strings.Cut(rest, "»")
	if !ok || title == "" {
		return "событие"
	}
	return title
}

// answerQuestionByText reads a short "да"/"нет" typed in reply to the start question (or right after
// it, for channels without replies) as the answer. Anything longer stays with the dialog agent.
func (a *App) answerQuestionByText(tx *gorm.DB, p models.ChatProfile, content *string, replyTo *int64) error {
	if content == nil {
		return nil
	}
	answer, ok := logic.ParseYesNo(*content)
	if !ok {
		return nil
	}
	now := time.Now().UTC()
	q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("chat_id = ? AND kind = ? AND answer IS NULL", p.ChatID, models.QuestionEventStart)
	if replyTo != nil {
		q = q.Where("telegram_message_id = ?", *replyTo)
	} else {
		q = q.Where("asked_at > ?", now.Add(-textAnswerWindow))
	}
	var question models.BotQuestion
	if err := q.Order("asked_at DESC").First(&question).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return fmt.Errorf("load question for text answer: %w", err)
	}
	if _, err := a.answerQuestion(tx, p, question, answer, now, models.EventRunSourceChat); err != nil && !errors.Is(err, errQuestionAnswered) {
		return err
	}
	return nil
}

// MarkEventStarted records a start the user reported in his own words (the dialog agent calls it).
func (a *App) MarkEventStarted(ctx context.Context, chatID int64, in models.EventStartRequest) (models.EventRun, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.EventRun{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return models.EventRun{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	now := time.Now().UTC()
	at := now
	if in.StartedAt != nil {
		if in.StartedAt.After(now) {
			return models.EventRun{}, fmt.Errorf("%w: время старта в будущем", models.ErrInvalid)
		}
		at = in.StartedAt.UTC()
	}
	localDate := logic.LocalDate(at, loc)
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		taskID, err = a.findEventByTitle(ctx, localDate, in.Title)
		if err != nil {
			return models.EventRun{}, err
		}
	}
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := a.recordEventStart(tx, chatID, taskID, localDate, at, models.EventRunSourceChat); err != nil {
			return err
		}
		return tx.Model(&models.BotQuestion{}).
			Where("chat_id = ? AND task_id = ? AND local_date = ? AND answer IS NULL", chatID, taskID, localDate).
			Updates(map[string]any{"answer": models.AnswerYes, "answered_at": now}).Error
	})
	if err != nil {
		return models.EventRun{}, err
	}
	var run models.EventRun
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND task_id = ? AND local_date = ?", chatID, taskID, localDate).
		Order("started_at").First(&run).Error; err != nil {
		return models.EventRun{}, fmt.Errorf("load event run: %w", err)
	}
	return run, nil
}

func (a *App) findEventByTitle(ctx context.Context, localDate, title string) (string, error) {
	want := strings.ToLower(strings.TrimSpace(title))
	if want == "" {
		return "", fmt.Errorf("%w: нужен task_id или название события", models.ErrInvalid)
	}
	occs, err := a.Tasks.Occurrences(ctx, localDate, localDate, "")
	if err != nil {
		return "", fmt.Errorf("задачи дня: %w", err)
	}
	var exact, partial []string
	for _, occ := range plannedOccurrences(occs) {
		task, _ := occ["task"].(map[string]any)
		id, _ := occ["task_id"].(string)
		if task == nil || id == "" {
			continue
		}
		if _, timed := task["start_time_minutes"].(float64); !timed {
			continue
		}
		name, _ := task["title"].(string)
		name = strings.ToLower(strings.TrimSpace(name))
		switch {
		case name == want:
			exact = append(exact, id)
		case strings.Contains(name, want):
			partial = append(partial, id)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) == 0 && len(partial) == 1 {
		return partial[0], nil
	}
	return "", fmt.Errorf("%w: событие %q на %s не найдено однозначно", models.ErrInvalid, title, localDate)
}

func (a *App) setQuestionMessage(ctx context.Context, correlationID string, messageID int64) error {
	id, err := uuid.Parse(strings.TrimPrefix(correlationID, correlationQuestion))
	if err != nil {
		return nil
	}
	return a.DB.WithContext(ctx).Model(&models.BotQuestion{}).
		Where("id = ? AND telegram_message_id IS NULL", id).
		Update("telegram_message_id", messageID).Error
}
