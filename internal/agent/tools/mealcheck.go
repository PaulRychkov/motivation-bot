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

func (s FormScope) comparedWithWords(ctx context.Context, in models.MealReport) ([]string, error) {
	if s.CheckMeal == nil || len(in.Items) == 0 {
		return nil, nil
	}
	lines, err := s.Core.DraftMeal(ctx, s.ChatID, in)
	var refused *coreclient.StatusError
	if errors.As(err, &refused) && refused.Status == http.StatusBadRequest {
		return nil, err
	}
	if err != nil {
		s.logger().Warn("черновик еды не посчитан", zap.Error(err))
		return nil, nil
	}
	for i := range lines {
		lines[i].Said = said(lines[i].Name, in.Items)
	}
	wrong, err := s.CheckMeal(ctx, lines)
	if err != nil {
		s.logger().Warn("таблица еды не сверена со словами", zap.Error(err))
		return nil, nil
	}
	if len(wrong) == 0 {
		return nil, nil
	}
	if slices.ContainsFunc(mealCheckRounds, s.Desk.first) {
		return nil, fmt.Errorf("ещё не записано, таблица расходится со словами Павла: %s. Исправь эти строки в amount, name, brand или flags его словами и вызови log_meal ещё раз со всеми строками", strings.Join(wrong, "; "))
	}
	return wrong, nil
}

func (s FormScope) stillWrong(ctx context.Context, record string) string {
	if s.CheckMeal == nil || !slices.ContainsFunc(reviseCheckRounds, s.Desk.first) {
		return ""
	}
	open, found, err := s.Core.OpenEstimate(ctx, s.ChatID)
	if err != nil || !found || open.Record != record {
		return ""
	}
	wrong, err := s.CheckMeal(ctx, open.Lines)
	if err != nil {
		s.logger().Warn("запись о еде не сверена со словами", zap.Error(err))
		return ""
	}
	return strings.Join(wrong, "; ")
}

func brandGap(it models.MealItem, brand string) string {
	if it.Generic != "" {
		return fmt.Sprintf("%s (%s), взят состав обычного: %s", it.Name, brand, it.Generic)
	}
	return fmt.Sprintf("%s (%s)", it.Name, brand)
}
