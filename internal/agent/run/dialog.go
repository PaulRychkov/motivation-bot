package run

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	historyFetched = 90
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
		Origin: models.OriginDialog, Attachments: attachmentIDs(upd.Attachments), FromApp: upd.Channel == contracts.ChannelApp,
	}
	if id, err := uuid.Parse(upd.ReplyTo); err == nil {
		in.ReplyTo = &id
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

func (s *Service) dialogTools(scope tools.Scope, at hours, delegates bool, a *attempt) tools.Source {
	sources := append(s.dialogSources(scope.ChatID, at, scope.Asked, scope.Lately), s.Skills.Tools(), s.web(a.run, at), tools.NewEditTools(s.Core, scope.ChatID, nil),
		tools.NewPhotoTool(scope.Attached, func(ctx context.Context, id, question string) (string, error) {
			return s.look(ctx, a.run, asking(photoQuestion, question), id)
		}),
		tools.NewChoiceTool(scope))
	if s.TasksBase != "" {
		sources = append(sources, tools.NewMealTools(scope), tools.NewWorkoutTools(scope))
	}
	if delegates && s.Cfg.LLMHelperModel != "" {
		sources = append(sources, s.helper(a, at).Source())
	}
	return tools.NewCombined(sources...)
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

func saidBy(history []models.DialogMessage, asked string) string {
	said := []string{asked}
	for _, m := range history {
		if m.Role == models.RoleUser && m.DeletedAt == nil {
			said = append(said, m.Text())
		}
	}
	return strings.Join(said, "\n")
}

func (s *Service) dialogSources(chatID int64, at hours, heard ...string) []tools.Source {
	sources := []tools.Source{
		tools.NewCoreTools(s.Core, chatID, at.now, heard...),
		tools.NewJournalTool(s.Core, chatID, at.today),
		tools.NewChatTool(s.Core, chatID, at.today, heard...),
	}
	var resolve tools.TaskRef
	if s.TasksBase != "" {
		var options []tools.TaskOption
		if len(heard) > 0 {
			options = append(options, tools.Heard(heard...))
		}
		if s.PomodoroBase != "" {
			options = append(options, tools.Pomodoros(s.PomodoroBase))
		}
		sources = append(sources, tools.NewTasksTools(s.TasksBase, at.today, options...), tools.NewWellness(s.TasksBase, at.now, at.today).WithBand(s.Core, chatID).Tools())
		resolve = tools.TaskResolver(s.TasksBase, at.today)
	}
	if s.Knowledge != nil {
		sources = append(sources, s.Knowledge.Tools(s.Research))
	}
	if s.PomodoroBase != "" {
		sources = append(sources, tools.NewPomodoroTools(s.PomodoroBase, resolve, at.today, heard...))
	}
	if s.Cfg.StudyURL != "" {
		sources = append(sources, tools.NewStudyTools(s.Cfg.StudyURL, s.Cfg.StudyToken, at.today))
	}
	return sources
}
