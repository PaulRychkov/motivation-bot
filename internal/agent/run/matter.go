package run

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	reviseTool       = "revise_meal"
	settledMatterFor = time.Hour
)

var verdictWords = map[string]string{
	"lower": "меньше", "higher": "больше", "right": "верно", "total": "назвал общую калорийность", "item": "поправил продукт", "edit": "поправил граммы",
}

func (s *Service) openMatter(ctx context.Context, chatID int64, loc *time.Location) (string, models.MealDraft) {
	estimate, found, err := s.Core.OpenEstimate(ctx, chatID)
	if err != nil {
		s.Log.Warn("оценка еды недоступна", zap.Error(err))
		return "", models.MealDraft{}
	}
	if !found {
		return "", models.MealDraft{}
	}
	if estimate.Closed {
		return matterText(estimate, s.now(), loc), models.MealDraft{}
	}
	return matterText(estimate, s.now(), loc), estimate.Draft()
}

func matterText(e models.OpenEstimate, now time.Time, loc *time.Location) string {
	touched := e.RecordedAt
	if e.RevisedAt.After(touched) {
		touched = e.RevisedAt
	}
	if e.Closed && now.Sub(touched) > settledMatterFor {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n## Последняя записанная еда\n%s, %s, запись #%s: %.0f ккал · Б %.0f · Ж %.0f · У %.0f.", texts.Capitalize(e.Title), texts.DateRuISO(e.Date), e.Number, e.Kcal, e.Protein, e.Fat, e.Carbs)
	if len(e.Lines) > 0 {
		b.WriteString("\nСостав записи прямо сейчас, по нему и отвечай, откуда каждое число:\n" + tools.LinesText(e.Lines))
	}
	if len(e.Verdicts) > 0 {
		said := make([]string, 0, len(e.Verdicts))
		for _, v := range e.Verdicts {
			word, his := verdictWords[v.Verdict]
			if !his {
				continue
			}
			if v.Item != "" {
				word += " («" + v.Item + "»)"
			}
			said = append(said, fmt.Sprintf("%s в %s, %.0f → %.0f", word, v.At.In(loc).Format("15:04"), v.Before, v.After))
		}
		if len(said) > 0 {
			fmt.Fprintf(&b, " Сначала было %.0f. Павел: %s.", e.FirstKcal, strings.Join(said, "; "))
		}
	}
	if e.Closed {
		b.WriteString(" Эту оценку он подтвердил.")
	}
	if beside := tools.BesideText(e.Lines, e.Beside); beside != "" {
		b.WriteString("\n" + beside + "Просит дополнить этот день — в log_meal передай только новую еду: записанное уже есть. Просит список или итог за день — строки всех записей и итог дня отсюда.")
	}
	fmt.Fprintf(&b, "\nЕсли он пишет, что это много, мало, верно, что ничего не изменилось, что числа должны быть меньше или больше, называет общую калорийность или поправляет продукт, открой навык nutrition и вызови %s с meal=%s. Сам ничего не пересчитывай, весов не проси и не спорь.", reviseTool, e.Number)
	return b.String()
}
