package run

import (
	"context"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const purposeMealCheck = "Сверяю таблицу еды со словами"

func (t *turn) checkMeal(ctx context.Context, lines []models.MealLine) ([]string, error) {
	var b strings.Builder
	b.WriteString("## Сообщения Павла, последнее внизу\n" + t.said + "\n\n## На что бот отвечает сейчас\n" + strings.Join(t.attempt.order.Said, "\n") + "\n\n## Таблица, которую посчитал код\n")
	b.WriteString(linesText(lines))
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

func linesText(lines []models.MealLine) string {
	var b strings.Builder
	var kcal, protein, fat, carbs float64
	for _, l := range lines {
		fmt.Fprintf(&b, "- %s", l.Name)
		if l.Said != "" {
			fmt.Fprintf(&b, " [слова о количестве: %s]", l.Said)
		}
		fmt.Fprintf(&b, ": %.0f г, %.0f ккал, Б %.0f, Ж %.0f, У %.0f; %s\n", l.Grams, l.Kcal, l.Protein, l.Fat, l.Carbs, l.Basis)
		kcal, protein, fat, carbs = kcal+l.Kcal, protein+l.Protein, fat+l.Fat, carbs+l.Carbs
	}
	fmt.Fprintf(&b, "Итого: %.0f ккал, Б %.0f, Ж %.0f, У %.0f\n", kcal, protein, fat, carbs)
	return b.String()
}
