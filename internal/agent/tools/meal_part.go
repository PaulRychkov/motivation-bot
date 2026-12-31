package tools

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	splitPart = "«%s» уже внутри строки %d «%s»: не дели строку, а передай в ней part с этой частью и amount с его словами. Если он просил именно разделить на строки — убери строку (remove) и добавь части через add"
	against   = "не записано: он говорит, что еды %s, а по расчёту было %.0f ккал и стало бы %.0f. Передай part с его словами об этой части или спроси его"
)

func splitting(l models.MealLine, at int, c rowChange, added []foodArgs) error {
	if c.Name == "" || c.Remove {
		return nil
	}
	dropped := portion.Dropped(l.Name, c.Name)
	for _, a := range added {
		if portion.Within(a.Name, l.Name) && portion.Mentions(a.Name, dropped) {
			return fmt.Errorf(splitPart, a.Name, at+1, l.Name)
		}
	}
	return nil
}

func (s Scope) partWeight(l models.MealLine, c rowChange) float64 {
	if told, found := s.measured(portion.Line{Name: l.Name, Amount: c.Amount}); found {
		return told.Weight()
	}
	if c.Grams > 0 && s.heard(c.Grams) {
		return c.Grams
	}
	return 0
}

func (r *foodRow) changePart(l models.MealLine, c rowChange, weight float64) error {
	want, err := directionOf(c.Direction)
	if err != nil {
		return err
	}
	said, name := strings.TrimSpace(c.Amount), strings.TrimSpace(c.Part)
	if said == "" {
		return errors.New("вместе с part передай в amount его слова об этой части")
	}
	dish := *r.item.Appraisal
	if renamed := strings.TrimSpace(c.Name); renamed != "" {
		r.item.Name = renamed
	}
	r.review(l, want)
	r.told = appraise.Told{}
	r.part = &appraise.Part{Name: name, Said: said, Grams: weight, Dish: dish}
	r.item.Amount = strings.Join(slices.DeleteFunc([]string{r.item.Amount, name + ": " + said}, func(text string) bool { return text == "" }), "; ")
	return nil
}

func honoured(rows []foodRow, was []models.MealLine, in mealEdit, whole appraise.Direction) error {
	total := 0.0
	for _, r := range rows {
		kcal := r.item.Appraisal.Grams * r.item.Appraisal.Kcal / 100
		total += kcal
		if r.was == nil || r.told.Grams > 0 || r.told.Kcal > 0 || r.part != nil && r.part.Grams > 0 {
			continue
		}
		if err := opposite(r.want, r.was.Kcal, kcal); err != nil {
			return err
		}
	}
	if len(in.Add) > 0 || in.TotalKcal > 0 {
		return nil
	}
	return opposite(whole, totalOf(was).Kcal, total)
}

func opposite(want appraise.Direction, before, after float64) error {
	switch {
	case want == appraise.Lower && after > before+1:
		return fmt.Errorf(against, "меньше", before, after)
	case want == appraise.Higher && after < before-1:
		return fmt.Errorf(against, "больше", before, after)
	}
	return nil
}
