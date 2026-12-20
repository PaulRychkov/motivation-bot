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
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	stepsPerAttempt = 14
	dialogInGate    = 12
	outputKept      = 1500
	inputKept       = 400
	effectInPrompt  = 400
	askedPrefix     = "Вопрос Павлу кнопками: "
	doneWord        = "готово"
)

var asking = map[string]bool{"ask_choice": true, "ask_workout": true, "show_dishes": true}

type turn struct {
	service *Service
	attempt *attempt
	desk    *tools.Desk
	keeper  *gate.Keeper
	work    gate.Work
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

	t := &turn{service: s, attempt: a, desk: &tools.Desk{}}
	source := s.dialogTools(tools.FormScope{
		Core: s.Core, Tasks: s.TasksBase, ChatID: a.chatID, Channel: a.order.Channel, RunID: a.run.ID(), Photos: a.order.Attachments,
		Now: clock, Desk: t.desk, MayAsk: t.mayAsk,
		Said: saidBy(history, asked), Asked: asked, Brands: s.Brands, Log: s.Log,
	}, a.profile.Timezone, editing(wrote(history)))

	open, spoken := s.Skills.Match(now.about(photos)...), s.Skills.Match(now.spoken(photos)...)
	if matter != "" {
		open = s.Skills.With(open, reviseTool)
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
	system := s.buildSystemPrompt(a.profile, notes, a.created, open) + seen + alreadyDone(a.order.Effects)
	msgs := append([]openrouter.Message{{Role: "system", Content: system}}, transcript.Messages(history, loc, historyLimit)...)
	msgs[len(msgs)-1].Content += replyNote(history, a.order.ReplyTo) + photos

	t.work.Effects = slices.Clone(a.order.Effects)
	t.keeper = &gate.Keeper{
		Ask: t.ask, Model: s.Cfg.LLMCheckModel, Prompt: s.Prompts.Get("judge"),
		Order: a.order, Dialog: transcript.Text(history, loc, dialogInGate),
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

func alreadyDone(effects []models.OrderEffect) string {
	if len(effects) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n## Уже сделано инструментами по этим словам Павла, не повторяй\n")
	for _, e := range effects {
		b.WriteString("- " + e.Tool + ": " + clipped(e.Output, effectInPrompt) + "\n")
	}
	return b.String()
}

func editing(wroteBefore bool) func(string) error {
	if !wroteBefore {
		return nil
	}
	return func(string) error { return nil }
}

func (t *turn) ask(ctx context.Context, purpose string, req openrouter.ChatRequest) (openrouter.Message, error) {
	return t.service.ask(ctx, t.attempt.run, purpose, req)
}

func (t *turn) mayAsk(ctx context.Context, _, question string) error {
	ruling, err := t.keeper.Rule(ctx, t.work, askedPrefix+question)
	if err != nil {
		return fmt.Errorf("вопрос не показан: %w", err)
	}
	if !ruling.Passed() {
		return fmt.Errorf("вопрос не показан: %s", strings.Join(ruling.Reasons, " "))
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
	if step.Error != "" {
		t.work.Failed = append(t.work.Failed, gate.Failure{Title: worklog.Tool(step.Name, step.Input, "", "").Title, Why: clipped(step.Error, inputKept)})
		return
	}
	s.recordWrite(t.attempt.chatID, step)
	switch {
	case asking[step.Name]:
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

func (t *turn) rule(ctx context.Context, draft string) (react.Ruling, error) {
	if t.reply.waiting {
		return react.Ruling{Pass: true}, nil
	}
	text := strings.TrimSpace(transcript.Strip(draft))
	if len(t.work.Shown) > 0 && saysDone(text) {
		text = ""
	}
	ruling, err := t.keeper.Rule(ctx, t.work, text)
	if err != nil {
		return react.Ruling{}, err
	}
	if ruling.Passed() {
		t.reply = reply{text: text, permit: ruling.Permit}
		return react.Ruling{Pass: true, Text: text}, nil
	}
	if text != "" && !slices.Contains(t.attempt.order.Rejected, text) {
		t.attempt.order.Rejected = append(t.attempt.order.Rejected, clipped(text, outputKept))
	}
	return react.Ruling{Note: gate.Note(ruling), Reasons: ruling.Reasons}, nil
}

func saysDone(text string) bool {
	return strings.Trim(strings.ToLower(text), " .!…*\n") == doneWord
}

func (s *Service) again(values map[string]any) {
	chatID := contextChat(values)
	raw, _ := values["order_id"].(string)
	if id, err := uuid.Parse(raw); err == nil && s.lanes.again(chatID, id) {
		go s.converse(chatID)
	}
}
