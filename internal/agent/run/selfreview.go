package run

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	messagesInReview  = 24
	reviewedAtOnce    = 12
	reviewedBack      = 6 * time.Hour
	selfReviewTimeout = 3 * time.Minute
)

func contextTime(values map[string]any, key string) time.Time {
	switch v := values[key].(type) {
	case time.Time:
		return v
	case string:
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

func toReview(history []models.DialogMessage, since time.Time) []string {
	var refs []string
	for _, m := range history {
		switch {
		case m.DeletedAt != nil:
		case m.Role == models.RoleUser:
			refs = nil
		case m.Role == models.RoleAssistant && m.Origin == models.OriginBackground && m.FormID == nil && m.CreatedAt.After(since) && strings.TrimSpace(m.Text()) != "":
			refs = append(refs, "#"+m.Ref())
		}
	}
	if len(refs) > reviewedAtOnce {
		refs = refs[len(refs)-reviewedAtOnce:]
	}
	return refs
}

func (s *Service) selfReview(ctx context.Context, req contracts.AgentRequest, run *trace.Run) {
	chatID := contextChat(req.Context)
	around := s.surroundings(ctx, chatID, messagesInReview)
	since := contextTime(req.Context, "since")
	if since.IsZero() {
		since = s.now().Add(-reviewedBack)
	}
	refs := toReview(around.history, since)
	if len(refs) == 0 {
		run.Finish(models.RunSkipped, "Новых сообщений нет")
		return
	}
	check := around.check
	clock := func() time.Time { return s.now().In(around.loc) }
	guard := func(text string) error {
		if unknown, _ := check.Figures(text); len(unknown) > 0 {
			return fmt.Errorf("в новом тексте есть то, чего нет в данных: %s", strings.Join(unknown, ", "))
		}
		return nil
	}
	src := tools.NewCombined(tools.NewJournalTool(s.Core, chatID, clock), tools.NewChatTool(s.Core, chatID, clock), tools.NewEditTools(s.Core, chatID, guard))
	fixed := 0
	runCtx, cancel := context.WithTimeout(ctx, selfReviewTimeout)
	defer cancel()
	text, err := s.Engine.RunHooked(runCtx, src, []openrouter.Message{
		{Role: "system", Content: s.Prompts.Get("self_review")},
		{Role: "user", Content: around.text + "\n## Проверь\nТолько эти сообщения: " + strings.Join(refs, ", ") + "\n"},
	}, react.Hooks{Step: func(step react.Step) {
		run.React(step)
		if step.Kind != react.StepTool || step.Error != "" {
			return
		}
		check.Facts = append(check.Facts, step.Output)
		if tools.ActionLabel(step.Name) != "" {
			fixed++
		}
	}})
	switch {
	case err != nil:
		s.Log.Warn("проверка своих сообщений", zap.Error(err))
		run.Finish(models.RunFailed, err.Error())
	case fixed == 0:
		run.Finish(models.RunSkipped, "Ошибок не нашёл")
	default:
		run.Finish(models.RunDone, text)
	}
}
