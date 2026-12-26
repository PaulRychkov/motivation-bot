package run

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	stepsPerAttempt = 14
	dialogInGate    = 20
	saidInCheck     = 40
	outputKept      = 1500
	effectKept      = 5000
	inputKept       = 400
	effectInPrompt  = 400
	ordersRecalled  = 6
	recalledKept    = 900
	recalledBudget  = 6000
	askedPrefix     = "Вопрос Павлу кнопками: "
	doneWord        = "готово"
	answeredLate    = 10 * time.Minute
	saidInAppraisal = 12
	saidBefore      = 40 * time.Hour
	stillUnanswered = "[ответа на эти слова Павла ещё не было, ответь на них сейчас, с учётом всего, что написано выше]\n"
)

var asking = map[string]bool{"ask_choice": true, "ask_workout": true, "show_dishes": true}

type turn struct {
	service *Service
	attempt *attempt
	desk    *tools.Desk
	keeper  *gate.Keeper
	box     *skills.Box
	work    gate.Work
	reply   reply
	said    string

	model  string
	listed listing
	words  reading
	days   string
}

func (s *Service) fulfil(ctx context.Context, a *attempt) (reply, error) {
	loc := location(a.profile.Timezone)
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
	recent, err := s.Core.RecentOrders(ctx, a.chatID, ordersRecalled)
	if err != nil {
		s.Log.Warn("прошлые ходы недоступны", zap.Error(err))
	}
	earlier := recalled(recent, a.order, loc)
	data := s.dayData(ctx, a.chatID)
	matter := s.openMatter(ctx, a.chatID, loc)
	told := toldAt(a.order, history).In(loc)
	day := livedOn(data.day, told)
	hours := s.hoursIn(a.profile.Timezone, data.day)
	clock := hours.now

	t := &turn{
		service: s, attempt: a, desk: &tools.Desk{}, said: transcript.Text(hisOwn(history), loc, saidInCheck),
		days: "Когда Павел писал последние слова, " + namedDays(day) + ": до сна у него продолжается прежний день, даже после полуночи.",
	}
	engine := *s.Engine
	engine.MaxIterations = max(engine.MaxIterations, stepsPerAttempt)
	if a.order.Attempts%2 == 1 && s.Cfg.LLMFallbackModel != "" {
		engine.Model = s.Cfg.LLMFallbackModel
	}
	t.model = engine.Model

	source := s.dialogTools(tools.FormScope{
		Core: s.Core, Tasks: s.TasksBase, ChatID: a.chatID, Channel: a.order.Channel, RunID: a.run.ID(), Photos: a.order.Attachments,
		Now: clock, Told: told, Today: day, Desk: t.desk, MayAsk: t.mayAsk, ReadFood: t.readWords, ReadWays: t.readWays, CheckMeal: t.checkList, Appraise: t.appraise,
		Said: saidBy(history, asked), Asked: asked, Earlier: transcript.Text(saidShortlyBefore(history, a.order, told), loc, saidInAppraisal), Brands: s.Brands, Place: a.profile.Timezone, Log: s.Log,
	}, hours, editing(wrote(history)))
	if s.Cfg.LLMHelperModel != "" && s.Cfg.LLMHelperModel != engine.Model {
		source = tools.NewCombined(source, s.helper(a, hours).Source())
	}

	box := s.Skills.Box(source)
	t.box = box
	box.OnOpen = func(skill, tool string) {
		a.run.Step(skillStep(skill, "открылся сам, когда понадобился инструмент «"+worklog.Tool(tool, "", "", "").Title+"»"))
	}

	plan, journal, body := renderDay(data.day, data.dayErr == nil), renderJournal(data.journal, data.jourErr), s.bodyContext(ctx, hours)
	seen := body + plan + journal + matter + dateContext(clock(), livedOn(data.day, clock())) + toldContext(told, clock(), day)
	system := s.buildSystemPrompt(a.profile, notes, a.created) + seen + foundEarlier(earlier) + alreadyDone(a.order.Effects)
	msgs := append([]openrouter.Message{{Role: "system", Content: system}}, transcript.Messages(history, loc, historyLimit)...)
	if msgs[len(msgs)-1].Role != models.RoleUser {
		msgs = append(msgs, openrouter.Message{Role: models.RoleUser, Content: stillUnanswered + asked})
	}
	msgs[len(msgs)-1].Content += replyNote(history, a.order.ReplyTo) + photos

	t.work.Effects = slices.Clone(a.order.Effects)
	t.keeper = &gate.Keeper{
		Ask: t.ask, Model: s.Cfg.LLMCheckModel, Prompt: s.Prompts.Get("judge"),
		Order: a.order, Dialog: transcript.Text(history, loc, dialogInGate), Earlier: earlier, Food: matter, Days: t.days,
	}

	ahead, stop := context.WithCancel(ctx)
	defer t.words.ahead.Wait()
	defer stop()
	_, err = engine.RunHooked(ctx, box, msgs, react.Hooks{
		Step:  func(step react.Step) { t.take(ctx, step); t.readAhead(ahead, step) },
		Gate:  t.rule,
		Stale: func() bool { return s.lanes.interrupted(a.chatID) },
	})
	return t.reply, err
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

func saidShortlyBefore(history []models.DialogMessage, order models.Order, told time.Time) []models.DialogMessage {
	return slices.DeleteFunc(hisOwn(history), func(m models.DialogMessage) bool {
		return m.CreatedAt.Before(told.Add(-saidBefore)) || slices.Contains(order.Said, m.Text())
	})
}

func recalled(orders []models.Order, current models.Order, loc *time.Location) string {
	var b strings.Builder
	left := recalledBudget
	for _, o := range orders {
		if o.ID == current.ID {
			continue
		}
		asked := clipped(strings.Join(strings.Fields(strings.Join(o.Said, " ")), " "), inputKept)
		for _, e := range o.Effects {
			if slices.ContainsFunc(current.Effects, func(c models.OrderEffect) bool { return c.Tool == e.Tool && c.At.Equal(e.At) }) {
				continue
			}
			line := fmt.Sprintf("- %s, на слова «%s», %s: %s\n", e.At.In(loc).Format("02.01 15:04"), asked, e.Tool, clipped(e.Output, recalledKept))
			if left -= len([]rune(line)); left < 0 {
				return b.String()
			}
			b.WriteString(line)
		}
	}
	return b.String()
}

func foundEarlier(lines string) string {
	if lines == "" {
		return ""
	}
	return "\n\n## Найдено твоими инструментами раньше в этом разговоре\nЭто уже известные тебе данные: отвечай по ним, когда Павел спрашивает о том же, и не говори, что данных нет, если они здесь есть.\n" + lines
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
	work := t.work
	work.Asking = true
	ruling, err := t.keeper.Rule(ctx, work, askedPrefix+question)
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
		t.work.Failed = append(t.work.Failed, gate.Failure{Tool: step.Name, Title: worklog.Tool(step.Name, step.Input, "", "").Title, Why: clipped(step.Error, inputKept)})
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
	effect := models.OrderEffect{Tool: step.Name, Input: clipped(step.Input, inputKept), Output: clipped(step.Output, effectKept), At: step.Started.UTC()}
	t.work.Effects = append(t.work.Effects, effect)
	t.attempt.order.Effects = append(t.attempt.order.Effects, effect)
	t.service.keep(context.WithoutCancel(ctx), t.attempt)
}

func (t *turn) rule(ctx context.Context, draft string) (react.Ruling, error) {
	if t.reply.waiting {
		return react.Ruling{Pass: true}, nil
	}
	text := transcript.Once(transcript.Strip(draft))
	if len(t.work.Shown) > 0 && saysDone(text) {
		text = ""
	}
	ruling, err := t.keeper.Rule(ctx, t.work, text)
	if err != nil {
		return react.Ruling{}, err
	}
	if ruling.Passed() {
		t.reply = reply{text: ruling.Text, permit: ruling.Permit}
		return react.Ruling{Pass: true, Text: ruling.Text}, nil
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
