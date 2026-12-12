package run

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/prompts"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	reactRunTimeout = 3 * time.Minute
	// historyLimit is how many past messages the model sees. Only the text of the conversation is kept: old tool
	// calls and results bloat the context of a small model and lead it to repeat stale actions.
	historyLimit = 16
	typingEvery  = 4 * time.Second
)

type Service struct {
	Cfg     config.Config
	Log     *zap.Logger
	Core    *coreclient.Client
	Prod    kafkax.Sender
	Engine  *react.Engine
	LLM     react.LLM
	Prompts *prompts.Store
	// TasksBase and PomodoroBase are the REST bases of the sibling services (tools.RestBase of their MCP URLs).
	// The dialog reaches them only through the agent's own tools, which take plain arguments a small model
	// gets right (a task by its title, times as HH:MM, "завтра").
	TasksBase    string
	PomodoroBase string
	// Now is the wall clock; tests set it. Nil means time.Now.
	Now func() time.Time
}

func (s *Service) HandleMessage(ctx context.Context, topic string, _, value []byte) error {
	switch topic {
	case kafkax.TopicTgUpdates:
		return s.handleUpdate(ctx, value)
	case kafkax.TopicAgentRequests:
		return s.handleAgentRequest(ctx, value)
	}
	return nil
}

func (s *Service) handleUpdate(ctx context.Context, value []byte) error {
	var upd contracts.TgUpdate
	if err := json.Unmarshal(value, &upd); err != nil {
		s.Log.Warn("невалидный tg update", zap.Error(err))
		return nil
	}
	if upd.ChatID == 0 || upd.IsCallback() || strings.TrimSpace(upd.Text) == "" {
		return nil
	}
	s.Log.Info("сообщение пользователя", zap.Int64("chat_id", upd.ChatID))

	profile, created, err := s.Core.EnsureProfile(ctx, upd.ChatID)
	if err != nil {
		s.Log.Error("core недоступен", zap.Error(err))
		s.sendText(upd.ChatID, s.Prompts.Get("fallback_core_down"))
		return err
	}

	text := upd.Text
	if err := s.Core.AppendDialog(ctx, upd.ChatID, models.DialogAppend{
		Role:                     models.RoleUser,
		Content:                  &text,
		ReplyToTelegramMessageID: upd.ReplyToMessageID,
	}); err != nil {
		s.Log.Error("сохранение реплики пользователя", zap.Error(err))
	}

	stopTyping := s.typing(ctx, upd.ChatID)
	defer stopTyping()

	history, err := s.Core.Dialog(ctx, upd.ChatID, 60)
	if err != nil {
		s.Log.Warn("история диалога недоступна", zap.Error(err))
	}
	notes, err := s.Core.Notes(ctx)
	if err != nil {
		s.Log.Warn("заметки недоступны", zap.Error(err))
	}

	day, dayErr := s.Core.DaySnapshot(ctx, upd.ChatID)
	if dayErr != nil {
		s.Log.Warn("снимок дня недоступен", zap.Error(dayErr))
	}

	system := s.buildSystemPrompt(profile, notes, created) + renderDay(day, dayErr == nil)
	msgs := append([]openrouter.Message{{Role: "system", Content: system}}, historyToMessages(history)...)

	src := tools.NewCombined(s.dialogSources(upd.ChatID, profile.Timezone)...)

	runCtx, cancel := context.WithTimeout(ctx, reactRunTimeout)
	defer cancel()
	final, err := s.Engine.Run(runCtx, src, msgs, func(m openrouter.Message) {
		s.persistStep(ctx, upd.ChatID, m)
	})
	stopTyping()
	if err != nil || strings.TrimSpace(final) == "" {
		s.Log.Warn("ReAct-цикл без ответа, фолбэк", zap.Error(err))
		final = s.Prompts.Get("fallback_dialog")
		fb := final
		if aerr := s.Core.AppendDialog(ctx, upd.ChatID, models.DialogAppend{Role: models.RoleAssistant, Content: &fb}); aerr != nil {
			s.Log.Warn("сохранение фолбэка", zap.Error(aerr))
		}
	}
	s.sendText(upd.ChatID, final)
	return nil
}

// dialogSources are the tools of one dialog turn: the bot's own, then the tasks and pomodoro tools.
func (s *Service) dialogSources(chatID int64, timezone string) []tools.Source {
	clock := s.clockIn(timezone)
	sources := []tools.Source{tools.NewCoreTools(s.Core, chatID)}
	var resolve tools.TaskRef
	if s.TasksBase != "" {
		sources = append(sources, tools.NewTasksTools(s.TasksBase, clock))
		resolve = tools.TaskResolver(s.TasksBase, clock)
	}
	if s.PomodoroBase != "" {
		sources = append(sources, tools.NewPomodoroTools(s.PomodoroBase, resolve, clock))
	}
	return sources
}

// clockIn is the user's wall clock: the current time in their time zone.
func (s *Service) clockIn(timezone string) tools.Clock {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		loc = time.Local
	}
	return func() time.Time { return s.now().In(loc) }
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// typing shows "печатает…" in the chat until the returned stop is called: a turn with tools can take a while.
func (s *Service) typing(ctx context.Context, chatID int64) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(typingEvery)
		defer t.Stop()
		for {
			s.send(contracts.TgOutgoing{CorrelationID: "typing-" + uuid.NewString(), ChatID: chatID, Action: contracts.ActionTyping})
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *Service) persistStep(ctx context.Context, chatID int64, m openrouter.Message) {
	in := models.DialogAppend{Role: m.Role}
	if m.Content != "" {
		content := m.Content
		in.Content = &content
	}
	switch m.Role {
	case "assistant":
		if len(m.ToolCalls) > 0 {
			raw, err := json.Marshal(m.ToolCalls)
			if err == nil {
				in.ToolCalls = raw
			}
		}
	case "tool":
		id := m.ToolCallID
		in.ToolCallID = &id
	}
	if in.Content == nil && len(in.ToolCalls) == 0 {
		return
	}
	if err := s.Core.AppendDialog(ctx, chatID, in); err != nil {
		s.Log.Warn("сохранение шага диалога", zap.Error(err))
	}
}

func (s *Service) sendText(chatID int64, text string) {
	s.send(contracts.TgOutgoing{
		CorrelationID: "dlg-" + uuid.NewString(),
		ChatID:        chatID,
		Text:          text,
	})
}

func (s *Service) send(msg contracts.TgOutgoing) {
	chatID := msg.ChatID
	b, err := json.Marshal(msg)
	if err != nil {
		s.Log.Error("marshal tg outgoing", zap.Error(err))
		return
	}
	if err := s.Prod.Send(kafkax.TopicTgOutgoing, fmt.Sprint(chatID), b); err != nil {
		s.Log.Error("отправка в tg-outgoing", zap.Error(err))
	}
}

func (s *Service) buildSystemPrompt(p models.ChatProfile, notes []models.AgentNote, created bool) string {
	var b strings.Builder
	b.WriteString(s.Prompts.Get("dialog"))
	b.WriteString("\n\n## Профиль пользователя\n")
	b.WriteString(fmt.Sprintf("- Таймзона: %s\n", p.Timezone))
	b.WriteString(fmt.Sprintf("- Утренний план: %s, вечерний итог: %s\n", minutesToHHMM(p.MorningPlanMin), minutesToHHMM(p.EveningReviewMin)))
	if s.Cfg.DayReportEnabled {
		b.WriteString(fmt.Sprintf("- Отчёт о дне с оценкой продуктивности: %s\n", minutesToHHMM(logic.DayReportMinute(p.DayReportMin, s.Cfg.DayReportMin))))
	}
	b.WriteString(fmt.Sprintf("- Бюджет свободных пингов в день: %d\n", p.FreePingDailyBudget))
	b.WriteString(fmt.Sprintf("- Тон по умолчанию: %s\n", p.DefaultTone))
	if p.QuietStartMin != nil && p.QuietEndMin != nil {
		b.WriteString(fmt.Sprintf("- Тихие часы: %s–%s\n", minutesToHHMM(*p.QuietStartMin), minutesToHHMM(*p.QuietEndMin)))
	}
	if p.PausedUntil != nil {
		b.WriteString(fmt.Sprintf("- Проактивные сообщения на паузе до %s включительно\n", p.PausedUntil.String()))
	}
	if p.Persona != nil && *p.Persona != "" {
		b.WriteString("\n## Персона\n")
		b.WriteString(*p.Persona)
		b.WriteString("\n")
	}
	if len(notes) > 0 {
		b.WriteString("\n## Долгосрочная память (agent_notes)\n")
		for _, n := range notes {
			b.WriteString(fmt.Sprintf("- %s: %s\n", n.Key, string(n.Value)))
		}
	}
	if created {
		b.WriteString("\n")
		b.WriteString(s.Prompts.Get("onboarding"))
	}
	b.WriteString("\n")
	b.WriteString(dateContext(s.clockIn(p.Timezone)()))
	return b.String()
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

	tone := models.ToneNeutral
	if t, ok := req.Context["tone"].(string); ok && t != "" {
		tone = t
	}

	text := s.generateInterventionText(ctx, req, tone)
	resp := contracts.AgentResponse{CorrelationID: req.CorrelationID, Text: text, Tone: tone}
	b, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("marshal agent response: %w", err)
	}
	if err := s.Prod.Send(kafkax.TopicAgentResponses, req.CorrelationID, b); err != nil {
		return fmt.Errorf("send agent response: %w", err)
	}
	return nil
}

func (s *Service) generateInterventionText(ctx context.Context, req contracts.AgentRequest, tone string) string {
	if req.Kind == models.KindDayReport {
		return s.generateDayReport(ctx, req)
	}
	fallback := texts.Fallback(req.Kind, req.Context)
	if fallback == texts.FallbackBodies[req.Kind] {
		fallback = s.Prompts.Get("fallback_" + req.Kind)
	}
	if fallback == "" {
		fallback = s.Prompts.Get("fallback_dialog")
	}

	payload, err := json.Marshal(map[string]any{"kind": req.Kind, "tone": tone, "context": req.Context})
	if err != nil {
		return fallback
	}

	llmCtx, cancel := context.WithTimeout(ctx, time.Duration(s.Cfg.LLMTimeoutSec)*time.Second)
	defer cancel()
	msg, err := s.LLM.Chat(llmCtx, openrouter.ChatRequest{
		Model:       s.Cfg.LLMModel,
		Temperature: openrouter.Float(0.8),
		MaxTokens:   s.Cfg.LLMMaxTokens,
		Messages: []openrouter.Message{
			{Role: "system", Content: s.Prompts.Get("intervention")},
			{Role: "user", Content: string(payload)},
		},
	})
	if err != nil {
		s.Log.Warn("LLM недоступен, фолбэк-текст", zap.String("kind", req.Kind), zap.Error(err))
		return fallback
	}
	text := strings.TrimSpace(msg.Content)
	if text == "" {
		return fallback
	}
	return text
}

// historyToMessages is the conversation as the model sees it: the user's and the assistant's words, the last
// historyLimit of them, starting with a user message. Tool calls and results of past turns are left out: the day's
// state comes fresh in the system prompt, and stale results only mislead the model.
func historyToMessages(history []models.DialogMessage) []openrouter.Message {
	var out []openrouter.Message
	for _, m := range history {
		if m.Content == nil || strings.TrimSpace(*m.Content) == "" {
			continue
		}
		if m.Role != models.RoleUser && m.Role != models.RoleAssistant {
			continue
		}
		out = append(out, openrouter.Message{Role: m.Role, Content: *m.Content})
	}
	if len(out) > historyLimit {
		out = out[len(out)-historyLimit:]
	}
	for len(out) > 0 && out[0].Role != models.RoleUser {
		out = out[1:]
	}
	return out
}

var weekdaysRU = [...]string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"}

// dateContext names today and the next days, so the model turns "завтра" or "в пятницу" into a date right.
func dateContext(now time.Time) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## Сейчас\n%s, %s (%s). Ближайшие дни:", now.Format("15:04"), weekdaysRU[now.Weekday()], now.Format("2006-01-02")))
	for i := 1; i <= 7; i++ {
		d := now.AddDate(0, 0, i)
		b.WriteString(fmt.Sprintf(" %s %s;", weekdaysRU[d.Weekday()], d.Format("2006-01-02")))
	}
	b.WriteString("\n")
	return b.String()
}

func minutesToHHMM(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}
