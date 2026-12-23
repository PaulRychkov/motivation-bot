package run

import (
	"context"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const purposeMealCheck = "Сверяю таблицу еды со словами"

func (t *turn) checkMeal(ctx context.Context, lines []models.MealLine) (models.MealFaults, error) {
	var b strings.Builder
	b.WriteString("## Сообщения Павла, последнее внизу\n" + t.said + "\n\n## На что бот отвечает сейчас\n" + strings.Join(t.attempt.order.Said, "\n") + "\n\n## Таблица, которую посчитал код\n")
	b.WriteString(tools.LinesText(lines))
	return gate.Mistakes(ctx, t.ask, t.service.Cfg.LLMCheckModel, purposeMealCheck, t.service.Prompts.Get("meal_check"), b.String())
}

func hisOwn(history []models.DialogMessage) []models.DialogMessage {
	var out []models.DialogMessage
	for _, m := range history {
		if m.Role == models.RoleUser && m.DeletedAt == nil {
			out = append(out, m)
		}
	}
	return out
}
