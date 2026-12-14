package run

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/agent/verify"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	dialogInBackground = 14
	withheldMark       = "НЕ ПИСАТЬ"
	draftsPerMessage   = 2
)

type backgroundKind struct {
	thread   string
	title    string
	required bool
}

var backgroundKinds = map[string]backgroundKind{
	models.KindMorningPlan:      {models.ThreadPlan, "Утренний план", true},
	models.KindEveningReview:    {models.ThreadPlan, "Вечерний итог", true},
	models.KindDayReport:        {models.ThreadPlan, "Отчёт о дне", true},
	models.KindDeadlineReminder: {models.ThreadPlan, "Напоминание", false},
	models.KindPraise:           {models.ThreadPlan, "Похвала", false},
	models.KindFreePing:         {models.ThreadWatch, "Пинг", false},
	models.KindQuestion:         {models.ThreadWatch, "Наблюдение", false},
	models.KindSelfReview:       {models.ThreadWatch, "Проверка своих сообщений", false},
}

var reasonTitles = map[string]string{
	"activity_recent":     "Телефон за последние часы",
	"work_nudge":          "Дела стоят, телефон в руках",
	"stall_nudge":         "Работа стоит",
	"laptop_rest":         "Отдых за ноутбуком",
	"meeting_soon":        "Скоро событие",
	"meeting_start":       "Событие начинается",
	"meeting_no_pomodoro": "Событие идёт без помидора",
	"meeting_resume":      "Обещанное начало",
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
	kind, known := backgroundKinds[req.Kind]
	if !known {
		kind = backgroundKind{thread: models.ThreadWatch, title: req.Kind}
	}
	title := kind.title
	if reason, _ := req.Context["reason"].(string); reasonTitles[reason] != "" {
		title = reasonTitles[reason]
	}
	if task, _ := req.Context["task_title"].(string); task != "" {
		title += ": " + task
	}
	run := trace.Start(ctx, s.Core, s.Log, models.AgentRun{ChatID: contextChat(req.Context), Thread: kind.thread, Kind: req.Kind, Title: title})
	if req.Kind == models.KindSelfReview {
		s.selfReview(ctx, req, run)
		return nil
	}

	resp := contracts.AgentResponse{CorrelationID: req.CorrelationID, Tone: models.ToneNeutral}
	if t, ok := req.Context["tone"].(string); ok && t != "" {
		resp.Tone = t
	}
	if id := run.ID(); id != nil {
		resp.RunID = id.String()
	}
	if req.Kind == models.KindDayReport {
		resp.Text = s.generateDayReport(ctx, req, run)
	} else {
		resp.Text, resp.Withheld = s.writeBackground(ctx, req, kind, resp.Tone, run)
	}
	if resp.Withheld != "" {
		run.Finish(models.RunSkipped, "Не написал: "+resp.Withheld)
	} else {
		run.Finish(models.RunDone, resp.Text)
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
	if text == "" {
		text = s.Prompts.Get("fallback_dialog")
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
	plan, journal := renderDay(data.day, data.dayErr == nil), renderJournal(data.journal, data.jourErr)
	history, err := s.Core.SearchDialog(ctx, chatID, models.DialogQuery{Limit: messages})
	if err != nil {
		s.Log.Warn("переписка недоступна", zap.Error(err))
	}
	out.history = history
	dialog := transcript.Text(history, out.loc, messages)
	out.text = dateContext(now) + plan + journal + "\n## Последняя переписка\n" + dialog
	out.check = verify.Check{Facts: append([]string{journal, dateContext(now)}, data.day.Facts...), Plans: []string{plan}, Minute: now.Hour()*60 + now.Minute(), Changes: 1}
	for _, m := range history {
		if m.Role == models.RoleUser {
			out.check.Facts = append(out.check.Facts, m.Text())
		}
	}
	return out
}

func (s *Service) writeBackground(ctx context.Context, req contracts.AgentRequest, kind backgroundKind, tone string, run *trace.Run) (text, withheld string) {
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
		msg, err := s.ask(ctx, run, openrouter.ChatRequest{Temperature: openrouter.Float(0.3), Messages: msgs})
		if err != nil {
			s.Log.Warn("LLM недоступен, запасной текст", zap.String("kind", req.Kind), zap.Error(err))
			return fallback, ""
		}
		answer := transcript.Strip(msg.Content)
		if reason, refused := refusal(answer); refused && !kind.required {
			return "", reason
		}
		unknown, remarks := check.Figures(answer)
		if answer != "" && len(remarks) == 0 {
			return answer, ""
		}
		if answer == "" {
			break
		}
		note := strings.Join(remarks, "\n")
		run.Step(models.AgentStep{Kind: models.StepCheck, Name: "сверка с данными", Input: answer, Output: note, StartedAt: s.now().UTC()})
		if draft > 0 && len(unknown) == 0 {
			return answer, ""
		}
		msgs = append(msgs, openrouter.Message{Role: "assistant", Content: answer}, openrouter.Message{Role: "user", Content: note + "\nНапиши сообщение заново, только с тем, что есть в данных."})
	}
	run.Log("Запасной текст", "Ответ модели не сошёлся с данными, ушёл текст, собранный кодом.")
	return fallback, ""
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
