package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

var (
	mealCheckRounds   = []string{"meal check 1", "meal check 2"}
	reviseCheckRounds = []string{"revise check 1", "revise check 2", "revise check 3"}
)

func (s FormScope) keepsRecorded(ctx context.Context, record string, items []models.MealItem) error {
	if record == "" || len(items) == 0 {
		return nil
	}
	was, err := s.recorded(ctx, record)
	if err != nil {
		return fmt.Errorf("запись не прочиталась, поэтому не переписана: %w", err)
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	var lost []string
	for _, p := range was.positions {
		if _, kept := portion.Named(names, p.Name); !kept {
			lost = append(lost, p.Name)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	return fmt.Errorf("не записано: из записи пропали бы %s. Чтобы поправить одну еду, вызови revise_meal с items [{name, amount}]; чтобы убрать — revise_meal с remove=true; чтобы переписать всю запись, передай в log_meal все её продукты", strings.Join(lost, "; "))
}

func said(name string, items []models.MealItem) string {
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	if i, ok := portion.Named(names, name); ok {
		return strings.TrimSpace(items[i].Amount + " " + strings.Join(items[i].Flags, " "))
	}
	return ""
}

func (s FormScope) comparedWithWords(ctx context.Context, in models.MealReport) (doubts []string, agreed bool, err error) {
	if s.CheckMeal == nil || len(in.Items) == 0 {
		return nil, false, nil
	}
	draft, err := s.Core.DraftMeal(ctx, s.ChatID, models.FormOpening{Kind: forms.KindMeal, RunID: s.RunID, Meal: &in})
	var refused *coreclient.StatusError
	if errors.As(err, &refused) && refused.Status == http.StatusBadRequest {
		return nil, false, err
	}
	if err != nil {
		s.logger().Warn("черновик еды не посчитан", zap.Error(err))
		return nil, false, nil
	}
	for i := range draft.Lines {
		if words := said(draft.Lines[i].Name, in.Items); words != "" {
			draft.Lines[i].Said = words
		}
	}
	faults, err := s.CheckMeal(ctx, draft)
	if err != nil {
		s.logger().Warn("таблица еды не сверена со словами", zap.Error(err))
		return nil, false, nil
	}
	s.Desk.Doubt(faults)
	wrong := faults.Wrong
	if len(wrong) == 0 {
		return nil, len(faults.Unseen) == 0, nil
	}
	if slices.ContainsFunc(mealCheckRounds, s.Desk.first) {
		return nil, false, fmt.Errorf("ещё не записано, таблица расходится со словами Павла: %s. Исправь эти строки в amount, name, brand или flags его словами и вызови log_meal ещё раз со всеми строками этой записи; еду, которая уже есть в другой записи дня, не повторяй", strings.Join(wrong, "; "))
	}
	return wrong, false, nil
}

const (
	agreedPrefix = "agreed "
	agreedAnswer = "Ничего не изменено: запись только что посчитана и сверена с его словами, строки верны. Больше её не правь, ответь Павлу."
)

func (s FormScope) agreedOn(in reviseArgs) bool {
	if in.Verdict != "" || in.TotalKcal > 0 {
		return false
	}
	return s.Desk.any(func(what string) bool {
		record, agreed := strings.CutPrefix(what, agreedPrefix)
		return agreed && strings.HasPrefix(record, strings.TrimPrefix(strings.TrimSpace(in.Meal), "#"))
	})
}

func (s FormScope) opened(ctx context.Context, record string) models.OpenEstimate {
	open, found, err := s.Core.OpenEstimate(ctx, s.ChatID)
	if err != nil || !found || record != "" && open.Record != record {
		return models.OpenEstimate{}
	}
	return open
}

func (s FormScope) stillWrong(ctx context.Context, open models.OpenEstimate) string {
	if s.CheckMeal == nil || len(open.Lines) == 0 || !slices.ContainsFunc(reviseCheckRounds, s.Desk.first) {
		return ""
	}
	draft := open.Draft()
	whole, judged := s.judgedNow(open)
	for i := range draft.Lines {
		_, named := portion.Named(judged, draft.Lines[i].Name)
		draft.Lines[i].Judged = whole || named
	}
	faults, err := s.CheckMeal(ctx, draft)
	if err != nil {
		s.logger().Warn("запись о еде не сверена со словами", zap.Error(err))
		return ""
	}
	s.Desk.Doubt(faults)
	return strings.Join(faults.Wrong, "; ")
}

const (
	brandAbsent     = "в интернете не нашлось"
	brandUnfinished = "поиск в интернете не закончился, в следующий раз поищется снова"
)

func brandGap(it models.MealItem, brand string, failure error) string {
	why := brandAbsent
	if failure != nil {
		why = brandUnfinished
	}
	gap := fmt.Sprintf("%s (%s): %s", it.Name, brand, why)
	if it.Generic != "" {
		gap += "; взят состав обычного: " + it.Generic
	}
	return gap
}

func LineText(l models.MealLine) string {
	var b strings.Builder
	b.WriteString(l.Name)
	if l.Said != "" {
		fmt.Fprintf(&b, " [слова о количестве: %s]", l.Said)
	}
	if len(l.Flags) > 0 {
		fmt.Fprintf(&b, " [учтено: %s]", strings.Join(l.Flags, ", "))
	}
	fmt.Fprintf(&b, ": %.0f г, %.0f ккал, Б %.0f, Ж %.0f, У %.0f; %s", l.Grams, l.Kcal, l.Protein, l.Fat, l.Carbs, l.Basis)
	return b.String()
}

func LinesText(lines []models.MealLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("- " + LineText(l) + "\n")
	}
	sum := totalOf(lines)
	fmt.Fprintf(&b, "Итого: %.0f ккал, Б %.0f, Ж %.0f, У %.0f\n", sum.Kcal, sum.Protein, sum.Fat, sum.Carbs)
	return b.String()
}
