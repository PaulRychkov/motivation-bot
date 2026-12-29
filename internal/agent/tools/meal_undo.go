package tools

import (
	"context"
	"errors"
	"sync"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type MealUndo struct {
	mu   sync.Mutex
	was  map[string]models.OpenEstimate
	made map[string]bool
	last string
}

func NewMealUndo() *MealUndo {
	return &MealUndo{was: map[string]models.OpenEstimate{}, made: map[string]bool{}}
}

func (u *MealUndo) changing(open models.OpenEstimate) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.last = open.Record
	if _, kept := u.was[open.Record]; !kept && !u.made[open.Record] {
		u.was[open.Record] = open
	}
}

func (u *MealUndo) created(record string) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.last, u.made[record] = record, true
}

func (u *MealUndo) state(record string) (was models.OpenEstimate, changed, made bool) {
	if u == nil {
		return was, false, false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	was, changed = u.was[record]
	return was, changed, u.made[record]
}

func (u *MealUndo) latest() string {
	if u == nil {
		return ""
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.last
}

func (s Scope) lastChanged(ctx context.Context, ref string) (models.OpenEstimate, error) {
	if last := s.Undo.latest(); ref == "" && last != "" {
		if open, found, err := s.Core.OpenEstimate(ctx, s.ChatID, last); err == nil && found {
			return open, nil
		}
		ref = last
	}
	return s.opened(ctx, ref)
}

func (s Scope) undoMeal(ctx context.Context, ref, token string) (string, error) {
	open, err := s.lastChanged(ctx, ref)
	if err != nil {
		return "", err
	}
	was, changed, made := s.Undo.state(open.Record)
	switch {
	case made:
		return s.deleteMeal(ctx, open)
	case !changed:
		return "", errors.New("в этом ответе запись не менялась, возвращать нечего")
	}
	report := models.MealReport{Record: was.Record, Title: was.Title, Date: was.Date, Token: token}
	if !was.RecordedAt.IsZero() {
		report.At = &was.RecordedAt
	}
	for _, l := range was.Lines {
		report.Items = append(report.Items, recordedItem(l))
	}
	if _, err := s.open(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &report}); err != nil {
		return "", err
	}
	return s.mealSaved(ctx, was.Record, "Возвращено, как было до этого ответа", open.Lines, nil)
}
