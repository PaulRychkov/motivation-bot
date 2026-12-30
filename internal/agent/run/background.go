package run

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/talk"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/agent/verify"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	dialogInBackground = 14
	withheldMark       = "НЕ ПИСАТЬ"
	draftsPerMessage   = 2

	dayReportKey  = "day_report"
	figuresTitle  = "Сверка цифр с данными"
	codeTextTitle = "Ушёл текст, собранный кодом"
	nothingToSay  = "модель не ответила, а по данным сказать нечего"
	noQuestions   = "Вопросов Павлу не задавай: назови факт и что сделать."
	fallbackTitle = "Модель не ответила, ушёл запасной текст"
)

var requiredKinds = map[string]bool{
	models.KindMorningPlan:   true,
	models.KindEveningReview: true,
	models.KindDayReport:     true,
}

func (s *Service) handleAgentRequest(ctx context.Context, value []byte) error {
	var req contracts.AgentRequest
	if err := json.Unmarshal(value, &req); err != nil {
		s.Log.Warn("невалидный agent request", zap.Error(err))
		return nil
	}
	if req.CorrelationID == "" {
		return nil
	}
	if req.Kind == models.KindOrder {
		s.again(req.Context)
		return nil
	}
	reason, _ := req.Context["reason"].(string)
	task, _ := req.Context["task_title"].(string)
	run := s.tracer().Start(models.AgentRun{ChatID: contextChat(req.Context), Thread: models.KindThread(req.Kind), Kind: req.Kind, Title: texts.MessageTitle(req.Kind, reason, task)})
	if req.Kind == models.KindSelfReview {
		s.selfReview(ctx, req, run)
		return nil
	}

	resp := contracts.AgentResponse{CorrelationID: req.CorrelationID, Tone: models.ToneNeutral}
	if t, ok := req.Context["tone"].(string); ok && t != "" {
		resp.Tone = t
	}
	resp.RunID = run.ID().String()
	var data datatypes.JSON
	if req.Kind == models.KindDayReport {
		resp.Text = s.dayReportMessage(req)
		data = datatypes.JSON(logic.DayReportRunData(req.Context[dayReportKey]))
	} else {
		resp.Text, resp.Withheld = s.writeBackground(ctx, req, resp.Tone, run)
	}
	if resp.Withheld != "" {
		run.Finish(models.RunSkipped, "Не написал: "+resp.Withheld)
	} else {
		run.Complete(models.RunFinish{Status: models.RunDone, Result: resp.Text, Data: data})
	}
	b, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("marshal agent response: %w", err)
	}
	if err := s.Prod.Send(kafkax.TopicAgentResponses, req.CorrelationID, b); err != nil {
		return fmt.Errorf("send agent response: %w", err)
	}
	return nil
}

func contextChat(values map[string]any) int64 {
	switch v := values["chat_id"].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	}
	return 0
}

func (s *Service) fallbackText(req contracts.AgentRequest) string {
	text := texts.Fallback(req.Kind, req.Context)
	if text == texts.FallbackBodies[req.Kind] {
		text = s.Prompts.Get("fallback_" + req.Kind)
	}
	return text
}

type surroundings struct {
	text    string
	history []models.DialogMessage
	check   verify.Check
	loc     *time.Location
}

func (s *Service) surroundings(ctx context.Context, chatID int64, messages int) surroundings {
	out := surroundings{loc: time.Local}
	if p, err := s.Core.Profile(ctx, chatID); err == nil {
		out.loc = location(p.Timezone)
	}
	now := s.now().In(out.loc)
	data := s.dayData(ctx, chatID)
	plan, journal := renderDayForMessage(data.day, data.dayErr == nil), renderJournal(data.journal, data.jourErr)
	history, err := s.Core.SearchDialog(ctx, chatID, models.DialogQuery{Limit: messages})
	if err != nil {
		s.Log.Warn("переписка недоступна", zap.Error(err))
	}
	out.history = history
	dialog := transcript.Text(history, out.loc, messages)
	date := dateContext(now, livedOn(data.day, now))
	out.text = date + plan + journal + "\n## Последняя переписка\n" + dialog
	out.check = verify.Check{Facts: append([]string{journal, date}, data.day.Facts...), Plans: []string{plan}, Minute: now.Hour()*60 + now.Minute(), Changes: 1}
	for _, m := range history {
		if m.Role == models.RoleUser {
			out.check.Facts = append(out.check.Facts, m.Text())
		}
	}
	return out
}

func (s *Service) writeBackground(ctx context.Context, req contracts.AgentRequest, tone string, run *trace.Run) (text, withheld string) {
	text, withheld = s.compose(ctx, req, tone, run)
	if text == "" && withheld == "" {
		withheld = nothingToSay
	}
	return text, withheld
}

func (s *Service) compose(ctx context.Context, req contracts.AgentRequest, tone string, run *trace.Run) (text, withheld string) {
	fallback := s.fallbackText(req)
	payload, err := json.Marshal(map[string]any{"kind": req.Kind, "tone": tone, "context": req.Context})
	if err != nil {
		return fallback, ""
	}
	around := s.surroundings(ctx, contextChat(req.Context), dialogInBackground)
	check := around.check
	check.Facts = append(check.Facts, string(payload))

	msgs := []openrouter.Message{
		{Role: "system", Content: s.Prompts.Get("intervention")},
		{Role: "user", Content: "## Задание\n" + string(payload) + "\n" + around.text},
	}
	for draft := 0; draft < draftsPerMessage; draft++ {
		msg, err := s.ask(ctx, run, worklog.PurposeMessage, openrouter.ChatRequest{Temperature: openrouter.Float(0.3), Messages: msgs})
		if err != nil {
			s.Log.Warn("LLM недоступен, запасной текст", zap.String("kind", req.Kind), zap.Error(err))
			run.Step(fallbackStep(err))
			return fallback, ""
		}
		answer := transcript.Strip(msg.Content)
		if reason, refused := refusal(answer); refused && !requiredKinds[req.Kind] {
			return "", reason
		}
		unknown, remarks := check.Figures(answer)
		if draft > 0 {
			answer = talk.WithoutQuestions(answer)
		}
		if strings.Contains(answer, "?") {
			remarks = append(remarks, noQuestions)
		}
		if answer != "" && len(remarks) == 0 {
			return answer, ""
		}
		if answer == "" {
			break
		}
		note := strings.Join(remarks, "\n")
		run.Step(models.AgentStep{
			Kind: models.StepCheck, Name: "сверка с данными", Title: figuresTitle, Summary: figuresSummary(remarks),
			Input: answer, Output: note, StartedAt: s.now().UTC(),
		})
		if draft > 0 && len(unknown) == 0 {
			return answer, ""
		}
		msgs = append(msgs, openrouter.Message{Role: "assistant", Content: answer}, openrouter.Message{Role: "user", Content: note + "\nНапиши сообщение заново, только с тем, что есть в данных."})
	}
	run.Log(codeTextTitle, "ответ модели не сошёлся с данными", "Ответ модели не сошёлся с данными, ушёл текст, собранный кодом.")
	return fallback, ""
}

func fallbackStep(err error) models.AgentStep {
	return models.AgentStep{
		Kind: models.StepLog, Title: fallbackTitle, Error: worklog.LLMError(err.Error()), RawError: err.Error(),
		Summary: "вместо ответа модели ушёл запасной текст", StartedAt: time.Now().UTC(),
	}
}

func figuresSummary(remarks []string) string {
	return texts.Count(len(remarks), "расхождение", "расхождения", "расхождений") + " с данными"
}

func refusal(answer string) (string, bool) {
	if !strings.HasPrefix(strings.ToUpper(answer), withheldMark) {
		return "", false
	}
	reason := strings.TrimSpace(strings.TrimLeft(string([]rune(answer)[len([]rune(withheldMark)):]), " :—-."))
	if reason == "" {
		reason = "незачем"
	}
	return reason, true
}
