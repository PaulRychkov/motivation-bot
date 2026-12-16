package run

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/verify"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	historyFetched = 60
	historyLimit   = 30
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

	var profile models.ChatProfile
	var created bool
	err := s.patiently(ctx, func() error {
		var err error
		profile, created, err = s.Core.EnsureProfile(ctx, upd.ChatID)
		return err
	})
	if err != nil {
		return err
	}
	if upd.DialogID == "" {
		if err := s.rememberUpdate(ctx, upd); err != nil {
			return err
		}
	}
	return s.accept(ctx, upd, profile, created)
}

func (s *Service) rememberUpdate(ctx context.Context, upd contracts.TgUpdate) error {
	in := models.DialogAppend{
		Role: models.RoleUser, Content: &upd.Text, ReplyToTelegramMessageID: upd.ReplyToMessageID,
		Origin: models.OriginDialog, Attachments: attachmentIDs(upd.Attachments),
	}
	if upd.MessageID != 0 {
		in.TelegramMessageID = &upd.MessageID
	}
	return s.patiently(ctx, func() error { return s.Core.AppendDialog(ctx, upd.ChatID, in) })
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

func (s *Service) dialogTools(scope tools.FormScope, timezone string, checkEdit func(string) error) tools.Source {
	sources := s.dialogSources(scope.ChatID, timezone)
	if s.TasksBase != "" {
		sources = append(sources, tools.NewFormTools(scope))
	}
	if checkEdit != nil {
		sources = append(sources, tools.NewEditTools(s.Core, scope.ChatID, checkEdit))
	}
	return tools.NewCombined(sources...)
}

func skillStep(name, why string) models.AgentStep {
	return models.AgentStep{
		Kind: models.StepSkill, Name: name, Title: "Открыт навык «" + worklog.SkillTitle(name) + "»", Summary: why, StartedAt: time.Now().UTC(),
	}
}

func (s *Service) recordWrite(chatID int64, step react.Step) {
	title := worklog.Done(step.Name, step.Input)
	if title == "" {
		return
	}
	logged := trace.FromReact(step)
	s.tracer().Record(
		models.AgentRun{ChatID: chatID, Thread: models.ThreadBody, Kind: step.Name, Title: title, StartedAt: step.Started.UTC()},
		models.RunFinish{Status: models.RunDone, Result: logged.Summary}, logged,
	)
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

func replyNote(history []models.DialogMessage, replyTo *int64) string {
	if replyTo == nil {
		return ""
	}
	for _, m := range history {
		if m.TelegramMessageID != nil && *m.TelegramMessageID == *replyTo && m.Role == models.RoleAssistant {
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

func saidBy(history []models.DialogMessage, asked string) string {
	said := []string{asked}
	for _, m := range history {
		if m.Role == models.RoleUser && m.DeletedAt == nil {
			said = append(said, m.Text())
		}
	}
	return strings.Join(said, "\n")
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
