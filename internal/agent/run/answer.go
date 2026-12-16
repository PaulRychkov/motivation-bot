package run

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/agent/verify"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	stepsPerAttempt = 14
	dialogInGate    = 12
	outputKept      = 1500
	inputKept       = 400
	photoInOrder    = 900
	doneWord        = "готово"
	photoOnly       = "(прислал фото без подписи)"
)

var asking = map[string]bool{"ask_choice": true, "ask_workout": true, "show_dishes": true}

var notForOrders = map[string]bool{"ask_choice": true}

type turn struct {
	service *Service
	attempt *attempt
	now     talking
	desk    *tools.Desk
	check   *verify.Check
	keeper  *gate.Keeper
	work    gate.Work
	done    results
	allowed map[string]bool
	held    bool
	reply   reply
}

func (s *Service) fulfil(ctx context.Context, a *attempt) (reply, error) {
	clock := s.clockIn(a.profile.Timezone)
	loc := clock().Location()
	asked := strings.TrimSpace(strings.Join(a.order.Said, "\n"))
	photos := s.describePhotos(ctx, a.run, a.order.Attachments, asked)

	history, err := s.Core.SearchDialog(ctx, a.chatID, models.DialogQuery{Limit: historyFetched})
	if err != nil {
		s.Log.Warn("история диалога недоступна", zap.Error(err))
	}
	if len(history) == 0 {
		history = []models.DialogMessage{{Role: models.RoleUser, Content: &asked, CreatedAt: s.now()}}
	}
	notes, err := s.Core.Notes(ctx)
	if err != nil {
		s.Log.Warn("заметки недоступны", zap.Error(err))
	}
	data := s.dayData(ctx, a.chatID)
	now := listen(s.now(), asked, history)
	matter := s.openMatter(ctx, a.chatID, loc)
	dialog := transcript.Text(history, loc, dialogInGate)

	t := &turn{service: s, attempt: a, now: now, desk: &tools.Desk{}, allowed: map[string]bool{}}
	source := s.dialogTools(tools.FormScope{
		Core: s.Core, Tasks: s.TasksBase, ChatID: a.chatID, Channel: a.order.Channel, RunID: a.run.ID(), Photos: a.order.Attachments,
		Now: clock, Desk: t.desk, Silent: now.silent, MayAsk: t.mayAsk,
		Said: saidBy(history, asked), Asked: asked, Brands: s.Brands, Log: s.Log,
	}, a.profile.Timezone, t.checkEdit(wrote(history)))

	if len(a.order.Needs) == 0 {
		before := len(a.order.Attachments)
		request := gate.Request{Previous: a.previous, Dialog: dialog, Day: renderDay(data.day, data.dayErr == nil), Writers: writers(ctx, source)}
		if err := s.readOrder(ctx, a, request, photos); err != nil {
			return reply{}, err
		}
		if len(a.order.Attachments) != before {
			photos = s.describePhotos(ctx, a.run, a.order.Attachments, asked)
		}
	}

	open, spoken := s.Skills.Match(now.about(photos)...), s.Skills.Match(now.spoken(photos)...)
	if matter != "" {
		open = s.Skills.With(open, reviseTool)
	}
	for _, need := range a.order.Needs {
		open, spoken = s.Skills.With(open, need.Tool), s.Skills.With(spoken, need.Tool)
	}
	for _, name := range open {
		a.run.Step(skillStep(name, "подобран по словам сообщения"))
	}
	box := s.Skills.Box(source, open, spoken)
	box.OnOpen = func(skill, tool string) {
		a.run.Step(skillStep(skill, "открылся сам, когда понадобился инструмент «"+worklog.Tool(tool, "", "", "").Title+"»"))
	}

	plan, journal, body := renderDay(data.day, data.dayErr == nil), renderJournal(data.journal, data.jourErr), s.bodyContext(ctx, clock)
	seen := body + plan + journal + matter + dateContext(clock())
	system := s.buildSystemPrompt(a.profile, notes, a.created, open) + seen + gate.Statement(a.order)
	msgs := append([]openrouter.Message{{Role: "system", Content: system}}, transcript.Messages(history, loc, historyLimit)...)
	msgs[len(msgs)-1].Content += replyNote(history, a.order.ReplyTo) + photos

	t.check = &verify.Check{Facts: append([]string{journal, body, matter, dateContext(clock()), photos}, data.day.Facts...), Plans: []string{plan}, Minute: logic.LocalMinutes(s.now(), loc)}
	for _, m := range history {
		if m.Role == models.RoleUser {
			t.check.Facts = append(t.check.Facts, transcript.Label(m, loc), m.Text())
		}
	}
	for _, e := range a.order.Effects {
		t.check.Facts = append(t.check.Facts, e.Output, e.Input)
		t.check.Changes++
	}
	t.work.Effects = slices.Clone(a.order.Effects)
	t.keeper = &gate.Keeper{
		Ask: t.ask, Model: s.Cfg.LLMCheckModel, Prompt: s.Prompts.Get("judge"), Asking: s.Prompts.Get("question"),
		Order: a.order, Facts: seen + photos, Dialog: dialog, Earlier: now.own, Guard: now.guard,
		Figures: func(draft string) []string { return t.check.Remarks(draft) },
		Aside:   tools.Aside,
	}

	engine := *s.Engine
	engine.MaxIterations = max(engine.MaxIterations, stepsPerAttempt)
	if a.order.Attempts%2 == 1 && s.Cfg.LLMFallbackModel != "" {
		engine.Model = s.Cfg.LLMFallbackModel
	}
	_, err = engine.RunHooked(ctx, box, msgs, react.Hooks{
		Step:  func(step react.Step) { t.take(ctx, step) },
		Gate:  t.rule,
		Stale: func() bool { return s.lanes.interrupted(a.chatID) },
	})
	return t.reply, err
}

func (s *Service) readOrder(ctx context.Context, a *attempt, request gate.Request, photos string) error {
	said := slices.Clone(a.order.Said)
	if strings.TrimSpace(strings.Join(said, "")) == "" {
		said = []string{photoOnly}
	}
	if photos != "" {
		said = append(said, "На фото: "+logic.ShortText(photos, photoInOrder))
	}
	reader := gate.Reader{
		Ask: func(ctx context.Context, purpose string, req openrouter.ChatRequest) (openrouter.Message, error) {
			return s.ask(ctx, a.run, purpose, req)
		},
		Model: s.Cfg.LLMCheckModel, Prompt: s.Prompts.Get("order"),
	}
	request.Said = said
	order, continues, err := reader.Read(ctx, request, a.order)
	if err != nil {
		return err
	}
	a.order = order
	if p := a.previous; p != nil && continues && p.Status == models.OrderOpen && !cutShort(*p) {
		s.merge(ctx, a, *p)
		return nil
	}
	s.keep(ctx, a)
	return nil
}

func writers(ctx context.Context, source tools.Source) []openrouter.Tool {
	var out []openrouter.Tool
	for _, t := range source.Definitions(ctx) {
		if tools.ActionLabel(t.Function.Name) != "" && !notForOrders[t.Function.Name] {
			out = append(out, t)
		}
	}
	return out
}

func (t *turn) ask(ctx context.Context, purpose string, req openrouter.ChatRequest) (openrouter.Message, error) {
	return t.service.ask(ctx, t.attempt.run, purpose, req)
}

func (t *turn) checkEdit(wroteBefore bool) func(string) error {
	if !wroteBefore {
		return nil
	}
	return func(text string) error { return t.keeper.Refuses(text) }
}

func (t *turn) mayAsk(ctx context.Context, tool, question string) error {
	for _, need := range t.attempt.order.Needs {
		if need.Tool == tool {
			return nil
		}
	}
	if len(t.allowed) > 0 {
		return fmt.Errorf("вопрос в этом ответе уже есть, второй сразу задавать нельзя")
	}
	if err := t.keeper.MayAsk(ctx, question, t.work); err != nil {
		return err
	}
	t.allowed[tool] = true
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
	if step.Error != "" {
		t.work.Failed = append(t.work.Failed, gate.Failure{Title: worklog.Tool(step.Name, step.Input, "", "").Title, Why: clipped(step.Error, inputKept), Writes: tools.ActionLabel(step.Name) != ""})
		return
	}
	remember(t.check, step)
	if t.done.take(step); t.done.line != "" && !slices.Contains(t.work.Answers, t.done.line) {
		t.work.Answers = append(t.work.Answers, t.done.line)
	}
	s.recordWrite(t.attempt.chatID, step)
	switch {
	case t.allowed[step.Name]:
		t.reply.waiting = true
	case tools.ActionLabel(step.Name) != "":
		t.changed(ctx, step)
	default:
		t.work.Reads = append(t.work.Reads, step.Name+" "+clipped(step.Input, inputKept)+": "+clipped(step.Output, outputKept))
	}
	t.work.Shown = t.desk.Cards()
}

func (t *turn) changed(ctx context.Context, step react.Step) {
	effect := models.OrderEffect{Tool: step.Name, Input: clipped(step.Input, inputKept), Output: clipped(step.Output, outputKept), At: step.Started.UTC()}
	t.work.Effects = append(t.work.Effects, effect)
	t.attempt.order.Effects = append(t.attempt.order.Effects, effect)
	t.service.keep(context.WithoutCancel(ctx), t.attempt)
}

func (t *turn) candidate(draft string) string {
	draft = transcript.Strip(draft)
	if len(t.work.Shown) > 0 && (saysDone(draft) || t.desk.Repeats(draft)) {
		draft = ""
	}
	if draft == "" && t.done.line == "" {
		return ""
	}
	if t.done.line != "" && t.attempt.order.Format.Data().OnlyNumbers > 0 {
		return t.done.line
	}
	return strings.TrimSpace(t.now.settle(draft, t.done, t.held))
}

func saysDone(draft string) bool {
	return strings.Trim(strings.ToLower(draft), " .!…*\n") == doneWord
}

func (t *turn) rule(ctx context.Context, draft string) (react.Ruling, error) {
	if t.reply.waiting {
		return react.Ruling{Pass: true}, nil
	}
	text := t.candidate(draft)
	ruling, err := t.keeper.Rule(ctx, t.work, text)
	if err != nil {
		return react.Ruling{}, err
	}
	if ruling.Passed() {
		t.reply = reply{text: text, permit: ruling.Permit, waiting: ruling.Waiting}
		return react.Ruling{Pass: true, Text: text}, nil
	}
	if text == "" {
		if remarks := t.now.guard.Remarks(transcript.Strip(draft)); len(remarks) > 0 {
			ruling.Reasons = remarks
		}
	}
	t.held = true
	if text != "" && !slices.Contains(t.attempt.order.Rejected, text) {
		t.attempt.order.Rejected = append(t.attempt.order.Rejected, clipped(text, outputKept))
	}
	return react.Ruling{Note: gate.Note(t.attempt.order, ruling), Reasons: ruling.Reasons, Act: ruling.Act}, nil
}

func (s *Service) again(values map[string]any) {
	chatID := contextChat(values)
	raw, _ := values["order_id"].(string)
	if id, err := uuid.Parse(raw); err == nil && s.lanes.again(chatID, id) {
		go s.converse(chatID)
	}
}
