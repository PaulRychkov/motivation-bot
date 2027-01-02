package run

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	stepsPerAttempt = 14
	outputForModel  = 12000
	inputKept       = 6000
	draftKept       = 1500
	ordersRecalled  = 25
	saidInAppraisal = 12
	saidBefore      = 40 * time.Hour
	repliesCompared = 6
	sameTalk        = 30 * time.Minute
	keptEnough      = 0.6
	draftsRewritten = 1
	draftsArgued    = 2

	stillUnanswered = "[ответа на эти слова ещё не было]\n"
	dataCame        = "[На эти слова ты уже ответил, но не хватило данных: %s. Они дошли только что. Напиши одно короткое сообщение: о каком вопросе речь и то, чего тогда не хватило. Сказанное раньше не повторяй, о том, чего нет и сейчас, не пиши. Если на вопрос эти данные ничего нового не дают, ответь одной строкой «НЕ ПИСАТЬ: причина».]\n"
	questionDraft   = "(вопрос кнопками) "
	doneWord        = "готово"

	notDoneText  = "Не вышло: %s."
	doneList     = "Сделано: %s."
	nothingReady = "Верного ответа на это у меня пока нет: ни один вариант не прошёл проверку по твоим данным."
)

var (
	aboutHim    = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:его|ему|он|нему|павл\p{L}*|помощник\p{L}*|черновик\p{L}*|игнор\p{L}*)(?:$|[^\p{L}])`)
	aboutPhotos = regexp.MustCompile(`(?i)фото|снимк|скрин|картинк`)
)

var awaitedData = map[string]string{
	models.AwaitsBand:  "сна и тренировок с браслета",
	models.AwaitsPhone: "экрана и приложений телефона",
}

var showing = map[string]bool{tools.ChoiceTool: true, "show_dishes": true, "show_workout_form": true}

type turn struct {
	service *Service
	attempt *attempt
	keeper  *gate.Keeper
	known   knowledge
	model   string
	reply   reply
	shown   bool
	best    *gate.Ruling
	held    int
}

func (s *Service) fulfil(ctx context.Context, a *attempt) (reply, error) {
	loc := location(a.profile.Timezone)
	history, recent := s.dialogBefore(ctx, a), s.turnsBefore(ctx, a)
	s.lookAtNew(ctx, a)
	known := s.knownNow(ctx, a, toldAt(a.order, history).In(loc))

	engine := *s.Engine
	engine.MaxIterations, engine.MaxToolOutput = max(engine.MaxIterations, stepsPerAttempt), outputForModel
	if a.order.Attempts%2 == 1 && s.Cfg.LLMFallbackModel != "" {
		engine.Model = s.Cfg.LLMFallbackModel
	}
	t := &turn{service: s, attempt: a, model: engine.Model, known: known}
	t.keeper = &gate.Keeper{
		Ask: t.ask, Model: s.Cfg.LLMCheckModel, Prompt: s.Prompts.Get("judge"),
		Order: a.order, Dialog: transcript.ForCheck(history, loc), State: known.text, Before: calledBefore(recent), Replied: repliedIn(history), Late: a.late(),
	}
	src := consulted{s.dialogTools(t.scope(history, known), known.hours, engine.Model != s.Cfg.LLMHelperModel, a), &gate.Consent{
		Ask: t.ask, Model: s.Cfg.LLMCheckModel, Prompt: s.Prompts.Get("consent"), Dialog: t.keeper.Dialog, Said: saidIn(a.order),
	}}
	_, err := engine.RunHooked(ctx, src, s.conversation(ctx, a, history, recent, known), react.Hooks{
		Step:  func(step react.Step) { t.take(ctx, step) },
		Gate:  t.rule,
		Stale: func() bool { return s.lanes.interrupted(a.chatID) },
	})
	var unfulfilled *react.Unfulfilled
	if errors.As(err, &unfulfilled) && ctx.Err() == nil {
		if a.late() {
			a.order.Awaits = ""
			return reply{}, nil
		}
		return t.cutShort(), nil
	}
	return t.reply, err
}

func (s *Service) dialogBefore(ctx context.Context, a *attempt) []models.DialogMessage {
	history, err := s.Core.SearchDialog(ctx, a.chatID, models.DialogQuery{Limit: historyFetched})
	if err != nil {
		s.Log.Warn("история диалога недоступна", zap.Error(err))
	}
	if len(history) == 0 {
		asked := saidIn(a.order)
		history = []models.DialogMessage{{Role: models.RoleUser, Content: &asked, CreatedAt: a.order.CreatedAt}}
	}
	return history
}

func repliedIn(history []models.DialogMessage) []string {
	var out []string
	for _, m := range history {
		if m.Role == models.RoleAssistant && m.DeletedAt == nil && m.Text() != "" {
			out = append(out, m.Text())
		}
	}
	return out[max(0, len(out)-repliesCompared):]
}

func saidIn(order models.Order) string { return strings.TrimSpace(strings.Join(order.Said, "\n")) }

func (s *Service) turnsBefore(ctx context.Context, a *attempt) []models.Order {
	recent, err := s.Core.RecentOrders(ctx, a.chatID, ordersRecalled)
	if err != nil {
		s.Log.Warn("прошлые ходы недоступны", zap.Error(err))
	}
	return slices.DeleteFunc(recent, func(o models.Order) bool { return o.ID == a.order.ID })
}

func calledBefore(recent []models.Order) []models.ToolCall {
	var out []models.ToolCall
	for _, o := range recent {
		for _, c := range o.Calls {
			if !c.Failed {
				out = append(out, c)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b models.ToolCall) int { return a.At.Compare(b.At) })
	return out
}

func (s *Service) conversation(ctx context.Context, a *attempt, history []models.DialogMessage, recent []models.Order, known knowledge) []openrouter.Message {
	notes, err := s.Core.Notes(ctx)
	if err != nil {
		s.Log.Warn("заметки недоступны", zap.Error(err))
	}
	talk := transcript.Conversation(history, recent, a.order, known.at.Location())
	if a.late() {
		talk = append(talk, openrouter.Message{Role: models.RoleUser, Content: fmt.Sprintf(dataCame, awaitedData[a.order.Awaits]) + saidIn(a.order)})
	} else if last := talk[len(talk)-1].Role; last != models.RoleUser && last != "tool" {
		talk = append(talk, openrouter.Message{Role: models.RoleUser, Content: stillUnanswered + saidIn(a.order)})
	}
	asked := lastSaid(talk)
	state := openrouter.Message{Role: "system", Content: strings.TrimSpace(known.text)}
	system := openrouter.Message{Role: "system", Content: s.buildSystemPrompt(a.profile, notes, a.created)}
	return slices.Concat([]openrouter.Message{system}, talk[:asked], []openrouter.Message{state}, talk[asked:])
}

func lastSaid(talk []openrouter.Message) int {
	for i := len(talk) - 1; i > 0; i-- {
		if talk[i].Role == models.RoleUser {
			return i
		}
	}
	return 0
}

func (t *turn) scope(history []models.DialogMessage, known knowledge) tools.Scope {
	s, a := t.service, t.attempt
	asked := saidIn(a.order)
	return tools.Scope{
		Core: s.Core, Tasks: s.TasksBase, ChatID: a.chatID, Channel: a.order.Channel, RunID: a.run.ID(), Order: a.order.ID,
		Now: known.hours.now, Told: known.told, Today: known.day, Place: a.profile.Timezone, Log: s.Log,
		Said: saidBy(history, asked), Asked: asked, JustBefore: saidJustBefore(history, a.order, known.told), Lately: saidLately(history, a.order, known.told), Earlier: transcript.Text(saidShortlyBefore(history, a.order, known.told), known.at.Location(), saidInAppraisal),
		Attached: photosIn(history, a.order.Attachments), Recognized: func() string { return a.seenPhotos(asked, t.keeper.Before) },
		Undo: tools.NewMealUndo(), Brands: s.Brands, Page: s.page(), Appraise: t.appraise, MayAsk: t.mayAsk,
	}
}

func toldAt(order models.Order, history []models.DialogMessage) time.Time {
	told := order.CreatedAt
	for _, m := range hisOwn(history) {
		if m.CreatedAt.After(told) && slices.Contains(order.Said, m.Text()) {
			told = m.CreatedAt
		}
	}
	return told
}

func hisOwn(history []models.DialogMessage) []models.DialogMessage {
	var out []models.DialogMessage
	for _, m := range history {
		if m.Role == models.RoleUser && m.DeletedAt == nil {
			out = append(out, m)
		}
	}
	return out
}

func saidShortlyBefore(history []models.DialogMessage, order models.Order, told time.Time) []models.DialogMessage {
	return slices.DeleteFunc(hisOwn(history), func(m models.DialogMessage) bool {
		return m.CreatedAt.Before(told.Add(-saidBefore)) || slices.Contains(order.Said, m.Text())
	})
}

func saidJustBefore(history []models.DialogMessage, order models.Order, told time.Time) string {
	earlier := saidShortlyBefore(history, order, told)
	if len(earlier) == 0 || told.Sub(earlier[len(earlier)-1].CreatedAt) > sameTalk {
		return ""
	}
	return earlier[len(earlier)-1].Text()
}

func saidLately(history []models.DialogMessage, order models.Order, told time.Time) string {
	earlier := saidShortlyBefore(history, order, told)
	var out []string
	for i, next := len(earlier)-1, told; i >= 0 && next.Sub(earlier[i].CreatedAt) <= sameTalk; i-- {
		next = earlier[i].CreatedAt
		out = append(out, earlier[i].Text())
	}
	slices.Reverse(out)
	return strings.Join(out, "\n")
}

func (t *turn) ask(ctx context.Context, purpose string, req openrouter.ChatRequest) (openrouter.Message, error) {
	return t.service.ask(ctx, t.attempt.run, purpose, req)
}

func (t *turn) appraise(ctx context.Context, sheet appraise.Sheet) ([]appraise.Portion, error) {
	appraiser := appraise.Appraiser{Ask: t.ask, Model: t.model, Prompt: t.service.Prompts.Get("appraise"), Place: t.attempt.profile.Timezone, Page: t.service.page(), Log: t.service.Log}
	return appraiser.Appraise(ctx, sheet)
}

func (t *turn) mayAsk(ctx context.Context, question string) error {
	ruling, err := t.keeper.Rule(ctx, t.attempt.order.Calls, questionDraft+question)
	if err != nil {
		return fmt.Errorf("вопрос не показан: %w", err)
	}
	if !ruling.Passed() {
		return fmt.Errorf("вопрос не показан: %s Больше его не задавай: реши сам и ответь текстом", strings.Join(ruling.Reasons, " "))
	}
	return nil
}

func clipped(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return text
}

func (t *turn) take(ctx context.Context, step react.Step) {
	run, s := t.attempt.run, t.service
	run.React(step)
	if step.Kind != react.StepTool {
		return
	}
	call := models.ToolCall{
		Tool: step.Name, Input: clipped(step.Input, inputKept), Output: step.Output, Failed: step.Error != "",
		Read: tools.ActionLabel(step.Name) == "", At: step.Started.UTC(),
	}
	if call.Failed {
		call.Output = step.Error
	} else {
		s.recordWrite(t.attempt.chatID, step)
		t.keeper.Carded = t.keeper.Carded || tools.ShowsCard(step.Output)
		call.Output = tools.CardSeen(step.Output)
		t.shown = t.shown || showing[step.Name]
		t.reply.waiting = t.reply.waiting || step.Name == tools.ChoiceTool
	}
	t.attempt.order.Calls = append(t.attempt.order.Calls, call)
	s.keep(context.WithoutCancel(ctx), t.attempt)
}

func (t *turn) rule(ctx context.Context, draft string) (react.Ruling, error) {
	text := transcript.WithoutApology(transcript.Once(transcript.Strip(draft)), saidIn(t.attempt.order))
	if saysDone(text) {
		text = ""
	}
	if _, refused := refusal(text); refused && t.attempt.late() {
		return react.Ruling{Pass: true}, nil
	}
	if text == "" && t.shown {
		return react.Ruling{Pass: true}, nil
	}
	ruling, err := t.keeper.Rule(ctx, t.attempt.order.Calls, text)
	if err != nil {
		return react.Ruling{}, err
	}
	if ruling.Passed() && ruling.Text == "" {
		return react.Ruling{Pass: true}, nil
	}
	if ruling.Passed() {
		t.attempt.order.Awaits = t.known.awaited(ruling.Text)
		t.reply.text, t.reply.permit = ruling.Text, ruling.Permit
		return react.Ruling{Pass: true, Text: ruling.Text}, nil
	}
	if t.best == nil || better(ruling, *t.best) {
		t.best = &ruling
	}
	if t.held++; t.settled(ruling) && !t.attempt.late() {
		t.reply = t.cutShort()
		return react.Ruling{Pass: true, Text: t.reply.text}, nil
	}
	if text != "" && !slices.Contains(t.attempt.order.Rejected, text) {
		t.attempt.order.Rejected = append(t.attempt.order.Rejected, clipped(text, draftKept))
	}
	return react.Ruling{Note: gate.Note(ruling), Reasons: ruling.Reasons}, nil
}

func better(now, best gate.Ruling) bool {
	if (now.Spare == "") != (best.Spare == "") {
		return now.Spare != ""
	}
	if (now.Kept >= keptEnough) != (best.Kept >= keptEnough) {
		return now.Kept >= keptEnough
	}
	if len(now.Missing) != len(best.Missing) {
		return len(now.Missing) < len(best.Missing)
	}
	return now.Kept >= best.Kept
}

func (t *turn) settled(now gate.Ruling) bool {
	if now.Untrue && now.Kept >= keptEnough && t.held > draftsRewritten {
		return true
	}
	return t.best.Spare != "" && t.held > draftsArgued
}

func saysDone(text string) bool {
	return strings.Trim(strings.ToLower(text), " .!…*\n") == doneWord
}

func (t *turn) cutShort() reply {
	best := gate.Ruling{}
	if t.best != nil {
		best = *t.best
	}
	text := best.Spare
	if text == "" {
		text = t.undone(best.Missing)
	}
	passed := gate.Pass(t.attempt.order, text, heldNeed)
	return reply{text: passed.Text, permit: passed.Permit, waiting: t.reply.waiting}
}

func (t *turn) undone(missing []string) string {
	var parts []string
	if told := slices.DeleteFunc(slices.Clone(missing), aboutHim.MatchString); len(told) > 0 {
		parts = append(parts, fmt.Sprintf(notDoneText, strings.Join(told, "; ")))
	}
	if done := changes(t.attempt.order.Calls); len(done) > 0 {
		parts = append(parts, fmt.Sprintf(doneList, strings.Join(done, ", ")))
	}
	if len(parts) == 0 {
		return nothingReady
	}
	return strings.Join(parts, "\n\n")
}

func changes(calls []models.ToolCall) []string {
	var out []string
	for _, c := range calls {
		if label := tools.ActionLabel(c.Tool); label != "" && !c.Failed && !slices.Contains(out, label) {
			out = append(out, label)
		}
	}
	return out
}

func (s *Service) again(values map[string]any) {
	chatID := contextChat(values)
	raw, _ := values["order_id"].(string)
	if id, err := uuid.Parse(raw); err == nil && s.lanes.again(chatID, id) {
		go s.converse(chatID)
	}
}
