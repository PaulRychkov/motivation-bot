package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

func (s FormScope) keepsRecorded(ctx context.Context, record string, items []models.MealItem) error {
	if record == "" || len(items) == 0 {
		return nil
	}
	was, err := s.openedRecord(ctx, record)
	if err != nil {
		return fmt.Errorf("запись не прочиталась, поэтому не переписана: %w", err)
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	var lost []string
	for _, name := range lineNames(was.Lines) {
		if _, kept := portion.Named(names, name); !kept {
			lost = append(lost, name)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	return fmt.Errorf("не записано: из записи пропали бы %s. Чтобы поправить одну еду, вызови revise_meal с items [{name, amount}]; чтобы убрать — revise_meal с remove=true; чтобы переписать всю запись, передай в log_meal все её продукты", strings.Join(lost, "; "))
}

func (s FormScope) opened(ctx context.Context, record string) models.OpenEstimate {
	open, found, err := s.Core.OpenEstimate(ctx, s.ChatID, record)
	if err != nil || !found {
		return models.OpenEstimate{}
	}
	return open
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
	fmt.Fprintf(&b, ": %.0f г, %.0f ккал, Б %.0f, Ж %.0f, У %.0f", l.Grams, l.Kcal, l.Protein, l.Fat, l.Carbs)
	if !l.Weighed && l.Low > 0 && l.High > l.Low {
		fmt.Fprintf(&b, "; вес оценён, пределы %.0f–%.0f г", l.Low, l.High)
	}
	if l.Basis != "" {
		b.WriteString("; " + l.Basis)
	}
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
