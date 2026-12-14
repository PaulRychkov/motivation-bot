package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/agent/verify"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	turnTimeout    = 4 * time.Minute
	historyFetched = 60
	historyLimit   = 30
	skillsLookBack = 3
	titleLength    = 80
	journalLeast   = 5
)

func (s *Service) handleUpdate(ctx context.Context, value []byte) error {
	var upd contracts.TgUpdate
	if err := json.Unmarshal(value, &upd); err != nil {
		s.Log.Warn("невалидный tg update", zap.Error(err))
		return nil
	}
	upd.Text = strings.TrimSpace(upd.Text)
	if upd.ChatID == 0 || upd.IsCallback() || (upd.Text == "" && len(upd.Attachments) == 0) {
		return nil
	}
	s.Log.Info("сообщение пользователя", zap.Int64("chat_id", upd.ChatID))

	profile, created, err := s.Core.EnsureProfile(ctx, upd.ChatID)
	if err != nil {
		s.Log.Error("core недоступен", zap.Error(err))
		s.sendText(upd.ChatID, s.Prompts.Get("fallback_core_down"))
		return err
	}
	if upd.DialogID == "" {
		s.rememberUpdate(ctx, upd)
	}
	s.answer(ctx, upd, profile, created)
	return nil
}

func (s *Service) rememberUpdate(ctx context.Context, upd contracts.TgUpdate) {
	in := models.DialogAppend{
		Role: models.RoleUser, Content: &upd.Text, ReplyToTelegramMessageID: upd.ReplyToMessageID,
		Origin: models.OriginDialog, Attachments: attachmentIDs(upd.Attachments),
	}
	if upd.MessageID != 0 {
		in.TelegramMessageID = &upd.MessageID
	}
	if err := s.Core.AppendDialog(ctx, upd.ChatID, in); err != nil {
		s.Log.Error("сохранение реплики пользователя", zap.Error(err))
	}
}

func attachmentIDs(raw []string) []uuid.UUID {
	var out []uuid.UUID
	for _, v := range raw {
		if id, err := uuid.Parse(v); err == nil {
			out = append(out, id)
		}
	}
	return out
}

func (s *Service) answer(ctx context.Context, upd contracts.TgUpdate, profile models.ChatProfile, created bool) {
	title := logic.ShortText(upd.Text, titleLength)
	if title == "" {
		title = "Фото"
	}
	run := trace.Start(ctx, s.Core, s.Log, models.AgentRun{ChatID: upd.ChatID, Thread: models.ThreadDialog, Kind: "dialog", Title: title})
	stopTyping := func() {}
	if upd.Channel != contracts.ChannelApp {
		stopTyping = s.typing(ctx, upd.ChatID)
	}
	defer stopTyping()

	runCtx, cancel := context.WithTimeout(ctx, turnTimeout)
	defer cancel()
	text, err := s.think(runCtx, upd, profile, created, run)
	status := models.RunDone
	if err != nil {
		s.Log.Warn("ответа модели нет, запасной текст", zap.Error(err))
		run.Log("Ошибка", err.Error())
		text, status = s.Prompts.Get("fallback_dialog"), models.RunFailed
	}
	if text != "" {
		out := models.OutgoingMessage{Text: text, RunID: run.ID(), Origin: models.OriginDialog}
		if _, err := s.Core.SendMessage(context.WithoutCancel(ctx), upd.ChatID, upd.Channel, out); err != nil {
			s.Log.Error("ответ не записан в диалог, отправляю напрямую", zap.Error(err))
			s.sendText(upd.ChatID, text)
		}
	}
	run.Finish(status, text)
}

type dayData struct {
	day     models.DaySnapshot
	dayErr  error
	journal models.Journal
	jourErr error
}

func (s *Service) dayData(ctx context.Context, chatID int64) dayData {
	var d dayData
	if d.day, d.dayErr = s.Core.DaySnapshot(ctx, chatID); d.dayErr != nil {
		s.Log.Warn("снимок дня недоступен", zap.Error(d.dayErr))
	}
	d.journal, d.jourErr = s.Core.Journal(ctx, chatID, models.JournalQuery{Kinds: factKinds(), LeastMinutes: journalLeast})
	if d.jourErr != nil {
		s.Log.Warn("журнал недоступен", zap.Error(d.jourErr))
	}
	return d
}

func factKinds() []string {
	var out []string
	for _, k := range logic.JournalKinds {
		if k != logic.JournalMessage {
			out = append(out, k)
		}
	}
	return out
}

func (s *Service) think(ctx context.Context, upd contracts.TgUpdate, profile models.ChatProfile, created bool, run *trace.Run) (string, error) {
	clock := s.clockIn(profile.Timezone)
	photos := s.describePhotos(ctx, run, upd)

	history, err := s.Core.SearchDialog(ctx, upd.ChatID, models.DialogQuery{Limit: historyFetched})
	if err != nil {
		s.Log.Warn("история диалога недоступна", zap.Error(err))
	}
	if len(history) == 0 {
		history = []models.DialogMessage{{Role: models.RoleUser, Content: &upd.Text, CreatedAt: s.now()}}
	}
	notes, err := s.Core.Notes(ctx)
	if err != nil {
		s.Log.Warn("заметки недоступны", zap.Error(err))
	}
	data := s.dayData(ctx, upd.ChatID)

	open := s.Skills.Match(append(lastSaid(history, skillsLookBack), upd.Text, photos)...)
	for _, name := range open {
		run.Step(models.AgentStep{Kind: models.StepSkill, Name: name, Output: "открыт по словам сообщения", StartedAt: s.now().UTC()})
	}

	plan, journal, body := renderDay(data.day, data.dayErr == nil), renderJournal(data.journal, data.jourErr), s.bodyContext(ctx, clock)
	system := s.buildSystemPrompt(profile, notes, created, open) + body + plan + journal + dateContext(clock())
	msgs := append([]openrouter.Message{{Role: "system", Content: system}}, transcript.Messages(history, clock().Location(), historyLimit)...)
	msgs[len(msgs)-1].Content += replyNote(history, upd) + photos

	check := verify.Check{Facts: append([]string{journal, body, dateContext(clock()), photos}, data.day.Facts...), Plans: []string{plan}, Minute: logic.LocalMinutes(s.now(), clock().Location())}
	for _, m := range history {
		if m.Role == models.RoleUser {
			check.Facts = append(check.Facts, transcript.Label(m, clock().Location()), m.Text())
		}
	}
	desk := &tools.Desk{}
	hooks := react.Hooks{
		Shown: desk.Shown, Repeats: desk.Repeats,
		Step: func(step react.Step) {
			run.React(step)
			if step.Kind == react.StepTool && step.Error == "" {
				remember(&check, step)
			}
		},
		Review: func(draft string, _ []string) string {
			return reviewNote(upd.Text, check.Remarks(transcript.Strip(draft)), wrote(history))
		},
	}
	sources := s.dialogSources(upd.ChatID, profile.Timezone)
	if s.TasksBase != "" {
		sources = append(sources, tools.NewFormTools(tools.FormScope{
			Core: s.Core, Tasks: s.TasksBase, ChatID: upd.ChatID, Channel: upd.Channel, RunID: run.ID(), Photos: upd.Attachments, Now: clock, Desk: desk,
		}))
	}
	if wrote(history) {
		sources = append(sources, tools.NewEditTools(s.Core, upd.ChatID, nil))
	}
	box := s.Skills.Box(tools.NewCombined(sources...), open)
	final, err := s.Engine.RunHooked(ctx, box, msgs, hooks)
	if err != nil {
		return "", err
	}
	if final = transcript.Strip(final); final == "" {
		if desk.Shown() {
			return "", nil
		}
		return "", errors.New("модель ответила пустым текстом")
	}
	return final, nil
}

func remember(check *verify.Check, step react.Step) {
	if strings.HasPrefix(step.Name, "tasks_") || step.Name == "pomodoro_plan" {
		check.Plans = append(check.Plans, step.Output, step.Input)
	} else {
		check.Facts = append(check.Facts, step.Output, step.Input)
	}
	if tools.ActionLabel(step.Name) != "" {
		check.Changes++
	}
}

func (s *Service) bodyContext(ctx context.Context, clock tools.Clock) string {
	if s.TasksBase == "" {
		return ""
	}
	return tools.NewWellness(s.TasksBase, clock).Context(ctx)
}

func lastSaid(history []models.DialogMessage, count int) []string {
	var out []string
	for i := len(history) - 1; i >= 0 && len(out) < count; i-- {
		if history[i].Role == models.RoleUser {
			out = append(out, history[i].Text())
		}
	}
	return out
}

func replyNote(history []models.DialogMessage, upd contracts.TgUpdate) string {
	if upd.ReplyToMessageID == nil {
		return ""
	}
	for _, m := range history {
		if m.TelegramMessageID != nil && *m.TelegramMessageID == *upd.ReplyToMessageID && m.Role == models.RoleAssistant {
			return fmt.Sprintf("\n[это ответ на сообщение #%s: «%s»]", m.Ref(), logic.ShortText(m.Text(), titleLength))
		}
	}
	return ""
}

func wrote(history []models.DialogMessage) bool {
	for _, m := range history {
		if m.Role == models.RoleAssistant && m.DeletedAt == nil {
			return true
		}
	}
	return false
}

func reviewNote(asked string, remarks []string, wroteBefore bool) string {
	var b strings.Builder
	b.WriteString("Проверка перед отправкой, она бывает один раз. Твой ответ выше Павлу ещё не ушёл.\n")
	if asked != "" {
		fmt.Fprintf(&b, "Павел написал: «%s».\n", asked)
	}
	b.WriteString("1. Всё ли, что он просил и сообщил, сделано и записано инструментами? Нет — вызови их сейчас.\n")
	b.WriteString("2. Каждое время, число и событие в ответе взято из журнала, переписки или инструментов? План не выдан за факт?\n")
	b.WriteString("3. Нет ли вопроса, на который ответ есть в данных или который ты решаешь сам? Найди или реши и вопрос убери.\n")
	if wroteBefore {
		b.WriteString("4. Опровергают ли новые данные что-то из твоих прежних сообщений? Если да — исправь их через edit_message.\n")
	}
	for _, r := range remarks {
		b.WriteString("Замечание: " + r + "\n")
	}
	b.WriteString("Если ответ верен — напиши одно слово ГОТОВО. Если нет — вызови инструменты или напиши новый ответ Павлу целиком, без слов о проверке.")
	return b.String()
}

func (s *Service) dialogSources(chatID int64, timezone string) []tools.Source {
	clock := s.clockIn(timezone)
	sources := []tools.Source{
		tools.NewCoreTools(s.Core, chatID),
		tools.NewJournalTool(s.Core, chatID, clock),
		tools.NewChatTool(s.Core, chatID, clock),
	}
	var resolve tools.TaskRef
	if s.TasksBase != "" {
		sources = append(sources, tools.NewTasksTools(s.TasksBase, clock), tools.NewWellness(s.TasksBase, clock).Tools())
		resolve = tools.TaskResolver(s.TasksBase, clock)
	}
	if s.Knowledge != nil {
		sources = append(sources, s.Knowledge.Tools(s.Research))
	}
	if s.PomodoroBase != "" {
		sources = append(sources, tools.NewPomodoroTools(s.PomodoroBase, resolve, clock))
	}
	return sources
}
