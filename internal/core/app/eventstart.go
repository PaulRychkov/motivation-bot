package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	correlationQuestion   = "q:"
	correlationCorrection = "fix:"
	correlationNotice     = "note:"

	textAnswerWindow = 20 * time.Minute

	unansweredStartAsks = 2
)

var errQuestionAnswered = errors.New("вопрос уже закрыт")

var skippedOccurrence = map[string]bool{"skipped": true, "rescheduled": true}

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

func (a *App) eventDay(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localDate string, byID map[string]map[string]any, occs []map[string]any) logic.EventDay {
	midnight, _, err := logic.LocalDayBoundsUTC(loc, localDate)
	if err != nil {
		return logic.EventDay{}
	}
	span, err := a.daySpan(ctx, p.ChatID, loc, localDate, now)
	if err != nil {
		return logic.EventDay{}
	}
	dayStart, dayEnd := span.From, span.To
	d := logic.EventDay{
		Day:       midnight,
		Span:      span,
		Events:    logic.PlanEventsFrom(byID, plannedOccurrences(occs), nil),
		Postponed: a.notYetEvents(ctx, p.ChatID, localDate),
		Declined:  map[string]bool{},
	}
	health, err := a.healthSessions(ctx, p.ChatID, dayStart.Add(-logic.HealthLookback), dayEnd)
	if err != nil {
		a.Log.Warn("тренировки для фактических времён недоступны", zap.Error(err))
		d.Incomplete = true
	}
	d.Workouts = logic.Workouts(health, dayStart, dayEnd)
	facts, cancelled, err := a.eventFacts(ctx, p.ChatID, localDate)
	if err != nil {
		a.Log.Warn("фактические старты событий недоступны", zap.Error(err))
		d.Incomplete = true
	}
	for _, f := range facts {
		delete(d.Postponed, f.TaskID)
	}
	for id := range cancelled {
		delete(d.Postponed, id)
		d.Declined[id] = true
	}
	d.CalledOff = calledOffEvents(logic.PlanEventsFrom(byID, occs, nil), occs, cancelled)
	d.Phases = logic.RealizeEvents(logic.RealizeInput{
		Day:       midnight,
		Span:      span,
		Events:    d.Events,
		Facts:     facts,
		Cancelled: cancelled,
		Workouts:  d.Workouts,
		Now:       now,
		Grace:     time.Duration(positiveOr(a.Cfg.EventWorkoutGraceMin, 30)) * time.Minute,
	})
	return d
}

func (a *App) eventFacts(ctx context.Context, chatID int64, localDate string) ([]logic.EventFact, map[string]bool, error) {
	cancelled := map[string]bool{}
	var runs []models.EventRun
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND local_date = ?", chatID, localDate).
		Order("started_at").Find(&runs).Error; err != nil {
		return nil, cancelled, err
	}
	out := make([]logic.EventFact, 0, len(runs))
	for _, r := range runs {
		if r.Cancelled {
			cancelled[r.TaskID] = true
			continue
		}
		out = append(out, logic.EventFact{TaskID: r.TaskID, Start: r.StartedAt, End: r.EndedAt, StartByPlan: r.StartByPlan, EndByPlan: r.EndByPlan})
	}
	return out, cancelled, nil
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

func calledOffEvents(events []logic.PlanEvent, occs []map[string]any, cancelled map[string]bool) map[string]bool {
	off := maps.Clone(cancelled)
	for _, occ := range occs {
		status, _ := occ["status"].(string)
		if id, _ := occ["task_id"].(string); id != "" && skippedOccurrence[status] {
			off[id] = true
		}
	}
	return logic.CalledOffChains(events, off)
}

func (a *App) notYetEvents(ctx context.Context, chatID int64, localDate string) map[string]bool {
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

func (a *App) trainingSettled(ctx context.Context, localDate string, d logic.EventDay) map[string]bool {
	if len(a.toldWorkouts(ctx, localDate)) == 0 && !slices.ContainsFunc(d.Workouts, logic.TrainingSession) {
		return nil
	}
	off := map[string]bool{}
	for _, e := range d.Events {
		if logic.SportEvent(e) {
			off[e.TaskID] = true
		}
	}
	return logic.CalledOffChains(d.Events, off)
}

func (a *App) startRepeat() time.Duration {
	return time.Duration(positiveOr(a.Cfg.EventStartRepeatMin, 10)) * time.Minute
}

func (a *App) startMaxAsks() int {
	return positiveOr(a.Cfg.EventStartMaxAsks, 6)
}

type startHistory struct {
	asked      int
	unanswered int
	last       time.Time
	yes        bool
}

func startHistoryOf(questions []models.BotQuestion, taskID string) startHistory {
	var h startHistory
	for _, q := range questions {
		if q.TaskID != taskID {
			continue
		}
		h.asked++
		h.last = q.AskedAt
		h.unanswered++
		if q.AnsweredAt != nil {
			h.unanswered = 0
			if q.AnsweredAt.After(h.last) {
				h.last = *q.AnsweredAt
			}
		}
		if q.Answer != nil && *q.Answer == models.AnswerYes {
			h.yes = true
		}
	}
	return h
}

func (h startHistory) spent(maxAsks int, resumed bool) bool {
	return h.asked >= maxAsks || (!resumed && h.unanswered >= unansweredStartAsks)
}

func pendingEvents(occs []map[string]any) map[string]bool {
	pending := map[string]bool{}
	for _, occ := range occs {
		status, _ := occ["status"].(string)
		if id, _ := occ["task_id"].(string); id != "" && (status == "" || status == "pending") {
			pending[id] = true
		}
	}
	return pending
}

func (a *App) nextStartAsks(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localDate string, d logic.EventDay, occs []map[string]any) []string {
	questions := a.dayQuestions(ctx, p.ChatID, localDate)
	if len(questions) == 0 {
		return nil
	}
	pending, trained := pendingEvents(occs), a.trainingSettled(ctx, localDate, d)
	var out []string
	for _, e := range d.Events {
		h := startHistoryOf(questions, e.TaskID)
		if h.asked == 0 || h.yes || !pending[e.TaskID] || trained[e.TaskID] || d.ChainRealized(e.TaskID) || d.CalledOff[e.TaskID] {
			continue
		}
		end := d.Day.Add(time.Duration(e.EndMin()) * time.Minute)
		next := h.last.Add(a.startRepeat())
		put, deferred := a.snoozed(ctx, p.ChatID, localDate, e.TaskID)
		if deferred {
			if until := put.Until.Add(a.startRepeat()); until.After(end) {
				end = until
			}
			if put.Until.After(h.last) {
				next = put.Until
			}
		}
		if !now.Before(end) {
			continue
		}
		if h.spent(a.startMaxAsks(), deferred && put.Until.After(h.last)) || !next.Before(end) {
			out = append(out, "Вопрос «начал собираться?» про «"+e.Title+"» сегодня больше не придёт")
			continue
		}
		line := "Вопрос «начал собираться?» про «" + e.Title + "» придёт снова в " + next.In(loc).Format("15:04") + ", если он не начнёт и не откажется раньше"
		if deferred && put.Until.After(h.last) {
			line += ". Он отложил: скажи ему это время, если ещё не сказал"
		}
		out = append(out, line)
	}
	return out
}

func (a *App) askEventStarts(ctx context.Context, p models.ChatProfile, now time.Time, localDate string, localMin int, d logic.EventDay, dayOccs []map[string]any) {
	pending, repeat, maxAsks := pendingEvents(dayOccs), a.startRepeat(), a.startMaxAsks()
	var questions []models.BotQuestion
	var trained map[string]bool
	loaded := false
	for _, e := range d.Events {
		if !e.ConfirmStart || !pending[e.TaskID] || e.DurationMin <= 0 {
			continue
		}
		put, deferred := a.snoozed(ctx, p.ChatID, localDate, e.TaskID)
		endMin := e.EndMin()
		if deferred {
			endMin = max(endMin, logic.LocalMinutes(put.Until, a.location(p))+int(repeat/time.Minute))
		}
		if localMin < e.StartMin || localMin >= endMin || d.ChainRealized(e.TaskID) || d.CalledOff[e.TaskID] {
			continue
		}
		if deferred && now.Before(put.Until) {
			a.holdBack(ctx, p, a.location(p), kindEventStart, "Не спросил про «"+e.Title+"»", "ты просил подождать")
			continue
		}
		if !loaded {
			questions, loaded = a.dayQuestions(ctx, p.ChatID, localDate), true
			trained = a.trainingSettled(ctx, localDate, d)
		}
		if trained[e.TaskID] {
			continue
		}
		h := startHistoryOf(questions, e.TaskID)
		resumed := deferred && put.Until.After(h.last)
		if h.yes || h.spent(maxAsks, resumed) || (!resumed && h.asked > 0 && now.Sub(h.last) < repeat) {
			continue
		}
		loc := a.location(p)
		if h.unanswered > 0 {
			if seen := a.presence(ctx, p.ChatID, loc, now); seen.Tracked && !seen.LastSign.After(h.last) {
				continue
			}
		}
		if reason := a.writeHold(ctx, heedingHisRequest(p, resumed && put.Asked), loc, now, logic.TopicEventQuestion); reason != "" {
			a.holdBack(ctx, p, loc, kindEventStart, "Не спросил про «"+e.Title+"»", reason)
			continue
		}
		a.askEventStart(ctx, p, now, localDate, startAsk{
			event: e, asked: h.asked, left: endMin - localMin,
			unanswered: h.unanswered, final: h.asked+1 >= maxAsks || h.unanswered+1 >= unansweredStartAsks,
		})
	}
}

func clockOf(minute int) string {
	return fmt.Sprintf("%02d:%02d", (minute/60)%24, minute%60)
}

type startAsk struct {
	event      logic.PlanEvent
	asked      int
	unanswered int
	left       int
	final      bool
}

func (q startAsk) text() string {
	if q.asked == 0 {
		return fmt.Sprintf("Начал собираться? По плану с %s — «%s».", clockOf(q.event.StartMin), q.event.Title)
	}
	before := "ты ещё не начинал"
	if q.unanswered > 0 {
		before = "ты не ответил"
	}
	text := fmt.Sprintf("«%s»: %s, по плану осталось %s. Уже начал?", q.event.Title, before, logic.DurationText(q.left))
	if q.final {
		text += " Больше сегодня не спрошу."
	}
	return text
}

func (a *App) askEventStart(ctx context.Context, p models.ChatProfile, now time.Time, localDate string, ask startAsk) {
	e := ask.event
	q := models.BotQuestion{
		ChatID:    p.ChatID,
		Kind:      models.QuestionEventStart,
		TaskID:    e.TaskID,
		LocalDate: localDate,
		Body:      ask.text(),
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
	runID := uuid.New()
	a.askQuestion(ctx, p, q, buttons, &runID)
	a.recordRun(ctx, models.AgentRun{ID: runID, ChatID: p.ChatID, Thread: models.ThreadWatch, Kind: kindEventStart, Title: "Спросил, начал ли ты собираться на «" + e.Title + "»"},
		models.RunFinish{Status: models.RunDone, Result: q.Body})
	a.Log.Info("вопрос о старте события", zap.String("task", e.Title), zap.Int("повтор", ask.asked))
}

func (a *App) askQuestion(ctx context.Context, p models.ChatProfile, q models.BotQuestion, buttons []contracts.TgButton, runID *uuid.UUID) {
	if a.Prod == nil {
		return
	}
	msg, err := a.post(ctx, p, post{Correlation: correlationQuestion + q.ID.String(), Text: q.Body, Buttons: buttons, RunID: runID})
	if err != nil {
		a.Log.Error("отправка вопроса", zap.Error(err))
		return
	}
	if err := a.DB.WithContext(ctx).Model(&models.BotQuestion{}).Where("id = ?", q.ID).Update("dialog_message_id", msg.ID).Error; err != nil {
		a.Log.Error("сообщение вопроса", zap.Error(err))
	}
}

func (a *App) sendBotMessage(ctx context.Context, p models.ChatProfile, correlationID, text string, replyTo *int64, buttons []contracts.TgButton, interventionID, runID *uuid.UUID) {
	if a.Prod == nil {
		return
	}
	if err := a.deliverBotMessage(ctx, p, correlationID, text, replyTo, buttons, interventionID, runID); err != nil {
		a.Log.Error("отправка сообщения бота", zap.Error(err))
	}
}

func (a *App) deliverBotMessage(ctx context.Context, p models.ChatProfile, correlationID, text string, replyTo *int64, buttons []contracts.TgButton, interventionID, runID *uuid.UUID) error {
	if a.Prod == nil {
		return fmt.Errorf("нет продюсера сообщений")
	}
	_, err := a.post(ctx, p, post{Correlation: correlationID, Text: text, ReplyTo: replyTo, Buttons: buttons, InterventionID: interventionID, RunID: runID})
	return err
}

func (a *App) HandleTgUpdate(ctx context.Context, value []byte) error {
	var upd contracts.TgUpdate
	if err := json.Unmarshal(value, &upd); err != nil {
		a.Log.Warn("невалидный tg update", zap.Error(err))
		return nil
	}
	if upd.ChatID != 0 && upd.Channel != contracts.ChannelApp {
		a.noteTelegramOpen(ctx, upd.ChatID)
	}
	if !upd.IsCallback() || upd.ChatID == 0 {
		return nil
	}
	if mine, err := a.pressFromTelegram(ctx, upd); mine {
		return err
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
	var pressed models.DialogMessage
	var said models.DialogAppend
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
		var err error
		if reply, err = a.answerQuestion(tx, p, q, answer, at, models.EventRunSourceButton); err != nil {
			return err
		}
		said = models.DialogAppend{Role: models.RoleUser, Content: &label, Origin: models.OriginButton, FromApp: upd.Channel == contracts.ChannelApp}
		pressed, err = a.writeMessage(tx, p, said)
		return err
	})
	fromApp := upd.Channel == contracts.ChannelApp
	if errors.Is(err, errQuestionAnswered) {
		a.dropButtons(ctx, p, rawID, fromApp)
		return nil
	}
	if err != nil {
		return err
	}
	a.announceMessage(ctx, p, pressed, said)
	a.dropButtons(ctx, p, rawID, fromApp)
	if reply != "" {
		msgID := upd.MessageID
		var replyTo *int64
		if msgID != 0 {
			replyTo = &msgID
		}
		a.sendBotMessage(ctx, p, correlationNotice+uuid.NewString(), reply, replyTo, nil, nil, nil)
	}
	return nil
}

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
		var asked int64
		if err := tx.Model(&models.BotQuestion{}).
			Where("chat_id = ? AND kind = ? AND task_id = ? AND local_date = ?", q.ChatID, q.Kind, q.TaskID, q.LocalDate).
			Count(&asked).Error; err != nil {
			return "", fmt.Errorf("count questions: %w", err)
		}
		if int(asked) >= a.startMaxAsks() {
			return fmt.Sprintf("Понял, «%s» пока не начат. Больше сегодня не спрошу.", title), nil
		}
		return fmt.Sprintf("Понял, «%s» пока не начат. Спрошу ещё раз через %d мин, если время дела не выйдет.", title, int(a.startRepeat()/time.Minute)), nil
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

func (a *App) recordEventStart(tx *gorm.DB, chatID int64, taskID, localDate string, at time.Time, source string) (time.Time, error) {
	run, found, err := loadEventRun(tx, chatID, taskID, localDate)
	if err != nil {
		return time.Time{}, err
	}
	if found && !run.Cancelled {
		return run.StartedAt, nil
	}
	run.StartedAt, run.EndedAt, run.Cancelled, run.Source = at.UTC(), nil, false, source
	run.StartByPlan, run.EndByPlan = false, false
	if err := tx.Save(&run).Error; err != nil {
		return time.Time{}, fmt.Errorf("save event run: %w", err)
	}
	return run.StartedAt, nil
}

func loadEventRun(tx *gorm.DB, chatID int64, taskID, localDate string) (models.EventRun, bool, error) {
	var run models.EventRun
	err := tx.Where("chat_id = ? AND task_id = ? AND local_date = ?", chatID, taskID, localDate).
		Order("started_at").First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.EventRun{ID: uuid.New(), ChatID: chatID, TaskID: taskID, LocalDate: localDate}, false, nil
	}
	if err != nil {
		return models.EventRun{}, false, fmt.Errorf("load event run: %w", err)
	}
	return run, true, nil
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

type replyRef struct {
	message  *uuid.UUID
	telegram *int64
}

func (r replyRef) question(q *gorm.DB, now time.Time) *gorm.DB {
	switch {
	case r.message != nil && r.telegram != nil:
		return q.Where("(dialog_message_id = ? OR telegram_message_id = ?)", *r.message, *r.telegram)
	case r.message != nil:
		return q.Where("dialog_message_id = ?", *r.message)
	case r.telegram != nil:
		return q.Where("telegram_message_id = ?", *r.telegram)
	}
	return q.Where("asked_at > ?", now.Add(-textAnswerWindow))
}

func (a *App) refuseEvent(tx *gorm.DB, p models.ChatProfile, target replyRef) error {
	now := time.Now().UTC()
	q := target.question(tx.Where("chat_id = ? AND kind = ?", p.ChatID, models.QuestionEventStart), now)
	var question models.BotQuestion
	if err := q.Order("asked_at DESC").First(&question).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return fmt.Errorf("load question for refusal: %w", err)
	}
	if err := tx.Model(&models.BotQuestion{}).Where("chat_id = ? AND task_id = ? AND local_date = ? AND answer IS NULL", p.ChatID, question.TaskID, question.LocalDate).
		Updates(map[string]any{"answer": models.AnswerNo, "answered_at": now}).Error; err != nil {
		return fmt.Errorf("save refusal: %w", err)
	}
	run, _, err := loadEventRun(tx, p.ChatID, question.TaskID, question.LocalDate)
	if err != nil {
		return err
	}
	run.StartedAt, run.EndedAt, run.Cancelled, run.Source = now, nil, true, models.EventRunSourceChat
	run.StartByPlan, run.EndByPlan = false, false
	if err := tx.Save(&run).Error; err != nil {
		return fmt.Errorf("save cancelled event run: %w", err)
	}
	return nil
}

func (a *App) answerQuestionByText(tx *gorm.DB, p models.ChatProfile, content *string, target replyRef) error {
	if content == nil {
		return nil
	}
	if logic.ParseRefusal(*content) {
		return a.refuseEvent(tx, p, target)
	}
	answer, ok := logic.ParseYesNo(*content)
	if !ok {
		return nil
	}
	now := time.Now().UTC()
	q := target.question(tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("chat_id = ? AND kind = ? AND answer IS NULL", p.ChatID, models.QuestionEventStart), now)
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
	for _, t := range []*time.Time{in.EndedAt, in.StartedAt} {
		if t == nil {
			continue
		}
		if t.After(now) {
			return models.EventRun{}, fmt.Errorf("%w: время события в будущем", models.ErrInvalid)
		}
		at = t.UTC()
	}
	if in.StartedAt != nil && in.EndedAt != nil && !in.EndedAt.After(*in.StartedAt) {
		return models.EventRun{}, fmt.Errorf("%w: конец события раньше начала", models.ErrInvalid)
	}
	localDate := a.dayAt(ctx, chatID, loc, at, now).Date
	day, event, err := a.reportedEvent(ctx, p, loc, now, localDate, in)
	if err != nil {
		return models.EventRun{}, err
	}
	var run models.EventRun
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, found, err := loadEventRun(tx, chatID, event.TaskID, localDate)
		if err != nil {
			return err
		}
		run = current
		known := found && !current.Cancelled
		if in.Finished && in.JustNow && current.StartByPlan && current.EndByPlan {
			known = false
		}
		unnamed := !in.Cancelled && in.StartedAt == nil && in.EndedAt == nil
		likely, placed := day.LikelySpan(event, now)
		placed = placed && unnamed && !known && !in.JustNow
		if in.Finished && in.EndedAt == nil && !in.Cancelled && !placed && (!known || current.EndedAt == nil) {
			in.EndedAt = &now
		}
		applyReport(&run, known, in, at, day, event)
		if placed {
			takeSpan(&run, likely)
		}
		if err := tx.Save(&run).Error; err != nil {
			return fmt.Errorf("save event run: %w", err)
		}
		answer := models.AnswerYes
		if in.Cancelled {
			answer = models.AnswerNo
		}
		return tx.Model(&models.BotQuestion{}).
			Where("chat_id = ? AND task_id = ? AND local_date = ? AND answer IS NULL", chatID, event.TaskID, localDate).
			Updates(map[string]any{"answer": answer, "answered_at": now}).Error
	})
	return run, err
}

func applyReport(run *models.EventRun, known bool, in models.EventStartRequest, at time.Time, day logic.EventDay, event logic.PlanEvent) {
	run.Source = models.EventRunSourceChat
	run.Cancelled = in.Cancelled
	if in.Cancelled {
		run.StartedAt, run.EndedAt = at, nil
		run.StartByPlan, run.EndByPlan = false, false
		return
	}
	switch {
	case in.StartedAt != nil:
		run.StartedAt, run.StartByPlan = in.StartedAt.UTC(), false
	case in.EndedAt != nil && (!known || !run.StartedAt.Before(*in.EndedAt)):
		start, measured := day.StartBefore(event, in.EndedAt.UTC())
		run.StartedAt, run.StartByPlan = start, !measured
	case !known:
		run.StartedAt, run.StartByPlan = at, false
	}
	switch {
	case in.EndedAt != nil:
		end := in.EndedAt.UTC()
		run.EndedAt, run.EndByPlan = &end, false
	case !known || (run.EndedAt != nil && !run.EndedAt.After(run.StartedAt)):
		run.EndedAt, run.EndByPlan = nil, false
	}
}

func takeSpan(run *models.EventRun, span logic.RealizedPhase) {
	end, assumed := span.End.UTC(), span.Source != logic.PhaseSourceWorkout
	run.StartedAt, run.EndedAt = span.Start.UTC(), &end
	run.StartByPlan, run.EndByPlan = assumed, assumed
}

func (a *App) reportedEvent(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localDate string, in models.EventStartRequest) (logic.EventDay, logic.PlanEvent, error) {
	occs, err := a.Tasks.Occurrences(ctx, localDate, localDate, "")
	if err != nil {
		if id := strings.TrimSpace(in.TaskID); id != "" {
			return logic.EventDay{}, logic.PlanEvent{TaskID: id}, nil
		}
		return logic.EventDay{}, logic.PlanEvent{}, fmt.Errorf("задачи дня: %w", err)
	}
	byID, planOccs := occurrencePlan(occs)
	day := a.eventDay(ctx, p, loc, now, localDate, byID, planOccs)
	event, ok := day.FindEvent(strings.TrimSpace(in.TaskID), in.Title)
	if !ok {
		if len(day.Events) == 0 {
			return day, event, fmt.Errorf("%w: событие %q на %s не найдено: в плане этого дня событий нет, отмечать нечего. Расписание ради этого не меняй", models.ErrInvalid, strings.TrimSpace(in.TaskID+" "+in.Title), localDate)
		}
		titles := make([]string, 0, len(day.Events))
		for _, e := range day.Events {
			titles = append(titles, "«"+e.Title+"»")
		}
		return day, event, fmt.Errorf("%w: событие %q на %s не найдено однозначно, есть: %s", models.ErrInvalid, strings.TrimSpace(in.TaskID+" "+in.Title), localDate, strings.Join(titles, ", "))
	}
	return day, event, nil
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
